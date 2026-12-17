package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
)

var (
	ErrRunwayTaskNotFound        = infraerrors.NotFound("RUNWAY_TASK_NOT_FOUND", "Video task not found")
	ErrRunwayBusy                = infraerrors.TooManyRequests("RUNWAY_BUSY", "Runway account is busy, retry later")
	ErrRunwayPricing             = infraerrors.BadRequest("RUNWAY_PRICE_REQUIRED", "Configure an explicit Runway video price for this resolution")
	ErrRunwayInsufficientCredits = infraerrors.ServiceUnavailable("RUNWAY_INSUFFICIENT_CREDITS", "No available Runway account has enough credits for this video task")
)

// RunwayPriceSnapshot is fixed when a task is accepted. Amounts are USD.
type RunwayPriceSnapshot struct {
	TotalCost  float64 `json:"total_cost"`
	ActualCost float64 `json:"actual_cost"`
	Multiplier float64 `json:"multiplier"`
}

type runwaySubmissionError struct {
	Stage      string `json:"stage"`
	HTTPStatus int    `json:"http_status,omitempty"`
	Code       string `json:"code,omitempty"`
}

type RunwayVideoJob struct {
	ID              string                 `json:"id"`
	UpstreamID      string                 `json:"upstream_id,omitempty"`
	UserID          int64                  `json:"user_id"`
	APIKeyID        int64                  `json:"api_key_id"`
	GroupID         int64                  `json:"group_id"`
	AccountID       int64                  `json:"account_id"`
	Model           string                 `json:"model"`
	Duration        int                    `json:"duration"`
	Resolution      string                 `json:"resolution"`
	Status          string                 `json:"status"`
	Failure         string                 `json:"failure,omitempty"`
	SubmissionError *runwaySubmissionError `json:"submission_error,omitempty"`
	Price           RunwayPriceSnapshot    `json:"price"`
	KeySnapshot     APIKey                 `json:"key_snapshot"`
	CreatedAt       time.Time              `json:"created_at"`
	RequestHash     string                 `json:"request_hash"`
	InboundEndpoint string                 `json:"inbound_endpoint,omitempty"`
	Task            RunwayTask             `json:"task"`
	LastPolledAt    time.Time              `json:"last_polled_at"`
	Settled         bool                   `json:"settled"`
	Lease           string                 `json:"-"`
}

type runwayAccountCreditCap struct {
	failedCredits int
	recordedAt    time.Time
}

const runwayCreditCapTTL = 5 * time.Minute

// RunwayVideoService persists tasks before upstream submission and recovers
// polling and settlement after restarts. No prompt or access token is stored.
type RunwayVideoService struct {
	db                   *sql.DB
	gateway              *OpenAIGatewayService
	keys                 *APIKeyService
	cancel               context.CancelFunc
	wg                   sync.WaitGroup
	mediaFlight          singleflight.Group
	mediaDirOverride     string
	mediaHTTPClient      *http.Client
	mediaFallbackKeyOnce sync.Once
	mediaFallbackKey     []byte
	policyPenalty        *PolicyPenaltyService
	autoPricing          *RunwayAutoPricingService
	creditCapMu          sync.Mutex
	creditCaps           map[int64]runwayAccountCreditCap
}

func ProvideRunwayVideoService(db *sql.DB, gateway *OpenAIGatewayService, keys *APIKeyService) *RunwayVideoService {
	s := &RunwayVideoService{db: db, gateway: gateway, keys: keys}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		timer := time.NewTicker(2 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				for n := 0; n < 16 && ctx.Err() == nil; n++ {
					if !s.processNext(ctx) {
						break
					}
				}
			}
		}
	}()
	return s
}

func (s *RunwayVideoService) Stop() {
	if s != nil && s.cancel != nil {
		s.cancel()
		s.wg.Wait()
	}
}

// SetPolicyPenaltyService attaches the tiered policy violation penalty service.
func (s *RunwayVideoService) SetPolicyPenaltyService(p *PolicyPenaltyService) {
	if s == nil {
		return
	}
	s.policyPenalty = p
}

// SetAutoPricingService attaches the zero-multiplier automatic cost pricing service.
func (s *RunwayVideoService) SetAutoPricingService(p *RunwayAutoPricingService) {
	if s == nil {
		return
	}
	s.autoPricing = p
}

// ResolveGroupPricingSnapshot returns the live zero-multiplier Runway pricing snapshot
// for group, falling back to built-in default auto-cost settings when unconfigured.
func (s *RunwayVideoService) ResolveGroupPricingSnapshot(ctx context.Context, group *Group) RunwayGroupPricingSnapshot {
	if s != nil && s.autoPricing != nil {
		return s.autoPricing.ResolveGroupPricing(ctx, group)
	}
	return DefaultRunwayGroupPricingSnapshot(group)
}

func (s *RunwayVideoService) penaltyService() *PolicyPenaltyService {
	if s != nil && s.policyPenalty != nil {
		return s.policyPenalty
	}
	return DefaultPolicyPenaltyService()
}

// EstimateVideoCost computes the expected flat 1x USD price of a parsed Runway video request
// so pre-audit policy rejections charge the exact same amount as normal submission.
func (s *RunwayVideoService) EstimateVideoCost(ctx context.Context, key *APIKey, req RunwayCreateRequest) (float64, bool) {
	if s == nil || key == nil || key.Group == nil {
		return 0, false
	}
	snap, err := s.priceRequest(ctx, key, req)
	if err != nil || snap.ActualCost <= 0 {
		return 0, false
	}
	return snap.ActualCost, true
}

func ValidateRunwayAccount(platform, accountType string, credentials map[string]any) error {
	return ValidateRunwayAccountForUpdate(platform, accountType, credentials, true)
}

// ValidateRunwayAccountForUpdate validates Runway session credentials during account
// updates. Only enforce JWT expiry when a new access_token is being submitted, so
// admins can still disable, re-group, change proxy, or annotate an expired account.
func ValidateRunwayAccountForUpdate(platform, accountType string, credentials map[string]any, checkTokenExpiry bool) error {
	if platform != PlatformRunway {
		if accountType == AccountTypeSession {
			return infraerrors.BadRequest("RUNWAY_ACCOUNT_TYPE", "session accounts require the Runway platform")
		}
		return nil
	}
	if accountType != AccountTypeSession {
		return infraerrors.BadRequest("RUNWAY_ACCOUNT_TYPE", "Runway accounts require session credentials")
	}
	account := &Account{Credentials: credentials}
	session := RunwaySessionFromAccount(account)
	if session.AccessToken == "" {
		return infraerrors.BadRequest("RUNWAY_ACCESS_TOKEN", "Runway access_token is required")
	}
	if checkTokenExpiry {
		if _, _, exp := ParseRunwayJWTClaims(session.AccessToken); exp != nil && *exp <= time.Now().Unix() {
			return infraerrors.BadRequest("RUNWAY_TOKEN_EXPIRED", "Runway access_token has expired; please sign in again to obtain a fresh token")
		}
	}
	if _, err := runwayWebTeamID(session); err != nil {
		return infraerrors.BadRequest("RUNWAY_WORKSPACE", "Runway workspace/team ID is required")
	}
	return nil
}

// NormalizeRunwayCredentials keeps team_id/workspace_id consistent and auto-syncs
// expires_at from a valid JWT access_token so manual/SSO token replacements never
// leave stale expiration timestamps behind.
func NormalizeRunwayCredentials(credentials map[string]any) {
	if len(credentials) == 0 {
		return
	}
	account := &Account{Credentials: credentials}
	session := RunwaySessionFromAccount(account)
	if teamID, err := runwayWebTeamID(session); err == nil {
		credentials["team_id"] = teamID
		credentials["workspace_id"] = teamID
	}
	if session.AccessToken != "" {
		if _, _, exp := ParseRunwayJWTClaims(session.AccessToken); exp != nil && *exp > 0 {
			credentials["expires_at"] = *exp
		}
	}
}

