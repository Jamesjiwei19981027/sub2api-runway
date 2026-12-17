package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
)

const (
	SettingKeyGroupDynamicRateConfigs = "group_dynamic_rate_configs"

	GroupDynamicRateAggMax = "max"
	GroupDynamicRateAggAvg = "avg"

	defaultGroupDynamicRateMarkupMultiplier = 1.5
	defaultGroupDynamicRateVIPMinMarkup     = 1.15
	defaultGroupDynamicRateStep             = 0.01
	defaultGroupDynamicRateMinChangePercent = 3.0
	defaultGroupDynamicRateCooldownMinutes  = 5
	defaultGroupDynamicRateConfirmCycles    = 1

	groupDynamicRateMaxMultiplierLimit = 100.0
	groupDynamicRateMinMultiplierLimit = 0.0001
	groupDynamicRateMaxMarkupLimit     = 10.0
	groupDynamicRateMaxCooldownMinutes = 24 * 60
	groupDynamicRateMaxConfirmCycles   = 10
	groupDynamicRateMaxRecentEvents    = 20

	groupDynamicRateEvalInterval         = time.Minute
	groupDynamicRateLeaderLockKey        = "group:dynamic:rate:leader"
	groupDynamicRateLeaderLockTTL        = 2 * time.Minute
	groupDynamicRateStoreRefreshInterval = 5 * time.Second
)

var (
	ErrGroupDynamicRateUnavailable = infraerrors.ServiceUnavailable(
		"GROUP_DYNAMIC_RATE_UNAVAILABLE", "group dynamic rate service is unavailable",
	)
)

// GroupDynamicVIPFloorProvider returns the live VIP/user-specific multiplier floor
// enforced when a group's dynamic cost-follow policy is active.
type GroupDynamicVIPFloorProvider interface {
	VIPFloorForGroup(groupID int64) float64
}

// GroupDynamicRateConfig defines the admin-configured, transparent cost-following
// pricing policy for a single group.
type GroupDynamicRateConfig struct {
	Enabled                 bool    `json:"enabled"`
	UpstreamAggregation     string  `json:"upstream_aggregation"` // "max" or "avg"
	MarkupMultiplier        float64 `json:"markup_multiplier"`    // regular user markup over upstream ref (e.g. 1.5)
	VIPMinMarkup            float64 `json:"vip_min_markup"`       // VIP floor markup (e.g. 1.15; 0 disables floor)
	MinRate                 float64 `json:"min_rate"`             // public selling floor
	MaxRate                 float64 `json:"max_rate"`             // public selling ceiling
	Step                    float64 `json:"step"`                 // round-up step (e.g. 0.01)
	MinChangePercent        float64 `json:"min_change_percent"`   // anti-flap minimum relative change %
	CooldownMinutes         int     `json:"cooldown_minutes"`     // minimum minutes between auto adjustments
	ConfirmCycles           int     `json:"confirm_cycles"`       // consecutive cycles required before auto apply
	AutoEnableAccountProbes bool    `json:"auto_enable_account_probes"`
}

// GroupDynamicRateEvent records a single transparent automatic/manual rate change.
type GroupDynamicRateEvent struct {
	Timestamp       time.Time `json:"timestamp"`
	OldRate         float64   `json:"old_rate"`
	NewRate         float64   `json:"new_rate"`
	OldVIPFloor     float64   `json:"old_vip_floor"`
	NewVIPFloor     float64   `json:"new_vip_floor"`
	UpstreamRefRate float64   `json:"upstream_ref_rate"`
	AccountCount    int       `json:"account_count"`
	Trigger         string    `json:"trigger"` // "auto", "probe", "manual"
	Reason          string    `json:"reason"`
}

// GroupDynamicRateState persists the live runtime telemetry and debounce state.
type GroupDynamicRateState struct {
	LastUpstreamRefRate      float64                 `json:"last_upstream_ref_rate"`
	LastUpstreamAccountCount int                     `json:"last_upstream_account_count"`
	CurrentRate              float64                 `json:"current_rate"`
	VIPFloorRate             float64                 `json:"vip_floor_rate"`
	PendingTargetRate        float64                 `json:"pending_target_rate,omitempty"`
	PendingConfirmCount      int                     `json:"pending_confirm_count,omitempty"`
	LastEvaluatedAt          *time.Time              `json:"last_evaluated_at,omitempty"`
	LastAdjustedAt           *time.Time              `json:"last_adjusted_at,omitempty"`
	LastAdjustmentReason     string                  `json:"last_adjustment_reason,omitempty"`
	RecentEvents             []GroupDynamicRateEvent `json:"recent_events,omitempty"`
}

// GroupDynamicRateEntry bundles config and state for one group in settings JSON.
type GroupDynamicRateEntry struct {
	GroupID int64                  `json:"group_id"`
	Config  GroupDynamicRateConfig `json:"config"`
	State   GroupDynamicRateState  `json:"state"`
}

// GroupDynamicRateAccountSample shows each upstream account's live cost rate for admin preview.
type GroupDynamicRateAccountSample struct {
	AccountID             int64                          `json:"account_id"`
	AccountName           string                         `json:"account_name"`
	AccountType           string                         `json:"account_type"`
	Status                string                         `json:"status"`
	Schedulable           bool                           `json:"schedulable"`
	EffectiveRate         float64                        `json:"effective_rate"`
	ProbeEnabled          bool                           `json:"probe_enabled"`
	RateSyncEnabled       bool                           `json:"rate_sync_enabled"`
	ProbeStatus           string                         `json:"probe_status,omitempty"`
	ProbeSource           string                         `json:"probe_source,omitempty"`
	AwaitingCalibration   bool                           `json:"awaiting_calibration,omitempty"`
	UpstreamBalanceUSD    *float64                       `json:"upstream_balance_usd,omitempty"`
	TokenInflationAnomaly *UpstreamTokenInflationAnomaly `json:"token_inflation_anomaly,omitempty"`
}