// RunwayWorkspaceIDFromCredentials extracts the normalized Runway workspace/team ID.
func RunwayWorkspaceIDFromCredentials(credentials map[string]any) string {
	if len(credentials) == 0 {
		return ""
	}
	account := &Account{Credentials: credentials}
	id, err := runwayWebTeamID(RunwaySessionFromAccount(account))
	if err != nil {
		return ""
	}
	return id
}

func runwayPrice(_ *OpenAIGatewayService, _ context.Context, key *APIKey, req RunwayCreateRequest) (RunwayPriceSnapshot, error) {
	var p RunwayPriceSnapshot
	if key == nil || key.Group == nil {
		return p, ErrRunwayPricing
	}
	pricingSnap := DefaultRunwayGroupPricingSnapshot(key.Group)
	charge, err := ResolveRunwayChargeWithSnapshot(key.Group, req, &pricingSnap)
	if err != nil {
		return p, err
	}
	return RunwayPriceSnapshot{
		TotalCost:  charge.TotalCost,
		ActualCost: charge.ActualCost,
		Multiplier: charge.Multiplier,
	}, nil
}

func (s *RunwayVideoService) priceRequest(ctx context.Context, key *APIKey, req RunwayCreateRequest) (RunwayPriceSnapshot, error) {
	var p RunwayPriceSnapshot
	if key == nil || key.Group == nil {
		return p, ErrRunwayPricing
	}
	pricingSnap := s.ResolveGroupPricingSnapshot(ctx, key.Group)
	charge, err := ResolveRunwayChargeWithSnapshot(key.Group, req, &pricingSnap)
	if err != nil {
		return p, err
	}
	return RunwayPriceSnapshot{
		TotalCost:  charge.TotalCost,
		ActualCost: charge.ActualCost,
		Multiplier: charge.Multiplier,
	}, nil
}

// EffectiveGroupVideoRateMultiplier returns the effective multiplier applied to
// video model per-second prices for a group.
// Runway video pricing is strictly flat (1.0x, zero multiplier, no VIP/user rate overrides);
// non-Runway platforms (e.g. Grok) retain their configured group/independent video multiplier.
func EffectiveGroupVideoRateMultiplier(g *Group, userRate *float64) float64 {
	if g == nil {
		return 1
	}
	if g.Platform == PlatformRunway {
		return 1
	}
	if g.VideoRateIndependent {
		if g.VideoRateMultiplier < 0 || math.IsNaN(g.VideoRateMultiplier) || math.IsInf(g.VideoRateMultiplier, 0) {
			return 0
		}
		return g.VideoRateMultiplier
	}
	rate := g.RateMultiplier
	if userRate != nil {
		rate = *userRate
	}
	if rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0
	}
	return rate
}

// ResolveRunwayModelPricingForGroup resolves flat 1.0x per-second USD prices across all
// supported resolutions of spec for a group using default auto-cost fallback when no
// per-model override is present.
func ResolveRunwayModelPricingForGroup(
	spec RunwayModelSpec,
	group *Group,
	_ float64,
) (basePerSec map[string]float64, effectivePerSec map[string]float64) {
	if group == nil {
		return nil, nil
	}
	snap := DefaultRunwayGroupPricingSnapshot(group)
	perSec, _ := ResolveRunwayModelPricingWithSnapshot(spec, group, &snap)
	if len(perSec) == 0 {
		return nil, nil
	}
	eff := make(map[string]float64, len(perSec))
	for k, v := range perSec {
		eff[k] = v
	}
	return perSec, eff
}

// RunwayVideoQuote is a zero-charge pre-flight cost estimate returned by
// GET/POST /v1/videos/estimate and /v1/videos/quote.
type RunwayVideoQuote struct {
	DryRun                           bool               `json:"dry_run"`
	Billable                         bool               `json:"billable"`
	Model                            string             `json:"model"`
	DisplayName                      string             `json:"display_name"`
	Provider                         string             `json:"provider"`
	Resolution                       string             `json:"resolution"`
	Duration                         int                `json:"duration"`
	Ratio                            string             `json:"ratio"`
	PricingUnit                      string             `json:"pricing_unit"`
	PricingSource                    string             `json:"pricing_source,omitempty"`
	USDPer100Credits                 float64            `json:"usd_per_100_credits,omitempty"`
	BasePricePerSecondUSD            float64            `json:"base_price_per_second_usd"`
	EffectiveMultiplier              float64            `json:"effective_multiplier"`
	EffectivePricePerSecondUSD       float64            `json:"effective_price_per_second_usd"`
	EstimatedTotalCostUSD            float64            `json:"estimated_total_cost_usd"`
	EstimatedActualCostUSD           float64            `json:"estimated_actual_cost_usd"`
	Formula                          string             `json:"formula"`
	UpstreamCredits                  int                `json:"upstream_credits,omitempty"`
	GroupID                          int64              `json:"group_id"`
	GroupName                        string             `json:"group_name,omitempty"`
	AvailableResolutionsUSDPerSecond map[string]float64 `json:"available_resolutions_usd_per_second,omitempty"`
}

// RunwayVideoPricingModelItem describes one priced video model for an API key's group.
type RunwayVideoPricingModelItem struct {
	Model                       string             `json:"model"`
	DisplayName                 string             `json:"display_name"`
	Provider                    string             `json:"provider"`
	Aliases                     []string           `json:"aliases,omitempty"`
	Resolutions                 []string           `json:"resolutions"`
	DefaultResolution           string             `json:"default_resolution"`
	Ratios                      []string           `json:"ratios"`
	DefaultRatio                string             `json:"default_ratio"`
	MinDuration                 int                `json:"min_duration"`
	MaxDuration                 int                `json:"max_duration"`
	AllowedDurations            []int              `json:"allowed_durations,omitempty"`
	DefaultDuration             int                `json:"default_duration"`
	SupportsAudio               bool               `json:"supports_audio"`
	PricingSources              map[string]string  `json:"pricing_sources,omitempty"`
	BasePricesUSDPerSecond      map[string]float64 `json:"base_prices_usd_per_second"`
	EffectivePricesUSDPerSecond map[string]float64 `json:"effective_prices_usd_per_second"`
	EffectiveMultiplier         float64            `json:"effective_multiplier"`
	DefaultDurationEstimateUSD  *float64           `json:"default_duration_estimate_usd,omitempty"`
}

// RunwayVideoPricingCatalog is the live video rate card returned by GET /v1/videos/pricing.
type RunwayVideoPricingCatalog struct {
	DryRun                   bool                          `json:"dry_run"`
	PricingUnit              string                        `json:"pricing_unit"`
	PricingMode              string                        `json:"pricing_mode,omitempty"`
	USDPer100Credits         float64                       `json:"usd_per_100_credits,omitempty"`
	Formula                  string                        `json:"formula"`
	EstimateEndpoint         string                        `json:"estimate_endpoint"`
	GroupID                  int64                         `json:"group_id"`
	GroupName                string                        `json:"group_name,omitempty"`
	GroupPlatform            string                        `json:"group_platform"`
	RateMultiplier           float64                       `json:"rate_multiplier"`
	EffectiveVideoMultiplier float64                       `json:"effective_video_multiplier"`
	VideoRateIndependent     bool                          `json:"video_rate_independent"`
	Models                   []RunwayVideoPricingModelItem `json:"models"`
}

// ResolveEffectiveVideoMultiplier returns the exact Runway video billing multiplier (always 1.0 flat).
func (s *RunwayVideoService) ResolveEffectiveVideoMultiplier(_ context.Context, _ *APIKey) float64 {
	return 1
}

// QuoteVideoRequest computes an exact zero-charge cost estimate using the same pricing
// function as Create(), without holding balance or touching upstream Runway APIs.
func (s *RunwayVideoService) QuoteVideoRequest(ctx context.Context, key *APIKey, req RunwayCreateRequest) (*RunwayVideoQuote, error) {
	if key == nil || key.Group == nil {
		return nil, ErrRunwayPricing
	}
	spec, ok := LookupRunwayModelSpec(req.Model)
	if !ok {
		return nil, infraerrors.BadRequest("RUNWAY_UNSUPPORTED", fmt.Sprintf("Unsupported Runway model: %s", req.Model))
	}
	pricingSnap := s.ResolveGroupPricingSnapshot(ctx, key.Group)
	charge, err := ResolveRunwayChargeWithSnapshot(key.Group, req, &pricingSnap)
	if err != nil {
		return nil, err
	}
	availEff, _ := ResolveRunwayModelPricingWithSnapshot(spec, key.Group, &pricingSnap)
	unit := "usd_per_credit"
	if charge.PricingSource == "model_override" {
		unit = "usd_per_second"
	}
	return &RunwayVideoQuote{
		DryRun:                           true,
		Billable:                         false,
		Model:                            spec.ID,
		DisplayName:                      spec.DisplayName,
		Provider:                         spec.Provider,
		Resolution:                       charge.Resolution,
		Duration:                         charge.DurationSeconds,
		Ratio:                            req.Ratio,
		PricingUnit:                      unit,
		PricingSource:                    charge.PricingSource,
		USDPer100Credits:                 charge.EffectiveUSDPer100Credits,
		BasePricePerSecondUSD:            charge.BasePricePerSecondUSD,
		EffectiveMultiplier:              1,
		EffectivePricePerSecondUSD:       charge.EffectivePricePerSecondUSD,
		EstimatedTotalCostUSD:            charge.TotalCost,
		EstimatedActualCostUSD:           charge.ActualCost,
		Formula:                          charge.Formula,
		UpstreamCredits:                  charge.TotalCredits,
		GroupID:                          key.Group.ID,
		GroupName:                        key.Group.Name,
		AvailableResolutionsUSDPerSecond: availEff,
	}, nil
}

// ListVideoPricingForKey returns all live flat-rate Runway video model prices for key's group.
func (s *RunwayVideoService) ListVideoPricingForKey(ctx context.Context, key *APIKey) (*RunwayVideoPricingCatalog, error) {
	if key == nil || key.Group == nil {
		return nil, ErrRunwayPricing
	}
	pricingSnap := s.ResolveGroupPricingSnapshot(ctx, key.Group)
	specs := AllRunwayModelSpecs()
	items := make([]RunwayVideoPricingModelItem, 0, len(specs))
	allowlistOn := key.Group.ModelAllowlistEnabled()
	for _, spec := range specs {
		if allowlistOn && !key.Group.ModelAllowlist.Allows(spec.ID) {
			continue
		}
		perSecMap, sourceMap := ResolveRunwayModelPricingWithSnapshot(spec, key.Group, &pricingSnap)
		if len(perSecMap) == 0 {
			continue
		}
		baseMap := make(map[string]float64, len(perSecMap))
		for k, v := range perSecMap {
			baseMap[k] = v
		}
		pricedRes := make([]string, 0, len(perSecMap))
		for _, res := range spec.Resolutions {
			if _, ok := perSecMap[res]; ok {
				pricedRes = append(pricedRes, res)
			}
		}
		var defaultEst *float64
		if spec.DefaultDuration > 0 {
			if charge, err := ResolveRunwayChargeWithSnapshot(key.Group, RunwayCreateRequest{
				Model:           spec.ID,
				Resolution:      spec.DefaultResolution,
				DurationSeconds: spec.DefaultDuration,
			}, &pricingSnap); err == nil {
				v := charge.ActualCost
				defaultEst = &v
			}
		}
		items = append(items, RunwayVideoPricingModelItem{
			Model:                       spec.ID,
			DisplayName:                 spec.DisplayName,
			Provider:                    spec.Provider,
			Aliases:                     append([]string(nil), spec.Aliases...),
			Resolutions:                 pricedRes,
			DefaultResolution:           spec.DefaultResolution,
			Ratios:                      append([]string(nil), spec.Ratios...),
			DefaultRatio:                spec.DefaultRatio,
			MinDuration:                 spec.MinDuration,
			MaxDuration:                 spec.MaxDuration,
			AllowedDurations:            append([]int(nil), spec.AllowedDurations...),
			DefaultDuration:             spec.DefaultDuration,
			SupportsAudio:               spec.SupportsAudio,
			PricingSources:              sourceMap,
			BasePricesUSDPerSecond:      baseMap,
			EffectivePricesUSDPerSecond: perSecMap,
			EffectiveMultiplier:         1,
			DefaultDurationEstimateUSD:  defaultEst,
		})
	}
	return &RunwayVideoPricingCatalog{
		DryRun:                   true,
		PricingUnit:              "usd_per_second",
		PricingMode:              pricingSnap.EffectiveMode,
		USDPer100Credits:         pricingSnap.EffectiveUSDPer100Credits,
		Formula:                  "credits * usd_per_100_credits / 100 (or per-model override * duration_seconds)",
		EstimateEndpoint:         "/v1/videos/estimate",
		GroupID:                  key.Group.ID,
		GroupName:                key.Group.Name,
		GroupPlatform:            key.Group.Platform,
		RateMultiplier:           1,
		EffectiveVideoMultiplier: 1,
		VideoRateIndependent:     true,
		Models:                   items,
	}, nil
}

func formatCompactUSD(v float64) string {
	s := fmt.Sprintf("%.6f", v)
	s = strings.TrimRight(s, "0")
	if strings.HasSuffix(s, ".") {
		return s + "00"
	}
	parts := strings.SplitN(s, ".", 2)
	if len(parts) == 2 && len(parts[1]) < 2 {
		return s + strings.Repeat("0", 2-len(parts[1]))
	}
	return s
}

func (s *RunwayVideoService) session(account *Account) RunwaySession {
	session := RunwaySessionFromAccount(account)
	session.AccountID = account.ID
	session.Upstream = s.gateway.httpUpstream
	session.ProxyURL = upstreamModelsProxyURL(account)
	return session
}

func runwaySafeKey(key *APIKey) APIKey {
	group := &Group{ID: key.Group.ID, Platform: key.Group.Platform, RateMultiplier: key.Group.RateMultiplier,
		VideoRateIndependent: key.Group.VideoRateIndependent, VideoRateMultiplier: key.Group.VideoRateMultiplier,
		SubscriptionType: key.Group.SubscriptionType, VideoModelPrices: key.Group.VideoModelPrices}
	return APIKey{ID: key.ID, UserID: key.UserID, User: &User{ID: key.UserID}, GroupID: key.GroupID, Group: group,
		Quota: key.Quota, RateLimit5h: key.RateLimit5h, RateLimit1d: key.RateLimit1d, RateLimit7d: key.RateLimit7d}
}