// GroupDynamicRateDetail is returned to admin UI for inspection and live preview.
type GroupDynamicRateDetail struct {
	GroupID               int64                           `json:"group_id"`
	GroupName             string                          `json:"group_name"`
	GroupRateMultiplier   float64                         `json:"group_rate_multiplier"`
	Config                GroupDynamicRateConfig          `json:"config"`
	State                 GroupDynamicRateState           `json:"state"`
	PreviewUpstreamRef    float64                         `json:"preview_upstream_ref"`
	PreviewTargetRate     float64                         `json:"preview_target_rate"`
	PreviewVIPFloorRate   float64                         `json:"preview_vip_floor_rate"`
	PreviewAccountCount   int                             `json:"preview_account_count"`
	UpstreamAccountSample []GroupDynamicRateAccountSample `json:"upstream_accounts"`
}

// PublicGroupDynamicRate is exposed to authenticated end users so pricing is
// 100% transparent without leaking upstream cost internals.
type PublicGroupDynamicRate struct {
	Enabled        bool       `json:"enabled"`
	CurrentRate    float64    `json:"current_rate"`
	MinRate        float64    `json:"min_rate"`
	MaxRate        float64    `json:"max_rate"`
	VIPFloorRate   float64    `json:"vip_floor_rate,omitempty"`
	LastAdjustedAt *time.Time `json:"last_adjusted_at,omitempty"`
}

// DefaultGroupDynamicRateConfig builds safe, sane defaults based on the group's current rate.
func DefaultGroupDynamicRateConfig(currentGroupRate float64) GroupDynamicRateConfig {
	minRate := currentGroupRate
	if math.IsNaN(minRate) || math.IsInf(minRate, 0) || minRate < groupDynamicRateMinMultiplierLimit {
		minRate = 0.1
	}
	minRate = roundFloat4(minRate)
	maxRate := roundFloat4(math.Max(minRate*3.0, math.Min(minRate+0.25, 1.0)))
	if maxRate < minRate {
		maxRate = minRate
	}
	if maxRate > groupDynamicRateMaxMultiplierLimit {
		maxRate = groupDynamicRateMaxMultiplierLimit
	}
	return GroupDynamicRateConfig{
		Enabled:                 false,
		UpstreamAggregation:     GroupDynamicRateAggMax,
		MarkupMultiplier:        defaultGroupDynamicRateMarkupMultiplier,
		VIPMinMarkup:            defaultGroupDynamicRateVIPMinMarkup,
		MinRate:                 minRate,
		MaxRate:                 maxRate,
		Step:                    defaultGroupDynamicRateStep,
		MinChangePercent:        defaultGroupDynamicRateMinChangePercent,
		CooldownMinutes:         defaultGroupDynamicRateCooldownMinutes,
		ConfirmCycles:           defaultGroupDynamicRateConfirmCycles,
		AutoEnableAccountProbes: true,
	}
}

// NormalizeAndValidateGroupDynamicRateConfig enforces finite bounds and prevents
// unsafe pricing configs (NaN/Inf, zero/negative caps, inverted min/max, etc.).
func NormalizeAndValidateGroupDynamicRateConfig(in GroupDynamicRateConfig) (GroupDynamicRateConfig, error) {
	cfg := in
	cfg.UpstreamAggregation = strings.ToLower(strings.TrimSpace(cfg.UpstreamAggregation))
	if cfg.UpstreamAggregation == "" {
		cfg.UpstreamAggregation = GroupDynamicRateAggMax
	}
	if cfg.UpstreamAggregation != GroupDynamicRateAggMax && cfg.UpstreamAggregation != GroupDynamicRateAggAvg {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "upstream_aggregation must be 'max' or 'avg'")
	}

	if cfg.MarkupMultiplier == 0 {
		cfg.MarkupMultiplier = defaultGroupDynamicRateMarkupMultiplier
	}
	if math.IsNaN(cfg.MarkupMultiplier) || math.IsInf(cfg.MarkupMultiplier, 0) ||
		cfg.MarkupMultiplier < 1.0 || cfg.MarkupMultiplier > groupDynamicRateMaxMarkupLimit {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "markup_multiplier must be between 1.0 and 10.0")
	}
	cfg.MarkupMultiplier = roundFloat4(cfg.MarkupMultiplier)

	if math.IsNaN(cfg.VIPMinMarkup) || math.IsInf(cfg.VIPMinMarkup, 0) ||
		(cfg.VIPMinMarkup != 0 && (cfg.VIPMinMarkup < 1.0 || cfg.VIPMinMarkup > groupDynamicRateMaxMarkupLimit)) {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "vip_min_markup must be 0 (disabled) or between 1.0 and 10.0")
	}
	cfg.VIPMinMarkup = roundFloat4(cfg.VIPMinMarkup)

	if math.IsNaN(cfg.MinRate) || math.IsInf(cfg.MinRate, 0) ||
		cfg.MinRate < groupDynamicRateMinMultiplierLimit || cfg.MinRate > groupDynamicRateMaxMultiplierLimit {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "min_rate must be between 0.0001 and 100")
	}
	cfg.MinRate = roundFloat4(cfg.MinRate)

	if math.IsNaN(cfg.MaxRate) || math.IsInf(cfg.MaxRate, 0) ||
		cfg.MaxRate < cfg.MinRate || cfg.MaxRate > groupDynamicRateMaxMultiplierLimit {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "max_rate must be >= min_rate and <= 100")
	}
	cfg.MaxRate = roundFloat4(cfg.MaxRate)

	if cfg.Step == 0 {
		cfg.Step = defaultGroupDynamicRateStep
	}
	if math.IsNaN(cfg.Step) || math.IsInf(cfg.Step, 0) || cfg.Step < groupDynamicRateMinMultiplierLimit || cfg.Step > 1.0 {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "step must be between 0.0001 and 1.0")
	}
	cfg.Step = roundFloat4(cfg.Step)

	if math.IsNaN(cfg.MinChangePercent) || math.IsInf(cfg.MinChangePercent, 0) ||
		cfg.MinChangePercent < 0 || cfg.MinChangePercent > 100 {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "min_change_percent must be between 0 and 100")
	}
	cfg.MinChangePercent = math.Round(cfg.MinChangePercent*100) / 100

	if cfg.CooldownMinutes < 0 || cfg.CooldownMinutes > groupDynamicRateMaxCooldownMinutes {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "cooldown_minutes must be between 0 and 1440")
	}

	if cfg.ConfirmCycles == 0 {
		cfg.ConfirmCycles = defaultGroupDynamicRateConfirmCycles
	}
	if cfg.ConfirmCycles < 1 || cfg.ConfirmCycles > groupDynamicRateMaxConfirmCycles {
		return cfg, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_CONFIG", "confirm_cycles must be between 1 and 10")
	}

	return cfg, nil
}

// roundUpToStep rounds value UP to the nearest multiple of step, guarding against
// IEEE-754 representation artifacts on exact multiples (e.g. 0.15 / 0.01).
func roundUpToStep(value, step float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0
	}
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return roundFloat4(value)
	}
	units := value / step
	ceiled := math.Ceil(units - 1e-9)
	if ceiled < 1 {
		ceiled = 1
	}
	return roundFloat4(ceiled * step)
}

// ComputeGroupDynamicRateTarget computes the public selling multiplier and the
// VIP/user-specific protective floor multiplier from an upstream reference rate.
// Both values are guaranteed finite, bounded by [MinRate, MaxRate] / [0, targetRate].
func ComputeGroupDynamicRateTarget(cfg GroupDynamicRateConfig, upstreamRef float64) (targetRate float64, vipFloorRate float64) {
	if upstreamRef <= 0 || math.IsNaN(upstreamRef) || math.IsInf(upstreamRef, 0) {
		return 0, 0
	}
	rawTarget := upstreamRef * cfg.MarkupMultiplier
	steppedTarget := roundUpToStep(rawTarget, cfg.Step)
	targetRate = steppedTarget
	if targetRate < cfg.MinRate {
		targetRate = cfg.MinRate
	}
	if targetRate > cfg.MaxRate {
		targetRate = cfg.MaxRate
	}
	targetRate = roundFloat4(targetRate)

	if cfg.VIPMinMarkup > 0 {
		rawVIP := upstreamRef * cfg.VIPMinMarkup
		steppedVIP := roundUpToStep(rawVIP, cfg.Step)
		vipFloorRate = steppedVIP
		if vipFloorRate > targetRate {
			vipFloorRate = targetRate
		}
		if vipFloorRate > cfg.MaxRate {
			vipFloorRate = cfg.MaxRate
		}
		vipFloorRate = roundFloat4(vipFloorRate)
	}
	return targetRate, vipFloorRate
}

// GroupDynamicRateService continuously monitors upstream account billing rates
// and transparently updates billing multipliers + VIP floor protection without
// human intervention or spammy emails.
type GroupDynamicRateService struct {
	settingRepo          SettingRepository
	groupRepo            GroupRepository
	accountRepo          AccountRepository
	authCacheInvalidator APIKeyAuthCacheInvalidator
	probeService         *UpstreamBillingProbeService

	lockCache  LeaderLockCache
	db         *sql.DB
	instanceID string
	now        func() time.Time

	mu                 sync.RWMutex
	entries            map[int64]*GroupDynamicRateEntry
	loaded             bool
	lastStoreRefreshAt time.Time
	evalMu             sync.Mutex
	parentCtx          context.Context
	parentCancel       context.CancelFunc
	wg                 sync.WaitGroup
	started            bool
	stopped            bool
}

func NewGroupDynamicRateService(
	settingRepo SettingRepository,
	groupRepo GroupRepository,
	accountRepo AccountRepository,
	authCacheInvalidator APIKeyAuthCacheInvalidator,
	probeService *UpstreamBillingProbeService,
) *GroupDynamicRateService {
	ctx, cancel := context.WithCancel(context.Background())
	return &GroupDynamicRateService{
		settingRepo:          settingRepo,
		groupRepo:            groupRepo,
		accountRepo:          accountRepo,
		authCacheInvalidator: authCacheInvalidator,
		probeService:         probeService,
		instanceID:           uuid.NewString(),
		now:                  time.Now,
		entries:              make(map[int64]*GroupDynamicRateEntry),
		parentCtx:            ctx,
		parentCancel:         cancel,
	}
}

func (s *GroupDynamicRateService) SetLeaderLock(lockCache LeaderLockCache, db *sql.DB) {
	if s == nil {
		return
	}
	s.lockCache = lockCache
	s.db = db
}

// ProvideGroupDynamicRateService constructs, links, and starts the background
// dynamic-rate synchronization service.
func ProvideGroupDynamicRateService(
	settingRepo SettingRepository,
	groupRepo GroupRepository,
	accountRepo AccountRepository,
	authCacheInvalidator APIKeyAuthCacheInvalidator,
	probeService *UpstreamBillingProbeService,
	gatewayService *GatewayService,
	openAIGatewayService *OpenAIGatewayService,
	apiKeyService *APIKeyService,
	lockCache LeaderLockCache,
	db *sql.DB,
) *GroupDynamicRateService {
	svc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, authCacheInvalidator, probeService)
	svc.SetLeaderLock(lockCache, db)
	if gatewayService != nil {
		gatewayService.SetDynamicVIPFloorProvider(svc)
	}
	if openAIGatewayService != nil {
		openAIGatewayService.SetDynamicVIPFloorProvider(svc)
	}
	if apiKeyService != nil {
		apiKeyService.SetDynamicVIPFloorProvider(svc)
	}
	if probeService != nil {
		probeService.SetOnAccountRateUpdated(func(ctx context.Context, accountID int64) {
			svc.EvaluateForAccount(ctx, accountID)
		})
	}
	svc.Start()
	return svc
}

func (s *GroupDynamicRateService) Start() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.started || s.stopped {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.wg.Add(1)
	s.mu.Unlock()
	go s.runLoop()
}

func (s *GroupDynamicRateService) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	s.parentCancel()
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *GroupDynamicRateService) runLoop() {
	defer s.wg.Done()
	// Warm in-memory cache immediately on startup so VIPFloorForGroup is live from request #1.
	loadCtx, cancel := context.WithTimeout(s.parentCtx, 10*time.Second)
	_ = s.ensureLoaded(loadCtx)
	cancel()

	_ = s.runScheduledCycle(s.parentCtx)
	ticker := time.NewTicker(groupDynamicRateEvalInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.parentCtx.Done():
			return
		case <-ticker.C:
			if err := s.runScheduledCycle(s.parentCtx); err != nil {
				logger.LegacyPrintf("service.group_dynamic_rate", "scheduled_cycle_failed: err=%v", err)
			}
		}
	}
}