func (s *RunwayVideoService) Find(ctx context.Context, key *APIKey, id string) (*RunwayVideoJob, error) {
	job, err := s.load(ctx, "id=$1 AND user_id=$2 AND api_key_id=$3 AND group_id=$4", RunwayTaskKey(id), key.UserID, key.ID, key.Group.ID)
	if err == nil && job.Settled && job.Status == "succeeded" && time.Since(job.LastPolledAt) > time.Minute && s.gateway != nil && s.gateway.accountRepo != nil {
		account, loadErr := s.gateway.accountRepo.GetByID(ctx, job.AccountID)
		if loadErr == nil {
			task, refreshErr := RunwayAdapter().GetTask(ctx, s.session(account), job.UpstreamID)
			if refreshErr == nil && task.Status == "succeeded" && task.VideoURL != "" {
				job.Task = task
				job.LastPolledAt = time.Now().UTC()
				_ = s.save(ctx, job, 0)
			}
		}
	}
	return job, err
}

// FindByIDUnscoped looks up a task by its canonical ID without API-key scoping.
// Callers MUST authenticate access (e.g., via VerifyMediaSignature) before invoking.
func (s *RunwayVideoService) FindByIDUnscoped(ctx context.Context, id string) (*RunwayVideoJob, error) {
	if s == nil || s.db == nil {
		return nil, ErrRunwayTaskNotFound
	}
	return s.load(ctx, "id=$1", RunwayTaskKey(id))
}

func (s *RunwayVideoService) load(ctx context.Context, where string, args ...any) (*RunwayVideoJob, error) {
	var payload []byte
	var lease string
	err := s.db.QueryRowContext(ctx, "SELECT payload,lease_id FROM runway_video_tasks WHERE "+where, args...).Scan(&payload, &lease)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRunwayTaskNotFound
	}
	if err != nil {
		return nil, err
	}
	var job RunwayVideoJob
	if err = json.Unmarshal(payload, &job); err != nil {
		return nil, err
	}
	job.Lease = lease
	return &job, nil
}

func (s *RunwayVideoService) save(ctx context.Context, job *RunwayVideoJob, delay time.Duration) error {
	return s.saveWithLease(ctx, job, delay, 0)
}

func (s *RunwayVideoService) saveWithLease(ctx context.Context, job *RunwayVideoJob, nextPollDelay, leaseDuration time.Duration) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	var res sql.Result
	if leaseDuration > 0 {
		leaseSeconds := int64(math.Ceil(leaseDuration.Seconds()))
		res, err = s.db.ExecContext(ctx, `UPDATE runway_video_tasks SET status=$2,settled=$3,account_id=$4,payload=$5,
        next_poll_at=$6,lease_until=NOW()+($7 * INTERVAL '1 second'),updated_at=NOW() WHERE id=$1 AND lease_id=$8`,
			job.ID, job.Status, job.Settled, job.AccountID, string(payload), time.Now().Add(nextPollDelay), leaseSeconds, job.Lease)
	} else {
		res, err = s.db.ExecContext(ctx, `UPDATE runway_video_tasks SET status=$2,settled=$3,account_id=$4,payload=$5,
        next_poll_at=$6,lease_until=NOW(),updated_at=NOW() WHERE id=$1 AND lease_id=$7`,
			job.ID, job.Status, job.Settled, job.AccountID, string(payload), time.Now().Add(nextPollDelay), job.Lease)
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return fmt.Errorf("Runway task lease changed")
	}
	return err
}

func (s *RunwayVideoService) holdCommand(job *RunwayVideoJob, action string) *BatchImageBalanceHoldCommand {
	batchID := "runway-video:" + job.ID
	id := BatchImageHoldRequestID(batchID)
	if action == "capture" {
		id = BatchImageCaptureRequestID(batchID)
	}
	if action == "release" {
		id = BatchImageReleaseRequestID(batchID)
	}
	cmd := &BatchImageBalanceHoldCommand{RequestID: id, APIKeyID: job.APIKeyID, UserID: job.UserID,
		BatchID: batchID, HoldAmount: job.Price.ActualCost, RequestPayloadHash: job.RequestHash}
	if action == "capture" {
		cmd.ActualAmount = cmd.HoldAmount
	}
	return cmd
}