func (s *GroupDynamicRateService) runScheduledCycle(ctx context.Context) error {
	if s == nil {
		return nil
	}

	now := s.currentTime()
	lockKey := fmt.Sprintf("%s:%d", groupDynamicRateLeaderLockKey, now.Unix()/int64(groupDynamicRateEvalInterval/time.Second))
	release, acquired, err := s.tryAcquireLeaderLock(ctx, lockKey)
	if err != nil {
		return err
	}
	if !acquired {
		return nil
	}
	defer release()

	return s.EvaluateAll(ctx, "auto")
}

func (s *GroupDynamicRateService) tryAcquireLeaderLock(ctx context.Context, key string) (func(), bool, error) {
	lockCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if s.lockCache != nil {
		acquired, err := s.lockCache.TryAcquireLeaderLock(lockCtx, key, s.instanceID, groupDynamicRateLeaderLockTTL)
		if err != nil {
			return nil, false, err
		}
		if !acquired {
			return nil, false, nil
		}
		return func() {
			releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer releaseCancel()
			_ = s.lockCache.ReleaseLeaderLock(releaseCtx, key, s.instanceID)
		}, true, nil
	}
	if s.db != nil {
		return tryAcquireDBAdvisoryLockWithError(lockCtx, s.db, hashAdvisoryLockID(key))
	}
	return func() {}, true, nil
}

// VIPFloorForGroup returns the active VIP protective multiplier floor for groupID
// (0 when dynamic cost-follow or VIP floor protection is inactive).
// The returned floor is always capped by the group's live public rate so user-facing
// rate endpoints (/api/v1/groups/rates) and billing stay 100% consistent even during
// pending confirm/cooldown windows.
func (s *GroupDynamicRateService) VIPFloorForGroup(groupID int64) float64 {
	if s == nil || groupID <= 0 {
		return 0
	}
	s.refreshFromStoreIfStale()
	s.mu.RLock()
	entry := s.entries[groupID]
	if entry == nil || !entry.Config.Enabled || entry.Config.VIPMinMarkup <= 0 {
		s.mu.RUnlock()
		return 0
	}
	floor := entry.State.VIPFloorRate
	currentRate := entry.State.CurrentRate
	s.mu.RUnlock()
	if floor <= 0 || math.IsNaN(floor) || math.IsInf(floor, 0) {
		return 0
	}
	if currentRate > 0 && floor > currentRate {
		floor = currentRate
	}
	return floor
}

// GroupDynamicPublicRateProvider exposes the live dynamic (upstream-cost-follow)
// public multiplier of a group. Billing uses it so real deductions follow the
// dynamic rate, while user-facing display keeps the admin's manual
// groups.rate_multiplier.
type GroupDynamicPublicRateProvider interface {
	DynamicPublicRateForGroup(groupID int64) (float64, bool)
}

// DynamicPublicRateForGroup returns the applied dynamic public rate for groupID.
// ok is false when dynamic follow is disabled/unconfigured or the rate is not yet
// initialised, in which case billing must fall back to the manual group rate.
func (s *GroupDynamicRateService) DynamicPublicRateForGroup(groupID int64) (float64, bool) {
	if s == nil || groupID <= 0 {
		return 0, false
	}
	s.refreshFromStoreIfStale()
	s.mu.RLock()
	entry := s.entries[groupID]
	if entry == nil || !entry.Config.Enabled {
		s.mu.RUnlock()
		return 0, false
	}
	rate := entry.State.CurrentRate
	s.mu.RUnlock()
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0, false
	}
	return roundFloat4(rate), true
}

// GetPublicDynamicRates returns the public, user-safe dynamic rate metadata for
// all enabled groups (never exposes upstream cost ratios).
func (s *GroupDynamicRateService) GetPublicDynamicRates(ctx context.Context) (map[int64]PublicGroupDynamicRate, error) {
	if s == nil {
		return map[int64]PublicGroupDynamicRate{}, nil
	}
	if err := s.ensureLoaded(ctx); err != nil {
		return nil, err
	}
	s.refreshFromStoreIfStale()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[int64]PublicGroupDynamicRate, len(s.entries))
	for groupID, entry := range s.entries {
		if entry == nil || !entry.Config.Enabled {
			continue
		}
		vipFloor := entry.State.VIPFloorRate
		if entry.State.CurrentRate > 0 && vipFloor > entry.State.CurrentRate {
			vipFloor = entry.State.CurrentRate
		}
		out[groupID] = PublicGroupDynamicRate{
			Enabled:        true,
			CurrentRate:    entry.State.CurrentRate,
			MinRate:        entry.Config.MinRate,
			MaxRate:        entry.Config.MaxRate,
			VIPFloorRate:   vipFloor,
			LastAdjustedAt: cloneTimePtr(entry.State.LastAdjustedAt),
		}
	}
	return out, nil
}

// ListEntries returns all configured dynamic-rate entries for admin overview.
func (s *GroupDynamicRateService) ListEntries(ctx context.Context) (map[int64]*GroupDynamicRateEntry, error) {
	if s == nil {
		return map[int64]*GroupDynamicRateEntry{}, nil
	}
	if err := s.ensureLoaded(ctx); err != nil {
		return nil, err
	}
	s.refreshFromStoreIfStale()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[int64]*GroupDynamicRateEntry, len(s.entries))
	for id, entry := range s.entries {
		out[id] = cloneGroupDynamicRateEntry(entry)
	}
	return out, nil
}

// GetGroupDetail returns the config, live runtime state, and live upstream preview for one group.
func (s *GroupDynamicRateService) GetGroupDetail(ctx context.Context, groupID int64) (*GroupDynamicRateDetail, error) {
	if s == nil || s.groupRepo == nil {
		return nil, ErrGroupDynamicRateUnavailable
	}
	if err := s.ensureLoaded(ctx); err != nil {
		return nil, err
	}
	s.refreshFromStoreIfStale()
	group, err := s.groupRepo.GetByID(ctx, groupID)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	existing := cloneGroupDynamicRateEntry(s.entries[groupID])
	s.mu.RUnlock()

	cfg := DefaultGroupDynamicRateConfig(group.RateMultiplier)
	state := GroupDynamicRateState{CurrentRate: group.RateMultiplier}
	if existing != nil {
		cfg = existing.Config
		state = existing.State
		if state.CurrentRate <= 0 {
			state.CurrentRate = group.RateMultiplier
		}
	}

	now := s.currentTime()
	refRate, activeCount, samples, err := s.inspectGroupUpstreamRates(ctx, groupID, cfg.UpstreamAggregation, now)
	if err != nil {
		return nil, err
	}
	previewTarget, previewVIP := ComputeGroupDynamicRateTarget(cfg, refRate)
	return &GroupDynamicRateDetail{
		GroupID:   group.ID,
		GroupName: group.Name,
		// Keep the group API contract intact: dynamic billing state is exposed
		// separately from the admin's manually configured group multiplier.
		GroupRateMultiplier:   group.RateMultiplier,
		Config:                cfg,
		State:                 state,
		PreviewUpstreamRef:    refRate,
		PreviewTargetRate:     previewTarget,
		PreviewVIPFloorRate:   previewVIP,
		PreviewAccountCount:   activeCount,
		UpstreamAccountSample: samples,
	}, nil
}

// SaveGroupConfig validates and persists the dynamic-rate config for a group.
// When enabled && AutoEnableAccountProbes is set, automatically activates upstream
// billing probing & rate sync on custom-relay API-key accounts in the group.
// When applyNow is true and enabled is true, immediately syncs the group rate.
func (s *GroupDynamicRateService) SaveGroupConfig(
	ctx context.Context,
	groupID int64,
	in GroupDynamicRateConfig,
	applyNow bool,
) (*GroupDynamicRateDetail, error) {
	if s == nil || s.groupRepo == nil || s.settingRepo == nil {
		return nil, ErrGroupDynamicRateUnavailable
	}
	cfg, err := NormalizeAndValidateGroupDynamicRateConfig(in)
	if err != nil {
		return nil, err
	}
	group, err := s.groupRepo.GetByID(ctx, groupID)
	if err != nil {
		return nil, err
	}
	if group.IsSubscriptionType() && cfg.Enabled {
		return nil, infraerrors.BadRequest("INVALID_DYNAMIC_RATE_GROUP", "dynamic rate following is only supported for standard pay-as-you-go groups")
	}

	s.evalMu.Lock()
	if err := s.reloadFromStore(ctx); err != nil {
		s.evalMu.Unlock()
		return nil, err
	}
	s.mu.Lock()
	entry := s.entries[groupID]
	if entry == nil {
		entry = &GroupDynamicRateEntry{
			GroupID: groupID,
			State:   GroupDynamicRateState{CurrentRate: group.RateMultiplier},
		}
		s.entries[groupID] = entry
	}
	entry.Config = cfg
	if entry.State.CurrentRate <= 0 {
		entry.State.CurrentRate = group.RateMultiplier
	}
	if !cfg.Enabled {
		entry.State.VIPFloorRate = 0
		entry.State.PendingTargetRate = 0
		entry.State.PendingConfirmCount = 0
	}
	snapshotMap := s.cloneAllLocked()
	s.mu.Unlock()

	if err := s.persistEntries(ctx, snapshotMap); err != nil {
		s.evalMu.Unlock()
		return nil, err
	}
	s.evalMu.Unlock()

	if cfg.Enabled && cfg.AutoEnableAccountProbes {
		bootstrapIDs := s.ensureGroupAccountsProbeEnabled(ctx, groupID)
		if len(bootstrapIDs) > 0 && s.probeService != nil {
			go func(ids []int64) {
				probeCtx, cancel := context.WithTimeout(s.parentCtx, 30*time.Second)
				defer cancel()
				_ = s.probeService.ProbeAccounts(probeCtx, ids)
			}(bootstrapIDs)
		}
	}
	if !cfg.Enabled && s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByGroupID(ctx, groupID)
	}
	if cfg.Enabled && applyNow {
		if _, err := s.SyncGroupNow(ctx, groupID); err != nil {
			return nil, err
		}
	}
	return s.GetGroupDetail(ctx, groupID)
}

// SyncGroupNow forces an immediate evaluation and rate application for a group,
// bypassing debounce confirmation count and cooldown.
func (s *GroupDynamicRateService) SyncGroupNow(ctx context.Context, groupID int64) (*GroupDynamicRateDetail, error) {
	if s == nil || s.groupRepo == nil {
		return nil, ErrGroupDynamicRateUnavailable
	}
	s.evalMu.Lock()
	defer s.evalMu.Unlock()
	if err := s.reloadFromStore(ctx); err != nil {
		return nil, err
	}
	if err := s.evaluateGroupLocked(ctx, groupID, "manual", true); err != nil {
		return nil, err
	}
	return s.GetGroupDetail(ctx, groupID)
}

// EvaluateForAccount immediately re-evaluates all enabled dynamic-rate groups
// that contain accountID right after an upstream billing probe updates its rate.
func (s *GroupDynamicRateService) EvaluateForAccount(ctx context.Context, accountID int64) {
	if s == nil || accountID <= 0 || s.accountRepo == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	evalCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	s.evalMu.Lock()
	defer s.evalMu.Unlock()
	if err := s.reloadFromStore(evalCtx); err != nil {
		return
	}
	groupIDs := s.enabledGroupIDs()
	if len(groupIDs) == 0 {
		return
	}
	for _, groupID := range groupIDs {
		accounts, err := s.accountRepo.ListByGroup(evalCtx, groupID)
		if err != nil {
			continue
		}
		contains := false
		for i := range accounts {
			if accounts[i].ID == accountID {
				contains = true
				break
			}
		}
		if contains {
			if err := s.evaluateGroupLocked(evalCtx, groupID, "probe", false); err != nil {
				slog.Warn("group_dynamic_rate_probe_eval_failed", "group_id", groupID, "account_id", accountID, "error", err)
			}
		}
	}
}