func (s *RunwayVideoService) Create(ctx context.Context, key *APIKey, body []byte, idempotencyKey string) (*RunwayVideoJob, error) {
	req, err := ParseRunwayRequest(body)
	if err != nil {
		return nil, infraerrors.BadRequest("RUNWAY_INVALID_REQUEST", err.Error())
	}
	spec, ok := LookupRunwayModelSpec(req.Model)
	if !ok {
		return nil, infraerrors.BadRequest("RUNWAY_UNSUPPORTED", fmt.Sprintf("Unsupported Runway model: %s", req.Model))
	}
	hasImage := req.HasAnyInputImage()
	if hasImage && !spec.SupportsImageToVideo {
		return nil, infraerrors.BadRequest("RUNWAY_UNSUPPORTED", fmt.Sprintf("%s does not support image-to-video", spec.DisplayName))
	}
	if !hasImage && !spec.SupportsTextToVideo {
		return nil, infraerrors.BadRequest("RUNWAY_IMAGE_REQUIRED", fmt.Sprintf("%s requires an input image (use /v1/image_to_video)", spec.DisplayName))
	}
	if key.Group.IsSubscriptionType() {
		return nil, infraerrors.BadRequest("RUNWAY_BALANCE_GROUP", "Runway requires a balance-billed group")
	}
	if len(idempotencyKey) > 256 {
		return nil, infraerrors.BadRequest("RUNWAY_IDEMPOTENCY_KEY", "Idempotency-Key is too long")
	}
	canonical, _ := json.Marshal(req)
	hash := HashUsageRequestPayload(canonical)
	if idempotencyKey == "" {
		idempotencyKey = uuid.NewString()
	}
	idemHash := HashUsageRequestPayload([]byte(idempotencyKey))
	old, err := s.load(ctx, "user_id=$1 AND api_key_id=$2 AND idempotency_hash=$3", key.UserID, key.ID, idemHash)
	if err == nil {
		if old.RequestHash != hash || old.GroupID != key.Group.ID {
			return nil, ErrUsageBillingRequestConflict
		}
		return old, nil
	}
	if !errors.Is(err, ErrRunwayTaskNotFound) {
		return nil, err
	}
	price, err := s.priceRequest(ctx, key, req)
	if err != nil {
		return nil, err
	}
	requiredCredits := RunwayCreditsForResolution(req.Model, req.DurationSeconds, req.Resolution)
	excludedAccounts := make(map[int64]struct{})
	selection, err := s.selectEligibleRunwayAccount(ctx, key, req, requiredCredits, excludedAccounts)
	if err != nil {
		return nil, err
	}
	releaseSlot := func() {
		if selection != nil && selection.ReleaseFunc != nil {
			fn := selection.ReleaseFunc
			selection.ReleaseFunc = nil
			fn()
		}
	}
	defer func() { releaseSlot() }()
	account := selection.Account
	inboundEndpoint := "/v1/text_to_video"
	if hasImage {
		inboundEndpoint = "/v1/image_to_video"
	}
	job := &RunwayVideoJob{ID: RunwayTaskKey(uuid.NewString()), UserID: key.UserID, APIKeyID: key.ID, GroupID: key.Group.ID,
		AccountID: account.ID, Model: req.Model, Duration: req.DurationSeconds, Resolution: req.Resolution, Price: price,
		KeySnapshot: runwaySafeKey(key), Status: "preparing", CreatedAt: time.Now().UTC(), RequestHash: hash,
		InboundEndpoint: inboundEndpoint, Lease: uuid.NewString()}
	created, err := s.insert(ctx, job, idemHash)
	if err != nil {
		return nil, err
	}
	if !created {
		old, err = s.load(ctx, "user_id=$1 AND api_key_id=$2 AND idempotency_hash=$3", key.UserID, key.ID, idemHash)
		if err == nil && (old.RequestHash != hash || old.GroupID != key.Group.ID) {
			return nil, ErrUsageBillingRequestConflict
		}
		return old, err
	}
	// Durable holds and all later transitions use independent, bounded contexts.
	// Allow extra upload headroom when multi-image reference_images are attached.
	workTimeout := 110 * time.Second
	if len(req.ReferenceImages) > 1 {
		workTimeout = 180 * time.Second
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), workTimeout)
	defer cancel()
	if _, err = s.gateway.usageBillingRepo.ReserveBatchImageBalance(work, s.holdCommand(job, "hold")); err != nil {
		job.Status = "failed"
		job.Failure = "balance_reservation_failed"
		_ = s.save(work, job, 0)
		return nil, err
	}
	_ = s.gateway.billingCacheService.InvalidateUserBalance(work, job.UserID)
	job.Status = "submitting"
	// Atomically persist status, account_id, and the 5-minute creation lease before upstream submission.
	if err = s.saveWithLease(work, job, 5*time.Minute, 5*time.Minute); err != nil {
		return nil, err
	}
	var task RunwayTask
	const maxAccountFailovers = 3
	for attempt := 0; attempt <= maxAccountFailovers; attempt++ {
		task, err = RunwayAdapter().CreateTask(work, s.session(account), req)
		if err == nil {
			break
		}
		reason, isInsuffCredits, canFailover := shouldFailoverRunwayAccount(err)
		if isInsuffCredits && requiredCredits > 0 {
			s.recordAccountInsufficientCredits(account.ID, requiredCredits)
		}
		if canFailover && attempt < maxAccountFailovers && work.Err() == nil {
			var httpErr *RunwayHTTPError
			upstreamDetail := ""
			if errors.As(err, &httpErr) {
				upstreamDetail = httpErr.UpstreamMessage
			}
			logger.LegacyPrintf("service.runway", "account failover id=%s account=%d reason=%s required_credits=%d detail=%q",
				job.ID, account.ID, reason, requiredCredits, upstreamDetail)
			excludedAccounts[account.ID] = struct{}{}
			releaseSlot()
			nextSelection, selErr := s.selectEligibleRunwayAccount(work, key, req, requiredCredits, excludedAccounts)
			if selErr != nil || nextSelection == nil || nextSelection.Account == nil {
				break
			}
			selection = nextSelection
			account = selection.Account
			job.AccountID = account.ID
			if saveErr := s.saveWithLease(work, job, 5*time.Minute, 5*time.Minute); saveErr != nil {
				logger.LegacyPrintf("service.runway", "failover lease persistence failed id=%s next_account=%d err=%v", job.ID, account.ID, saveErr)
				break
			}
			continue
		}
		break
	}
	if err != nil {
		job.recordSubmissionError(err)
		var httpErr *RunwayHTTPError
		isPolicyRejection := errors.As(err, &httpErr) && httpErr.PolicyViolation
		if isPolicyRejection {
			// Upstream explicitly rejected for NSFW / content policy violation:
			// capture held 1x (no refund) + apply tiered 2x / 4x penalty + 3rd-strike email.
			s.settleRunwayPolicyViolation(work, job, "Runway 上游内容安全审核拒绝（提交阶段）")
		}
		// For non-ambiguous non-policy rejections, release the balance hold immediately
		// so users/agents can retry right away without hitting a transient 2s hold lock.
		// If the inline release fails, job.Settled stays false and the durable worker retries.
		policyPenaltyPending := isPolicyRejection && s.penaltyService() != nil && s.penaltyService().GetConfig(work).Enabled
		if job.Status == "failed" && !job.Settled && !policyPenaltyPending && s.gateway != nil && s.gateway.usageBillingRepo != nil {
			if _, relErr := s.gateway.usageBillingRepo.ReleaseBatchImageBalance(work, s.holdCommand(job, "release")); relErr == nil {
				if s.gateway.billingCacheService != nil {
					_ = s.gateway.billingCacheService.InvalidateUserBalance(work, job.UserID)
				}
				job.Settled = true
			} else {
				logger.LegacyPrintf("service.runway", "inline balance release deferred to worker id=%s err=%v", job.ID, relErr)
			}
		}
		if detail := job.SubmissionError; detail != nil {
			upstreamMsg := ""
			if errors.As(err, &httpErr) {
				upstreamMsg = httpErr.UpstreamMessage
			}
			logger.LegacyPrintf("service.runway", "submission failed id=%s account=%d stage=%s http_status=%d code=%s detail=%q status=%s settled=%t",
				job.ID, job.AccountID, detail.Stage, detail.HTTPStatus, detail.Code, upstreamMsg, job.Status, job.Settled)
		}
		if saveErr := s.save(work, job, 0); saveErr != nil {
			logger.LegacyPrintf("service.runway", "submission failure could not be saved id=%s", job.ID)
		}
		return job, nil
	}
	job.UpstreamID = task.ID
	job.Status = task.Status
	job.Task = task
	// Creation responses may report success without returning artifacts. Fetch
	// status before settlement so the output and duration are both verified.
	if job.Status == "succeeded" {
		job.Status = "running"
	}
	if err = s.save(work, job, 15*time.Second); err != nil {
		logger.LegacyPrintf("service.runway", "task persistence needs reconciliation local=%s upstream=%s", job.ID, task.ID)
		return nil, err
	}
	return job, nil
}

func shouldFailoverRunwayAccount(err error) (reason string, insufficientCredits bool, ok bool) {
	var httpErr *RunwayHTTPError
	if !errors.As(err, &httpErr) || httpErr == nil || httpErr.Ambiguous || httpErr.PolicyViolation {
		return "", false, false
	}
	if httpErr.InsufficientCredits {
		return "insufficient_credits", true, true
	}
	if httpErr.Stage == "workspace_cooldown" {
		return "workspace_cooldown", false, true
	}
	if httpErr.Status == http.StatusUnauthorized || httpErr.Status == http.StatusForbidden {
		switch httpErr.Stage {
		case "create_session", "create_asset_group", "create_upload", "complete_upload", "create_dataset", "submit_task":
			return "upstream_auth_failed", false, true
		}
	}
	return "", false, false
}

func (s *RunwayVideoService) recordAccountInsufficientCredits(accountID int64, requiredCredits int) {
	if s == nil || accountID <= 0 || requiredCredits <= 0 {
		return
	}
	now := time.Now().UTC()
	s.creditCapMu.Lock()
	defer s.creditCapMu.Unlock()
	if s.creditCaps == nil {
		s.creditCaps = make(map[int64]runwayAccountCreditCap)
	}
	if existing, ok := s.creditCaps[accountID]; ok && now.Sub(existing.recordedAt) <= runwayCreditCapTTL {
		if existing.failedCredits > 0 && existing.failedCredits < requiredCredits {
			requiredCredits = existing.failedCredits
		}
	}
	s.creditCaps[accountID] = runwayAccountCreditCap{
		failedCredits: requiredCredits,
		recordedAt:    now,
	}
}

func (s *RunwayVideoService) isAccountRecentlyInsufficientFor(account *Account, requiredCredits int) bool {
	if s == nil || account == nil || account.ID <= 0 || requiredCredits <= 0 {
		return false
	}
	s.creditCapMu.Lock()
	defer s.creditCapMu.Unlock()
	if len(s.creditCaps) == 0 {
		return false
	}
	capEntry, ok := s.creditCaps[account.ID]
	if !ok {
		return false
	}
	if time.Since(capEntry.recordedAt) > runwayCreditCapTTL {
		delete(s.creditCaps, account.ID)
		return false
	}
	// If admin refreshed Runway credits after this failure, invalidate the stale watermark.
	if updatedAt, ok := runwayAccountMetadataUpdatedAt(account); ok && updatedAt > capEntry.recordedAt.Unix() {
		delete(s.creditCaps, account.ID)
		return false
	}
	return requiredCredits >= capEntry.failedCredits
}

func (s *RunwayVideoService) selectEligibleRunwayAccount(
	ctx context.Context,
	key *APIKey,
	req RunwayCreateRequest,
	requiredCredits int,
	excluded map[int64]struct{},
) (*AccountSelectionResult, error) {
	const maxScanAttempts = 8
	skippedLowCredits := false
	var lastAccountErr error
	for attempt := 0; attempt < maxScanAttempts; attempt++ {
		selection, _, err := s.gateway.SelectAccountWithSchedulerForCapability(ctx, key.GroupID, "", "", req.Model, excluded,
			OpenAIUpstreamTransportHTTPSSE, OpenAIEndpointCapabilityRunway, false, false, false, PlatformRunway)
		if err != nil {
			if errors.Is(err, ErrNoAvailableAccounts) {
				if skippedLowCredits {
					return nil, ErrRunwayInsufficientCredits
				}
				if lastAccountErr != nil {
					return nil, lastAccountErr
				}
			}
			return nil, err
		}
		if selection == nil || selection.Account == nil {
			if skippedLowCredits {
				return nil, ErrRunwayInsufficientCredits
			}
			if lastAccountErr != nil {
				return nil, lastAccountErr
			}
			return nil, ErrNoAvailableAccounts
		}
		if !selection.Acquired {
			if selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
			return nil, ErrRunwayBusy
		}
		account := selection.Account
		if requiredCredits > 0 {
			if cachedCredits, ok := runwayAccountCachedCredits(account); ok && cachedCredits < requiredCredits {
				logger.LegacyPrintf("service.runway", "skipping low-credit Runway account id=%d cached_credits=%d required_credits=%d model=%s duration=%d resolution=%s",
					account.ID, cachedCredits, requiredCredits, req.Model, req.DurationSeconds, req.Resolution)
				if selection.ReleaseFunc != nil {
					selection.ReleaseFunc()
				}
				excluded[account.ID] = struct{}{}
				skippedLowCredits = true
				continue
			}
			if s.isAccountRecentlyInsufficientFor(account, requiredCredits) {
				logger.LegacyPrintf("service.runway", "skipping recently credit-exhausted Runway account id=%d required_credits=%d model=%s duration=%d resolution=%s",
					account.ID, requiredCredits, req.Model, req.DurationSeconds, req.Resolution)
				if selection.ReleaseFunc != nil {
					selection.ReleaseFunc()
				}
				excluded[account.ID] = struct{}{}
				skippedLowCredits = true
				continue
			}
		}
		// The candidate projection intentionally excludes secrets. Validate only
		// after the scheduler hydrates the full account, before admitting a job or
		// reserving funds. Never put access tokens into candidate metadata.
		if err := ValidateRunwayAccount(account.Platform, account.Type, account.Credentials); err != nil {
			if selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
			excluded[account.ID] = struct{}{}
			lastAccountErr = err
			continue
		}
		if !account.IsModelSupported(req.Model) || account.GetMappedModel(req.Model) != req.Model {
			if selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
			excluded[account.ID] = struct{}{}
			lastAccountErr = infraerrors.BadRequest("RUNWAY_MODEL_MAPPING", "Enable the requested Runway model on this account")
			continue
		}
		return selection, nil
	}
	if skippedLowCredits {
		return nil, ErrRunwayInsufficientCredits
	}
	if lastAccountErr != nil {
		return nil, lastAccountErr
	}
	return nil, ErrNoAvailableAccounts
}

func runwayAccountMetadataUpdatedAt(account *Account) (int64, bool) {
	if account == nil || account.Extra == nil {
		return 0, false
	}
	rawMeta, ok := account.Extra[RunwayMetadataExtraKey]
	if !ok || rawMeta == nil {
		return 0, false
	}
	meta, ok := rawMeta.(map[string]any)
	if !ok || meta == nil {
		return 0, false
	}
	return parseRunwayMetadataInt64(meta["updated_at"])
}

func parseRunwayMetadataInt64(raw any) (int64, bool) {
	switch v := raw.(type) {
	case int:
		return int64(v), true
	case int32:
		return int64(v), true
	case int64:
		return v, true
	case uint64:
		if v <= math.MaxInt64 {
			return int64(v), true
		}
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			return int64(math.Floor(v)), true
		}
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
	}
	return 0, false
}

func runwayAccountCachedCredits(account *Account) (int, bool) {
	if account == nil || account.Extra == nil {
		return 0, false
	}
	rawMeta, ok := account.Extra[RunwayMetadataExtraKey]
	if !ok || rawMeta == nil {
		return 0, false
	}
	meta, ok := rawMeta.(map[string]any)
	if !ok || meta == nil {
		return 0, false
	}
	rawCredits, exists := meta["credits_remaining"]
	if !exists || rawCredits == nil {
		return 0, false
	}
	val, ok := parseRunwayMetadataInt64(rawCredits)
	if !ok {
		return 0, false
	}
	if val < 0 {
		return 0, true
	}
	return int(val), true
}

func (job *RunwayVideoJob) recordSubmissionError(err error) {
	job.Status = "submission_unknown"
	job.Failure = "upstream_submission_uncertain"
	var httpErr *RunwayHTTPError
	if errors.As(err, &httpErr) {
		job.SubmissionError = &runwaySubmissionError{
			Stage:      httpErr.Stage,
			HTTPStatus: httpErr.Status,
			Code:       httpErr.UpstreamCode,
		}
		if !httpErr.Ambiguous {
			job.Status = "failed"
			if httpErr.PolicyViolation {
				job.Failure = "content_policy_violation"
			} else if httpErr.InsufficientCredits {
				job.Failure = "upstream_insufficient_credits"
			} else {
				job.Failure = "upstream_rejected"
			}
		}
	}
}

// settleRunwayPolicyViolation captures the held 1x video balance (non-refundable),
// increments the user's policy violation counter, deducts the remaining 2x/4x delta,
// and triggers the 3rd-strike user warning email when enabled.
func (s *RunwayVideoService) settleRunwayPolicyViolation(ctx context.Context, job *RunwayVideoJob, reason string) bool {
	if s == nil || job == nil {
		return false
	}
	if job.Settled {
		return true
	}
	penaltySvc := s.penaltyService()
	if penaltySvc == nil || !penaltySvc.GetConfig(ctx).Enabled {
		return false
	}
	alreadyCaptured := 0.0
	if s.gateway != nil && s.gateway.usageBillingRepo != nil && job.Price.ActualCost > 0 {
		if _, err := s.gateway.usageBillingRepo.CaptureBatchImageBalance(ctx, s.holdCommand(job, "capture")); err != nil {
			logger.LegacyPrintf("service.runway", "policy violation capture failed id=%s err=%v", job.ID, err)
		} else {
			alreadyCaptured = job.Price.ActualCost
			if s.gateway.billingCacheService != nil {
				_ = s.gateway.billingCacheService.InvalidateUserBalance(ctx, job.UserID)
			}
		}
	}
	apiKeyID := job.APIKeyID
	groupID := job.GroupID
	userEmail := ""
	if job.KeySnapshot.User != nil {
		userEmail = job.KeySnapshot.User.Email
	}
	res, err := penaltySvc.RecordViolationAndCharge(ctx, PolicyPenaltyInput{
		UserID:          job.UserID,
		UserEmail:       userEmail,
		APIKeyID:        &apiKeyID,
		GroupID:         &groupID,
		RequestID:       job.ID,
		Source:          PolicyPenaltySourceUpstreamRunway,
		RequestType:     PolicyPenaltyRequestTypeVideo,
		Protocol:        "runway_video",
		Model:           job.Model,
		Reason:          reason,
		BaseCostUSD:     job.Price.ActualCost,
		AlreadyCaptured: alreadyCaptured,
	})
	if err != nil {
		logger.LegacyPrintf("service.runway", "policy violation penalty charge failed id=%s err=%v", job.ID, err)
	}
	if res != nil && res.Applied {
		job.Status = "failed"
		job.Failure = res.ClientNotice
		job.Settled = true
		return true
	}
	return false
}