// EvaluateAll evaluates every enabled dynamic-rate group.
func (s *GroupDynamicRateService) EvaluateAll(ctx context.Context, trigger string) error {
	if s == nil {
		return nil
	}
	s.evalMu.Lock()
	defer s.evalMu.Unlock()
	if err := s.reloadFromStore(ctx); err != nil {
		return err
	}
	groupIDs := s.enabledGroupIDs()
	var firstErr error
	for _, groupID := range groupIDs {
		if err := s.evaluateGroupLocked(ctx, groupID, trigger, false); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *GroupDynamicRateService) enabledGroupIDs() []int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]int64, 0, len(s.entries))
	for id, entry := range s.entries {
		if entry != nil && entry.Config.Enabled {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (s *GroupDynamicRateService) evaluateGroupLocked(ctx context.Context, groupID int64, trigger string, force bool) error {
	s.mu.RLock()
	entry := cloneGroupDynamicRateEntry(s.entries[groupID])
	s.mu.RUnlock()
	if entry == nil || !entry.Config.Enabled {
		return nil
	}

	group, err := s.groupRepo.GetByID(ctx, groupID)
	if err != nil {
		if errors.Is(err, ErrGroupNotFound) {
			return nil
		}
		return err
	}
	if !group.IsActive() || group.IsSubscriptionType() {
		return nil
	}

	if entry.Config.AutoEnableAccountProbes {
		s.ensureGroupAccountsProbeEnabled(ctx, groupID)
	}

	now := s.currentTime().UTC()
	refRate, activeCount, _, err := s.inspectGroupUpstreamRates(ctx, groupID, entry.Config.UpstreamAggregation, now)
	if err != nil {
		return err
	}

	entry.State.LastEvaluatedAt = &now
	entry.State.LastUpstreamRefRate = refRate
	entry.State.LastUpstreamAccountCount = activeCount
	if entry.State.CurrentRate <= 0 {
		// One-time seed only: before the decoupling the dynamic follow wrote its
		// computed rate into groups.rate_multiplier, so the group row carries the
		// last applied dynamic rate. From now on groups.rate_multiplier stays the
		// admin's manual (user-facing) rate and the dynamic rate lives here.
		entry.State.CurrentRate = group.RateMultiplier
	}

	if activeCount == 0 || refRate <= 0 {
		entry.State.PendingTargetRate = 0
		entry.State.PendingConfirmCount = 0
		return s.saveEntryLocked(ctx, entry)
	}

	targetRate, vipFloor := ComputeGroupDynamicRateTarget(entry.Config, refRate)
	if targetRate <= 0 {
		return s.saveEntryLocked(ctx, entry)
	}

	oldGroupRate := roundFloat4(entry.State.CurrentRate)
	if oldGroupRate <= 0 {
		oldGroupRate = roundFloat4(group.RateMultiplier)
	}
	oldVIPFloor := roundFloat4(entry.State.VIPFloorRate)

	groupRateChanged := !equalBillingMultiplier(oldGroupRate, targetRate)
	vipFloorChanged := !equalBillingMultiplier(oldVIPFloor, vipFloor)

	if !groupRateChanged {
		entry.State.PendingTargetRate = 0
		entry.State.PendingConfirmCount = 0
		// Even when public group rate stays at min_rate, always refresh VIP protective floor immediately!
		if vipFloorChanged {
			entry.State.VIPFloorRate = vipFloor
			entry.State.LastAdjustmentReason = fmt.Sprintf("vip_floor_updated: %.4f -> %.4f (upstream=%.4f)", oldVIPFloor, vipFloor, refRate)
		}
		return s.saveEntryLocked(ctx, entry)
	}

	// Relative change threshold check (bypassed on manual force sync).
	if !force && entry.Config.MinChangePercent > 0 && oldGroupRate > 0 {
		relPct := math.Abs(targetRate-oldGroupRate) / oldGroupRate * 100.0
		if relPct+1e-9 < entry.Config.MinChangePercent {
			entry.State.PendingTargetRate = 0
			entry.State.PendingConfirmCount = 0
			if vipFloorChanged {
				entry.State.VIPFloorRate = vipFloor
			}
			return s.saveEntryLocked(ctx, entry)
		}
	}

	// Cooldown check (bypassed on manual force sync).
	if !force && entry.Config.CooldownMinutes > 0 && entry.State.LastAdjustedAt != nil {
		cooldown := time.Duration(entry.Config.CooldownMinutes) * time.Minute
		if now.Sub(*entry.State.LastAdjustedAt) < cooldown {
			entry.State.PendingTargetRate = targetRate
			if vipFloorChanged && vipFloor > oldVIPFloor {
				// Protective VIP floor tightens immediately even during group cooldown to prevent loss.
				entry.State.VIPFloorRate = vipFloor
			}
			return s.saveEntryLocked(ctx, entry)
		}
	}

	// Consecutive confirmation cycles check (bypassed on manual force sync).
	if !force && entry.Config.ConfirmCycles > 1 {
		sameDirection := entry.State.PendingConfirmCount > 0 &&
			((entry.State.PendingTargetRate > oldGroupRate && targetRate > oldGroupRate) ||
				(entry.State.PendingTargetRate < oldGroupRate && targetRate < oldGroupRate))
		if sameDirection {
			entry.State.PendingConfirmCount++
		} else {
			entry.State.PendingConfirmCount = 1
		}
		entry.State.PendingTargetRate = targetRate
		if entry.State.PendingConfirmCount < entry.Config.ConfirmCycles {
			if vipFloorChanged && vipFloor > oldVIPFloor {
				entry.State.VIPFloorRate = vipFloor
			}
			return s.saveEntryLocked(ctx, entry)
		}
	}

	// The computed dynamic rate is persisted only inside this setting's entry
	// state; groups.rate_multiplier is left untouched so it stays the admin's
	// manual (user-facing) rate, while billing reads the dynamic value from here.

	reason := fmt.Sprintf("upstream_%s=%.4f -> rate %.4f -> %.4f (vip_floor %.4f)",
		entry.Config.UpstreamAggregation, refRate, oldGroupRate, targetRate, vipFloor)
	entry.State.CurrentRate = targetRate
	entry.State.VIPFloorRate = vipFloor
	entry.State.PendingTargetRate = 0
	entry.State.PendingConfirmCount = 0
	entry.State.LastAdjustedAt = &now
	entry.State.LastAdjustmentReason = reason
	entry.State.RecentEvents = append([]GroupDynamicRateEvent{{
		Timestamp:       now,
		OldRate:         oldGroupRate,
		NewRate:         targetRate,
		OldVIPFloor:     oldVIPFloor,
		NewVIPFloor:     vipFloor,
		UpstreamRefRate: refRate,
		AccountCount:    activeCount,
		Trigger:         trigger,
		Reason:          reason,
	}}, entry.State.RecentEvents...)
	if len(entry.State.RecentEvents) > groupDynamicRateMaxRecentEvents {
		entry.State.RecentEvents = entry.State.RecentEvents[:groupDynamicRateMaxRecentEvents]
	}

	slog.Info("group_dynamic_rate_applied",
		"group_id", groupID,
		"group_name", group.Name,
		"trigger", trigger,
		"old_rate", oldGroupRate,
		"new_rate", targetRate,
		"vip_floor_rate", vipFloor,
		"upstream_ref_rate", refRate,
		"active_accounts", activeCount,
	)
	return s.saveEntryLocked(ctx, entry)
}

func (s *GroupDynamicRateService) inspectGroupUpstreamRates(
	ctx context.Context,
	groupID int64,
	aggregation string,
	now time.Time,
) (float64, int, []GroupDynamicRateAccountSample, error) {
	if s.accountRepo == nil {
		return 0, 0, nil, nil
	}
	accounts, err := s.accountRepo.ListByGroup(ctx, groupID)
	if err != nil {
		return 0, 0, nil, err
	}
	samples := make([]GroupDynamicRateAccountSample, 0, len(accounts))
	schedulableRates := make([]float64, 0, len(accounts))
	activeRates := make([]float64, 0, len(accounts))

	for i := range accounts {
		acc := &accounts[i]
		effRate := EffectiveAccountBillingRateMultiplier(acc, now)
		snap := decodeUpstreamBillingProbeSnapshot(acc.Extra)
		sample := GroupDynamicRateAccountSample{
			AccountID:             acc.ID,
			AccountName:           acc.Name,
			AccountType:           acc.Type,
			Status:                acc.Status,
			Schedulable:           acc.Schedulable,
			EffectiveRate:         effRate,
			ProbeEnabled:          upstreamBillingProbeEnabled(acc),
			RateSyncEnabled:       upstreamBillingRateSyncEnabled(acc),
			TokenInflationAnomaly: GetAccountTokenInflationAnomaly(acc.ID),
		}
		if snap != nil {
			sample.ProbeStatus = snap.Status
			if snap.Data != nil {
				if src, _ := snap.Data["probe_source"].(string); src != "" {
					sample.ProbeSource = src
				} else if obj, _ := snap.Data["object"].(string); obj == "sub2api.key_billing" {
					sample.ProbeSource = UpstreamBillingProbeSourceSub2API
				}
				if awaiting, ok := snap.Data["newapi_awaiting_traffic"].(bool); ok && awaiting {
					// Skip only untouched default placeholders (nil or un-synced default 1.0 from the create form);
					// if the admin entered an explicit initial rate (e.g. 0.052 or 0.08), honor it immediately
					// until the first $0.05 traffic window completes and auto-syncs the measured rate.
					isDefaultPlaceholder := acc.RateMultiplier == nil ||
						(snap.SyncedRateMultiplier == nil && equalBillingMultiplier(*acc.RateMultiplier, 1.0))
					if isDefaultPlaceholder {
						sample.AwaitingCalibration = true
					}
				}
				if bal, ok := resolveAccountExtraNumber(snap.Data, "upstream_balance_usd"); ok {
					b := roundFloat4(bal)
					sample.UpstreamBalanceUSD = &b
				}
			}
		}
		samples = append(samples, sample)

		if !acc.IsActive() || sample.AwaitingCalibration || effRate <= 0 || math.IsNaN(effRate) || math.IsInf(effRate, 0) {
			continue
		}
		activeRates = append(activeRates, effRate)
		if acc.Schedulable {
			schedulableRates = append(schedulableRates, effRate)
		}
	}

	selected := schedulableRates
	if len(selected) == 0 {
		selected = activeRates
	}
	if len(selected) == 0 {
		return 0, 0, samples, nil
	}
	if aggregation == GroupDynamicRateAggAvg {
		sum := 0.0
		for _, r := range selected {
			sum += r
		}
		return roundFloat4(sum / float64(len(selected))), len(selected), samples, nil
	}
	maxVal := selected[0]
	for _, r := range selected[1:] {
		if r > maxVal {
			maxVal = r
		}
	}
	return roundFloat4(maxVal), len(selected), samples, nil
}

// ensureGroupAccountsProbeEnabled automatically turns on upstream billing probing
// and automatic rate sync for active custom-relay API-key accounts in the group
// so admins never need to manually toggle per-account switches.
// Returns account IDs whose probe snapshot is missing/unsupported/failed so callers
// can immediately bootstrap them instead of waiting for backoff windows.
func (s *GroupDynamicRateService) ensureGroupAccountsProbeEnabled(ctx context.Context, groupID int64) []int64 {
	if s == nil || s.accountRepo == nil {
		return nil
	}
	accounts, err := s.accountRepo.ListByGroup(ctx, groupID)
	if err != nil {
		return nil
	}
	var needsBootstrap []int64
	for i := range accounts {
		acc := &accounts[i]
		if !acc.IsActive() || !isUpstreamBillingProbeAccount(acc) {
			continue
		}
		baseURL := acc.GetCredential("base_url")
		if acc.RoutesProtocolByInbound() && acc.IsAdaptiveAPIProtocol() {
			baseURL = acc.GetCNProtocolBaseURL(APIProtocolChatCompletions)
		}
		if upstreamBillingProbeTargetIsOfficialAPI(baseURL) {
			continue
		}
		if !upstreamBillingProbeEnabled(acc) || !upstreamBillingRateSyncEnabled(acc) {
			if err := s.accountRepo.UpdateExtra(ctx, acc.ID, map[string]any{
				UpstreamBillingProbeEnabledExtraKey:    true,
				UpstreamBillingRateSyncEnabledExtraKey: true,
			}); err != nil {
				slog.Warn("group_dynamic_rate_auto_enable_probe_failed", "group_id", groupID, "account_id", acc.ID, "error", err)
				continue
			}
		}
		snap := decodeUpstreamBillingProbeSnapshot(acc.Extra)
		if snap == nil || snap.Status != UpstreamBillingProbeStatusOK {
			needsBootstrap = append(needsBootstrap, acc.ID)
		}
	}
	return needsBootstrap
}

func (s *GroupDynamicRateService) ensureLoaded(ctx context.Context) error {
	s.mu.RLock()
	loaded := s.loaded
	s.mu.RUnlock()
	if loaded {
		return nil
	}
	s.evalMu.Lock()
	defer s.evalMu.Unlock()
	s.mu.RLock()
	loaded = s.loaded
	s.mu.RUnlock()
	if loaded {
		return nil
	}
	return s.reloadFromStore(ctx)
}

// refreshFromStoreIfStale keeps billing rates aligned across service instances.
// Each process owns an in-memory copy of the shared setting, so peer updates
// must be picked up more often than the scheduled evaluation cycle. The low
// refresh frequency avoids a store read on every usage request.
func (s *GroupDynamicRateService) refreshFromStoreIfStale() {
	if s == nil || s.settingRepo == nil {
		return
	}
	s.mu.RLock()
	stale := !s.loaded || time.Since(s.lastStoreRefreshAt) >= groupDynamicRateStoreRefreshInterval
	s.mu.RUnlock()
	if !stale || !s.evalMu.TryLock() {
		return
	}
	defer s.evalMu.Unlock()

	s.mu.RLock()
	stale = !s.loaded || time.Since(s.lastStoreRefreshAt) >= groupDynamicRateStoreRefreshInterval
	s.mu.RUnlock()
	if !stale {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.reloadFromStore(ctx); err != nil {
		// Avoid turning a temporary store error into a query on every request.
		s.mu.Lock()
		s.lastStoreRefreshAt = time.Now()
		s.mu.Unlock()
		logger.LegacyPrintf("service.group_dynamic_rate", "store_refresh_failed: err=%v", err)
	}
}

func (s *GroupDynamicRateService) reloadFromStore(ctx context.Context) error {
	if s == nil || s.settingRepo == nil {
		s.mu.Lock()
		s.loaded = true
		s.lastStoreRefreshAt = time.Now()
		s.mu.Unlock()
		return nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyGroupDynamicRateConfigs)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			s.mu.Lock()
			s.entries = make(map[int64]*GroupDynamicRateEntry)
			s.loaded = true
			s.lastStoreRefreshAt = time.Now()
			s.mu.Unlock()
			return nil
		}
		return err
	}
	parsed := make(map[int64]*GroupDynamicRateEntry)
	if strings.TrimSpace(raw) != "" {
		rawMap := make(map[string]*GroupDynamicRateEntry)
		if err := json.Unmarshal([]byte(raw), &rawMap); err != nil {
			return fmt.Errorf("parse group dynamic rate configs: %w", err)
		}
		for k, v := range rawMap {
			if v == nil {
				continue
			}
			id, convErr := strconv.ParseInt(strings.TrimSpace(k), 10, 64)
			if convErr != nil || id <= 0 {
				if v.GroupID > 0 {
					id = v.GroupID
				} else {
					continue
				}
			}
			v.GroupID = id
			parsed[id] = v
		}
	}
	s.mu.Lock()
	s.entries = parsed
	s.loaded = true
	s.lastStoreRefreshAt = time.Now()
	s.mu.Unlock()
	return nil
}

func (s *GroupDynamicRateService) saveEntryLocked(ctx context.Context, entry *GroupDynamicRateEntry) error {
	s.mu.Lock()
	s.entries[entry.GroupID] = cloneGroupDynamicRateEntry(entry)
	s.loaded = true
	snapshotMap := s.cloneAllLocked()
	s.mu.Unlock()
	return s.persistEntries(ctx, snapshotMap)
}

func (s *GroupDynamicRateService) persistEntries(ctx context.Context, entries map[int64]*GroupDynamicRateEntry) error {
	if s.settingRepo == nil {
		return nil
	}
	rawMap := make(map[string]*GroupDynamicRateEntry, len(entries))
	for id, entry := range entries {
		if entry == nil {
			continue
		}
		rawMap[strconv.FormatInt(id, 10)] = entry
	}
	payload, err := json.Marshal(rawMap)
	if err != nil {
		return fmt.Errorf("marshal group dynamic rate configs: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyGroupDynamicRateConfigs, string(payload)); err != nil {
		return err
	}
	s.mu.Lock()
	s.lastStoreRefreshAt = time.Now()
	s.mu.Unlock()
	return nil
}

func (s *GroupDynamicRateService) cloneAllLocked() map[int64]*GroupDynamicRateEntry {
	out := make(map[int64]*GroupDynamicRateEntry, len(s.entries))
	for id, entry := range s.entries {
		out[id] = cloneGroupDynamicRateEntry(entry)
	}
	return out
}

func cloneGroupDynamicRateEntry(in *GroupDynamicRateEntry) *GroupDynamicRateEntry {
	if in == nil {
		return nil
	}
	cp := *in
	cp.State.LastEvaluatedAt = cloneTimePtr(in.State.LastEvaluatedAt)
	cp.State.LastAdjustedAt = cloneTimePtr(in.State.LastAdjustedAt)
	if len(in.State.RecentEvents) > 0 {
		cp.State.RecentEvents = append([]GroupDynamicRateEvent(nil), in.State.RecentEvents...)
	}
	return &cp
}

func (s *GroupDynamicRateService) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}