func (s *RunwayVideoService) processNext(parent context.Context) bool {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	lease := uuid.NewString()
	var payload []byte
	err := s.db.QueryRowContext(ctx, `UPDATE runway_video_tasks SET lease_id=$1,lease_until=NOW()+INTERVAL '2 minutes'
        WHERE id=(SELECT id FROM runway_video_tasks WHERE settled=FALSE AND status<>'submission_unknown'
        AND next_poll_at<=NOW() AND lease_until<=NOW() ORDER BY next_poll_at FOR UPDATE SKIP LOCKED LIMIT 1)
        RETURNING payload`, lease).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		logger.LegacyPrintf("service.runway", "worker claim failed: %v", err)
		return false
	}
	var job RunwayVideoJob
	if err = json.Unmarshal(payload, &job); err != nil {
		return false
	}
	job.Lease = lease
	err = s.advance(ctx, &job)
	if err != nil {
		logger.LegacyPrintf("service.runway", "task advance failed id=%s: %v", job.ID, err)
		job.Failure = "status_or_settlement_retry_pending"
	}
	delay := 20 * time.Second
	var upstream *RunwayHTTPError
	if errors.As(err, &upstream) {
		if upstream.Status == 401 || upstream.Status == 403 {
			delay = 5 * time.Minute
			job.Failure = "upstream_authentication_required"
		}
		if upstream.Status == 429 {
			delay = time.Minute
		}
	}
	if saveErr := s.save(ctx, &job, delay); saveErr != nil {
		logger.LegacyPrintf("service.runway", "worker save failed id=%s: %v", job.ID, saveErr)
	}
	return true
}

func (s *RunwayVideoService) advance(ctx context.Context, job *RunwayVideoJob) error {
	switch job.Status {
	case "preparing":
		job.Status = "failed"
		job.Failure = "submission_not_started"
	case "submitting":
		job.Status = "submission_unknown"
		job.Failure = "upstream_submission_uncertain"
		return nil
	}
	if job.Status == "failed" || job.Status == "cancelled" {
		if job.Status == "failed" && (job.Failure == "content_policy_violation" || IsUpstreamContentPolicyRejection(job.Failure)) {
			if s.settleRunwayPolicyViolation(ctx, job, "Runway 上游内容安全审核拒绝："+strings.TrimSpace(job.Failure)) {
				return nil
			}
			if p := s.penaltyService(); p != nil && p.GetConfig(ctx).Enabled {
				return fmt.Errorf("policy violation settlement retry pending for task %s", job.ID)
			}
		}
		if _, err := s.gateway.usageBillingRepo.ReleaseBatchImageBalance(ctx, s.holdCommand(job, "release")); err != nil {
			return err
		}
		_ = s.gateway.billingCacheService.InvalidateUserBalance(ctx, job.UserID)
		job.Settled = true
		return nil
	}
	account, err := s.gateway.accountRepo.GetByID(ctx, job.AccountID)
	if err != nil {
		return err
	}
	if job.Status != "succeeded" || job.Task.VideoURL == "" {
		task, err := RunwayAdapter().GetTask(ctx, s.session(account), job.UpstreamID)
		if err != nil {
			return err
		}
		job.Task = task
		job.LastPolledAt = time.Now().UTC()
		job.Status = task.Status
		job.Failure = ""
		if task.Status == "failed" || task.Status == "cancelled" {
			if task.Status == "failed" && IsUpstreamContentPolicyRejection(task.FailureReason) {
				if s.settleRunwayPolicyViolation(ctx, job, "Runway 上游内容安全审核拒绝："+strings.TrimSpace(task.FailureReason)) {
					return nil
				}
				job.Failure = strings.TrimSpace(task.FailureReason)
				if p := s.penaltyService(); p != nil && p.GetConfig(ctx).Enabled {
					return fmt.Errorf("policy violation settlement retry pending for task %s", job.ID)
				}
			}
			if strings.TrimSpace(task.FailureReason) != "" {
				job.Failure = strings.TrimSpace(task.FailureReason)
			}
			return nil
		}
		if task.Status != "succeeded" || task.VideoURL == "" {
			if task.Status == "succeeded" {
				job.Status = "running"
			}
			return nil
		}
		if task.DurationSeconds > 0 && task.DurationSeconds != job.Duration {
			job.Status = "submission_unknown"
			job.Failure = "upstream_duration_mismatch"
			return nil
		}
	}
	if job.Task.VideoURL == "" {
		return fmt.Errorf("successful Runway task has no video output")
	}
	if _, err = s.gateway.usageBillingRepo.CaptureBatchImageBalance(ctx, s.holdCommand(job, "capture")); err != nil {
		return err
	}
	_ = s.gateway.billingCacheService.InvalidateUserBalance(ctx, job.UserID)
	result := &OpenAIForwardResult{RequestID: job.ID, ResponseID: job.ID, Model: job.Model, BillingModel: job.Model,
		UpstreamModel: job.Model, VideoCount: 1, VideoResolution: job.Resolution, VideoDurationSeconds: job.Duration,
		Duration: time.Since(job.CreatedAt), Usage: OpenAIUsage{OutputTokens: max(0, RunwayCreditsForResolution(job.Model, job.Duration, job.Resolution))}}
	inboundEndpoint := job.InboundEndpoint
	if inboundEndpoint == "" {
		inboundEndpoint = "/v1/text_to_video"
	}
	if err = s.gateway.RecordUsage(ctx, &OpenAIRecordUsageInput{Result: result, APIKey: &job.KeySnapshot,
		User: job.KeySnapshot.User, Account: account, RunwaySettlement: &job.Price, RequestPayloadHash: job.RequestHash,
		APIKeyService: s.keys, QuotaPlatform: PlatformRunway, PricingAt: job.CreatedAt,
		InboundEndpoint: inboundEndpoint, UpstreamEndpoint: "/v1/tasks"}); err != nil {
		return err
	}
	job.Settled = true
	s.PrefetchMedia(job)
	return nil
}

func (job *RunwayVideoJob) Public() map[string]any {
	status := job.Status
	switch status {
	case "preparing", "submitting":
		status = "queued"
	case "succeeded":
		if !job.Settled {
			status = "running"
		}
	}
	out := map[string]any{"id": job.ID, "status": status, "model": job.Model, "duration": job.Duration,
		"resolution": job.Resolution, "estimated_cost_usd": job.Price.ActualCost}
	if job.Settled && job.Status == "succeeded" {
		out["output"] = []string{job.Task.VideoURL}
		out["video_url"] = job.Task.VideoURL
		out["charged_cost_usd"] = job.Price.ActualCost
		if credits := RunwayCreditsForResolution(job.Model, job.Duration, job.Resolution); credits >= 0 {
			out["upstream_credits"] = credits
		}
	}
	if job.Failure != "" {
		out["failure_reason"] = job.Failure
	}
	if job.SubmissionError != nil {
		out["submission_error"] = job.SubmissionError
	}
	return out
}

func (s *RunwayVideoService) Login(ctx context.Context, proxyURL, identifier, password string) (*RunwayLoginResult, error) {
	var upstream HTTPUpstream
	if s != nil && s.gateway != nil {
		upstream = s.gateway.httpUpstream
	}
	return LoginRunwayWeb(ctx, upstream, proxyURL, identifier, password)
}

func (s *RunwayVideoService) InspectToken(ctx context.Context, proxyURL, rawInput string) (*RunwayLoginResult, error) {
	return s.InspectTokenForWorkspace(ctx, proxyURL, rawInput, "")
}

func (s *RunwayVideoService) InspectTokenForWorkspace(ctx context.Context, proxyURL, rawInput, preferredTeamID string) (*RunwayLoginResult, error) {
	var upstream HTTPUpstream
	if s != nil && s.gateway != nil {
		upstream = s.gateway.httpUpstream
	}
	return InspectRunwayWebTokenForWorkspace(ctx, upstream, proxyURL, rawInput, preferredTeamID)
}

// CountUnsettledTasks returns the number of unsettled video tasks for an account.
// Used to prevent changing a Runway account's workspace or user while tasks are in-flight.
func (s *RunwayVideoService) CountUnsettledTasks(ctx context.Context, accountID int64) (int, error) {
	if s == nil || s.db == nil || accountID <= 0 {
		return 0, nil
	}
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM runway_video_tasks WHERE account_id=$1 AND settled=FALSE", accountID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *RunwayVideoService) ListAccount(ctx context.Context, accountID int64) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT payload FROM runway_video_tasks WHERE account_id=$1 ORDER BY created_at DESC LIMIT 100", accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		var payload []byte
		if err = rows.Scan(&payload); err != nil {
			return nil, err
		}
		var job RunwayVideoJob
		if err = json.Unmarshal(payload, &job); err != nil {
			return nil, err
		}
		public := job.Public()
		public["upstream_id"] = job.UpstreamID
		public["settled"] = job.Settled
		result = append(result, public)
	}
	return result, rows.Err()
}

func (s *RunwayVideoService) Reconcile(ctx context.Context, accountID int64, id, action, upstreamID string) (*RunwayVideoJob, error) {
	if action != "attach" && action != "release" {
		return nil, infraerrors.BadRequest("RUNWAY_RECONCILE_ACTION", "Invalid reconciliation action")
	}
	if action == "attach" {
		if len(upstreamID) == 0 || len(upstreamID) > 128 {
			return nil, infraerrors.BadRequest("RUNWAY_UPSTREAM_ID", "Upstream task ID is required")
		}
		for _, ch := range upstreamID {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
				return nil, infraerrors.BadRequest("RUNWAY_UPSTREAM_ID", "Invalid upstream task ID")
			}
		}
	}
	var payload []byte
	lease := uuid.NewString()
	err := s.db.QueryRowContext(ctx, `UPDATE runway_video_tasks SET lease_id=$3,lease_until=NOW()+INTERVAL '30 seconds'
        WHERE id=$1 AND account_id=$2 AND status='submission_unknown' AND settled=FALSE AND lease_until<=NOW()
        RETURNING payload`, RunwayTaskKey(id), accountID, lease).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, infraerrors.Conflict("RUNWAY_TASK_STATE", "Task is busy or does not need reconciliation")
	}
	if err != nil {
		return nil, err
	}
	var job RunwayVideoJob
	if err = json.Unmarshal(payload, &job); err != nil {
		return nil, err
	}
	job.Lease = lease
	job.Failure = ""
	if action == "attach" {
		job.UpstreamID = upstreamID
		job.Status = "running"
	} else {
		job.Status = "failed"
		job.Failure = "confirmed_not_created"
	}
	if err = s.save(ctx, &job, 0); err != nil {
		return nil, err
	}
	logger.LegacyPrintf("service.runway", "admin reconciliation id=%s action=%s account=%d", job.ID, action, accountID)
	return &job, nil
}

// insert serializes Runway admissions for one API key. Pending video holds are
// included in its quota and spend windows until durable settlement completes.
func (s *RunwayVideoService) insert(ctx context.Context, job *RunwayVideoJob, idemHash string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var limits APIKey
	var groupID int64
	var status string
	err = tx.QueryRowContext(ctx, `SELECT quota,quota_used,rate_limit_5h,rate_limit_1d,rate_limit_7d,
        usage_5h,usage_1d,usage_7d,window_5h_start,window_1d_start,window_7d_start,group_id,status
        FROM api_keys WHERE id=$1 AND user_id=$2 AND deleted_at IS NULL FOR UPDATE`, job.APIKeyID, job.UserID).Scan(
		&limits.Quota, &limits.QuotaUsed, &limits.RateLimit5h, &limits.RateLimit1d, &limits.RateLimit7d,
		&limits.Usage5h, &limits.Usage1d, &limits.Usage7d, &limits.Window5hStart, &limits.Window1dStart, &limits.Window7dStart, &groupID, &status)
	if err != nil {
		return false, err
	}
	if groupID != job.GroupID || status != StatusActive {
		return false, ErrAPIKeyNotFound
	}
	var existingHash string
	var existingGroup int64
	err = tx.QueryRowContext(ctx, "SELECT request_hash,group_id FROM runway_video_tasks WHERE user_id=$1 AND api_key_id=$2 AND idempotency_hash=$3",
		job.UserID, job.APIKeyID, idemHash).Scan(&existingHash, &existingGroup)
	if err == nil {
		if existingHash != job.RequestHash || existingGroup != job.GroupID {
			return false, ErrUsageBillingRequestConflict
		}
		return false, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	var pending float64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM((payload->'price'->>'actual_cost')::numeric),0)
        FROM runway_video_tasks WHERE api_key_id=$1 AND settled=FALSE`, job.APIKeyID).Scan(&pending)
	if err != nil {
		return false, err
	}
	amount := pending + job.Price.ActualCost
	if limits.Quota > 0 && limits.QuotaUsed+amount > limits.Quota {
		return false, ErrAPIKeyQuotaExhausted
	}
	if limits.RateLimit5h > 0 && limits.EffectiveUsage5h()+amount > limits.RateLimit5h {
		return false, ErrAPIKeyRateLimit5hExceeded
	}
	if limits.RateLimit1d > 0 && limits.EffectiveUsage1d()+amount > limits.RateLimit1d {
		return false, ErrAPIKeyRateLimit1dExceeded
	}
	if limits.RateLimit7d > 0 && limits.EffectiveUsage7d()+amount > limits.RateLimit7d {
		return false, ErrAPIKeyRateLimit7dExceeded
	}
	payload, err := json.Marshal(job)
	if err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO runway_video_tasks
        (id,user_id,api_key_id,group_id,account_id,idempotency_hash,request_hash,status,payload,next_poll_at,lease_id,lease_until)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW()+INTERVAL '5 minutes',$10,NOW()+INTERVAL '5 minutes')
        ON CONFLICT (user_id,api_key_id,idempotency_hash) DO NOTHING`, job.ID, job.UserID, job.APIKeyID, job.GroupID, job.AccountID,
		idemHash, job.RequestHash, job.Status, string(payload), job.Lease)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return count == 1, nil
}
