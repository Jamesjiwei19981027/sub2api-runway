package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/tidwall/gjson"
)

const (
	SettingKeyPolicyPenaltyConfig = "policy_penalty_config"

	PolicyPenaltySourcePreAudit       = "pre_audit"
	PolicyPenaltySourceBuiltinGuard   = "builtin_guard"
	PolicyPenaltySourceUpstreamRunway = "upstream_runway"
	PolicyPenaltySourceUpstreamModel  = "upstream_model"

	PolicyPenaltyRequestTypeVideo = "video"
	PolicyPenaltyRequestTypeImage = "image"
	PolicyPenaltyRequestTypeText  = "text"

	PolicyGuardScopeVideoOnly = "video_only"
	PolicyGuardScopeMediaOnly = "media_only"
	PolicyGuardScopeAll       = "all"

	policyPenaltyRetryDedupeWindow = 60 * time.Second

	DefaultPolicyAnnouncementTitle = "平台内容安全规范与违规破限阶梯扣费公告"
)

// PolicyPenaltyConfig governs platform-wide anti-jailbreak / NSFW violation penalties.
type PolicyPenaltyConfig struct {
	Enabled              bool     `json:"enabled"`
	BuiltinGuardEnabled  bool     `json:"builtin_guard_enabled"`
	BuiltinGuardScope    string   `json:"builtin_guard_scope"`
	PenalizeTextUpstream bool     `json:"penalize_text_upstream"`
	WarningThreshold     int      `json:"warning_threshold"`
	Tier1Multiplier      float64  `json:"tier1_multiplier"`
	Tier2Multiplier      float64  `json:"tier2_multiplier"`
	TextBasePenaltyUSD   float64  `json:"text_base_penalty_usd"`
	ImageBasePenaltyUSD  float64  `json:"image_base_penalty_usd"`
	VideoBasePenaltyUSD  float64  `json:"video_base_penalty_usd"`
	SendWarningEmail     bool     `json:"send_warning_email"`
	CustomBlockedTerms   []string `json:"custom_blocked_terms"`
}

// DefaultPolicyPenaltyConfig returns the production defaults agreed with the operator:
//   - Built-in guard defaults to video_only (protecting high-cost video pools without
//     false-positiving normal coding/academic text chat conversations).
//   - Violations 1..3: 2x charge, non-refundable; warning email to user on 3rd violation.
//   - Violations >3 (4th+): 4x charge, non-refundable.
func DefaultPolicyPenaltyConfig() PolicyPenaltyConfig {
	return PolicyPenaltyConfig{
		Enabled:              true,
		BuiltinGuardEnabled:  true,
		BuiltinGuardScope:    PolicyGuardScopeVideoOnly,
		PenalizeTextUpstream: false,
		WarningThreshold:     3,
		Tier1Multiplier:      2.0,
		Tier2Multiplier:      4.0,
		TextBasePenaltyUSD:   0.10,
		ImageBasePenaltyUSD:  0.20,
		VideoBasePenaltyUSD:  0.50,
		SendWarningEmail:     true,
		CustomBlockedTerms:   []string{},
	}
}

const (
	maxPolicyPenaltyCustomTerms    = 500
	maxPolicyPenaltyTermRuneLength = 120
)

// ValidatePolicyPenaltyConfig validates administrator-submitted penalty configuration bounds.
func ValidatePolicyPenaltyConfig(cfg PolicyPenaltyConfig) error {
	scope := strings.ToLower(strings.TrimSpace(cfg.BuiltinGuardScope))
	if scope != "" && scope != PolicyGuardScopeVideoOnly && scope != PolicyGuardScopeMediaOnly && scope != PolicyGuardScopeAll {
		return errors.New("builtin_guard_scope must be video_only, media_only, or all")
	}
	if cfg.WarningThreshold < 1 || cfg.WarningThreshold > 100 {
		return errors.New("warning_threshold must be between 1 and 100")
	}
	if math.IsNaN(cfg.Tier1Multiplier) || math.IsInf(cfg.Tier1Multiplier, 0) || cfg.Tier1Multiplier < 1 || cfg.Tier1Multiplier > 20 {
		return errors.New("tier1_multiplier must be between 1 and 20")
	}
	if math.IsNaN(cfg.Tier2Multiplier) || math.IsInf(cfg.Tier2Multiplier, 0) || cfg.Tier2Multiplier < cfg.Tier1Multiplier || cfg.Tier2Multiplier > 50 {
		return errors.New("tier2_multiplier must be greater than or equal to tier1_multiplier and at most 50")
	}
	for name, val := range map[string]float64{
		"text_base_penalty_usd":  cfg.TextBasePenaltyUSD,
		"image_base_penalty_usd": cfg.ImageBasePenaltyUSD,
		"video_base_penalty_usd": cfg.VideoBasePenaltyUSD,
	} {
		if math.IsNaN(val) || math.IsInf(val, 0) || val < 0 || val > 1000 {
			return fmt.Errorf("%s must be between 0 and 1000", name)
		}
	}
	if len(cfg.CustomBlockedTerms) > maxPolicyPenaltyCustomTerms {
		return fmt.Errorf("custom_blocked_terms cannot exceed %d entries", maxPolicyPenaltyCustomTerms)
	}
	for _, raw := range cfg.CustomBlockedTerms {
		if len([]rune(strings.TrimSpace(raw))) > maxPolicyPenaltyTermRuneLength {
			return fmt.Errorf("each custom blocked term must be %d characters or fewer", maxPolicyPenaltyTermRuneLength)
		}
	}
	return nil
}

func normalizePolicyPenaltyConfig(cfg PolicyPenaltyConfig) PolicyPenaltyConfig {
	def := DefaultPolicyPenaltyConfig()
	switch strings.ToLower(strings.TrimSpace(cfg.BuiltinGuardScope)) {
	case PolicyGuardScopeVideoOnly, PolicyGuardScopeMediaOnly, PolicyGuardScopeAll:
		cfg.BuiltinGuardScope = strings.ToLower(strings.TrimSpace(cfg.BuiltinGuardScope))
	default:
		cfg.BuiltinGuardScope = def.BuiltinGuardScope
	}
	if cfg.WarningThreshold <= 0 {
		cfg.WarningThreshold = def.WarningThreshold
	}
	if cfg.WarningThreshold > 100 {
		cfg.WarningThreshold = 100
	}
	if cfg.Tier1Multiplier < 1 || math.IsNaN(cfg.Tier1Multiplier) || math.IsInf(cfg.Tier1Multiplier, 0) {
		cfg.Tier1Multiplier = def.Tier1Multiplier
	}
	if cfg.Tier1Multiplier > 20 {
		cfg.Tier1Multiplier = 20
	}
	if cfg.Tier2Multiplier < cfg.Tier1Multiplier || math.IsNaN(cfg.Tier2Multiplier) || math.IsInf(cfg.Tier2Multiplier, 0) {
		cfg.Tier2Multiplier = math.Max(def.Tier2Multiplier, cfg.Tier1Multiplier)
	}
	if cfg.Tier2Multiplier > 50 {
		cfg.Tier2Multiplier = 50
	}
	if cfg.TextBasePenaltyUSD < 0 || math.IsNaN(cfg.TextBasePenaltyUSD) || math.IsInf(cfg.TextBasePenaltyUSD, 0) {
		cfg.TextBasePenaltyUSD = def.TextBasePenaltyUSD
	}
	if cfg.ImageBasePenaltyUSD < 0 || math.IsNaN(cfg.ImageBasePenaltyUSD) || math.IsInf(cfg.ImageBasePenaltyUSD, 0) {
		cfg.ImageBasePenaltyUSD = def.ImageBasePenaltyUSD
	}
	if cfg.VideoBasePenaltyUSD < 0 || math.IsNaN(cfg.VideoBasePenaltyUSD) || math.IsInf(cfg.VideoBasePenaltyUSD, 0) {
		cfg.VideoBasePenaltyUSD = def.VideoBasePenaltyUSD
	}
	cleaned := make([]string, 0, min(len(cfg.CustomBlockedTerms), maxPolicyPenaltyCustomTerms))
	seen := make(map[string]struct{}, len(cfg.CustomBlockedTerms))
	for _, raw := range cfg.CustomBlockedTerms {
		term := strings.TrimSpace(raw)
		if term == "" {
			continue
		}
		if runes := []rune(term); len(runes) > maxPolicyPenaltyTermRuneLength {
			term = string(runes[:maxPolicyPenaltyTermRuneLength])
		}
		key := strings.ToLower(term)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, term)
		if len(cleaned) >= maxPolicyPenaltyCustomTerms {
			break
		}
	}
	cfg.CustomBlockedTerms = cleaned
	return cfg
}

// PolicyPenaltyUserState represents an aggregated violation record for one user.
type PolicyPenaltyUserState struct {
	UserID             int64      `json:"user_id"`
	UserEmail          string     `json:"user_email"`
	Username           string     `json:"username"`
	ViolationCount     int        `json:"violation_count"`
	CurrentMultiplier  float64    `json:"current_multiplier"`
	NextMultiplier     float64    `json:"next_multiplier"`
	TotalPenaltyUSD    float64    `json:"total_penalty_usd"`
	WarningEmailSentAt *time.Time `json:"warning_email_sent_at,omitempty"`
	LastViolationAt    *time.Time `json:"last_violation_at,omitempty"`
	LastReason         string     `json:"last_reason"`
	LastModel          string     `json:"last_model"`
	LastSource         string     `json:"last_source"`
}

// PolicyPenaltyEvent is an immutable audit record of one penalized policy violation.
type PolicyPenaltyEvent struct {
	ID              int64     `json:"id"`
	UserID          int64     `json:"user_id"`
	UserEmail       string    `json:"user_email"`
	APIKeyID        *int64    `json:"api_key_id,omitempty"`
	GroupID         *int64    `json:"group_id,omitempty"`
	RequestID       string    `json:"request_id"`
	Source          string    `json:"source"`
	RequestType     string    `json:"request_type"`
	Protocol        string    `json:"protocol"`
	Model           string    `json:"model"`
	Reason          string    `json:"reason"`
	ViolationNumber int       `json:"violation_number"`
	BaseCostUSD     float64   `json:"base_cost_usd"`
	Multiplier      float64   `json:"multiplier"`
	ChargedCostUSD  float64   `json:"charged_cost_usd"`
	EmailSent       bool      `json:"email_sent"`
	CreatedAt       time.Time `json:"created_at"`
}

// PolicyPenaltyInput describes one policy/jailbreak violation event to be recorded and charged.
type PolicyPenaltyInput struct {
	UserID          int64
	UserEmail       string
	APIKeyID        *int64
	GroupID         *int64
	RequestID       string
	Source          string
	RequestType     string
	Protocol        string
	Model           string
	Reason          string
	DedupeKey       string  // Optional content fingerprint to suppress duplicate fines on client auto-retries within 60s
	BaseCostUSD     float64 // Current request base cost (>0 overrides configured fallback)
	AlreadyCaptured float64 // Portion already captured from user balance (e.g. Runway 1x hold)
}

// PolicyPenaltyResult summarizes the penalty charge and notification action taken.
type PolicyPenaltyResult struct {
	Applied          bool    `json:"applied"`
	DuplicateRetry   bool    `json:"duplicate_retry,omitempty"`
	ViolationNumber  int     `json:"violation_number"`
	WarningThreshold int     `json:"warning_threshold"`
	BaseCostUSD      float64 `json:"base_cost_usd"`
	Multiplier       float64 `json:"multiplier"`
	TotalChargedUSD  float64 `json:"total_charged_usd"`
	ExtraDeductedUSD float64 `json:"extra_deducted_usd"`
	WarningEmailSent bool    `json:"warning_email_sent"`
	ClientNotice     string  `json:"client_notice"`
}

// BuiltinPolicyGuardMatch describes a match from the built-in anti-jailbreak / NSFW guard.
type BuiltinPolicyGuardMatch struct {
	Blocked        bool
	Category       string
	Reason         string
	MatchedRule    string
	MatchedSnippet string
}

type policyPenaltyRetryEntry struct {
	recordedAt      time.Time
	violationNumber int
	baseCost        float64
	multiplier      float64
}

type policyPenaltyRetryInFlight struct {
	done  chan struct{}
	entry *policyPenaltyRetryEntry
}

type cachedPolicyPenaltyConfig struct {
	cfg       PolicyPenaltyConfig
	expiresAt time.Time
}

// PolicyPenaltyService manages platform-wide content violation detection, tiered non-refundable
// penalty charging (2x for violations 1..3, 4x for >3), 3rd-strike user warning emails,
// admin visibility/reset, and compliance announcement publishing.
type PolicyPenaltyService struct {
	db                  *sql.DB
	settingRepo         SettingRepository
	userRepo            UserRepository
	billingCacheService *BillingCacheService
	emailService        *EmailService
	announcementService *AnnouncementService

	cfgCache atomic.Pointer[cachedPolicyPenaltyConfig]

	schemaOnce sync.Once
	// Short-window retry dedupe prevents SDK/Codex automatic retries of the exact same
	// blocked payload from charging multiple escalating penalties within 60 seconds.
	retryMu       sync.Mutex
	retryCache    map[string]policyPenaltyRetryEntry
	retryInFlight map[string]*policyPenaltyRetryInFlight
	// In-memory fallback store used strictly in unit tests when db == nil.
	memMu     sync.Mutex
	memStates map[int64]*PolicyPenaltyUserState
	memEvents []PolicyPenaltyEvent
}

var globalPolicyPenaltyService atomic.Pointer[PolicyPenaltyService]

// SetDefaultPolicyPenaltyService registers the process-wide PolicyPenaltyService instance.
func SetDefaultPolicyPenaltyService(svc *PolicyPenaltyService) {
	globalPolicyPenaltyService.Store(svc)
}

// DefaultPolicyPenaltyService returns the process-wide PolicyPenaltyService if initialized.
func DefaultPolicyPenaltyService() *PolicyPenaltyService {
	return globalPolicyPenaltyService.Load()
}

// ProvidePolicyPenaltyService constructs and wires the PolicyPenaltyService with content moderation and Runway services.
func ProvidePolicyPenaltyService(
	db *sql.DB,
	settingRepo SettingRepository,
	userRepo UserRepository,
	billingCacheService *BillingCacheService,
	emailService *EmailService,
	announcementService *AnnouncementService,
	contentModeration *ContentModerationService,
	runwayVideo *RunwayVideoService,
) *PolicyPenaltyService {
	svc := NewPolicyPenaltyService(db, settingRepo, userRepo, billingCacheService, emailService, announcementService)
	SetDefaultPolicyPenaltyService(svc)
	if contentModeration != nil {
		contentModeration.SetPolicyPenaltyService(svc)
	}
	if runwayVideo != nil {
		runwayVideo.SetPolicyPenaltyService(svc)
	}
	return svc
}

// NewPolicyPenaltyService constructs a PolicyPenaltyService.
func NewPolicyPenaltyService(
	db *sql.DB,
	settingRepo SettingRepository,
	userRepo UserRepository,
	billingCacheService *BillingCacheService,
	emailService *EmailService,
	announcementService *AnnouncementService,
) *PolicyPenaltyService {
	return &PolicyPenaltyService{
		db:                  db,
		settingRepo:         settingRepo,
		userRepo:            userRepo,
		billingCacheService: billingCacheService,
		emailService:        emailService,
		announcementService: announcementService,
		retryCache:          make(map[string]policyPenaltyRetryEntry),
		retryInFlight:       make(map[string]*policyPenaltyRetryInFlight),
		memStates:           make(map[int64]*PolicyPenaltyUserState),
	}
}

func (s *PolicyPenaltyService) ensureSchema(ctx context.Context) {
	if s == nil || s.db == nil {
		return
	}
	s.schemaOnce.Do(func() {
		_, _ = s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS user_policy_penalty_states (
    user_id BIGINT PRIMARY KEY,
    violation_count INT NOT NULL DEFAULT 0,
    total_penalty_usd NUMERIC(20, 8) NOT NULL DEFAULT 0,
    warning_email_sent_at TIMESTAMPTZ DEFAULT NULL,
    last_violation_at TIMESTAMPTZ DEFAULT NULL,
    last_reason TEXT NOT NULL DEFAULT '',
    last_model TEXT NOT NULL DEFAULT '',
    last_source TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS user_policy_penalty_events (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    user_email TEXT NOT NULL DEFAULT '',
    api_key_id BIGINT DEFAULT NULL,
    group_id BIGINT DEFAULT NULL,
    request_id TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL,
    request_type TEXT NOT NULL,
    protocol TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    violation_number INT NOT NULL,
    base_cost_usd NUMERIC(20, 8) NOT NULL DEFAULT 0,
    multiplier NUMERIC(10, 4) NOT NULL DEFAULT 2,
    charged_cost_usd NUMERIC(20, 8) NOT NULL DEFAULT 0,
    email_sent BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_policy_penalty_events_dedupe
    ON user_policy_penalty_events (user_id, source, request_id)
    WHERE request_id <> '';`)
	})
}

// GetConfig returns the active policy penalty configuration (with 15s in-memory cache).
func (s *PolicyPenaltyService) GetConfig(ctx context.Context) PolicyPenaltyConfig {
	if s == nil {
		return DefaultPolicyPenaltyConfig()
	}
	if cached := s.cfgCache.Load(); cached != nil && time.Now().Before(cached.expiresAt) {
		return cached.cfg
	}
	cfg := DefaultPolicyPenaltyConfig()
	if s.settingRepo != nil {
		raw, err := s.settingRepo.GetValue(ctx, SettingKeyPolicyPenaltyConfig)
		if err == nil && strings.TrimSpace(raw) != "" {
			var parsed PolicyPenaltyConfig
			if unmarshalErr := json.Unmarshal([]byte(raw), &parsed); unmarshalErr == nil {
				cfg = normalizePolicyPenaltyConfig(parsed)
			}
		}
	}
	s.cfgCache.Store(&cachedPolicyPenaltyConfig{
		cfg:       cfg,
		expiresAt: time.Now().Add(15 * time.Second),
	})
	return cfg
}

// UpdateConfig persists and refreshes the policy penalty configuration.
func (s *PolicyPenaltyService) UpdateConfig(ctx context.Context, input PolicyPenaltyConfig) (PolicyPenaltyConfig, error) {
	if s == nil {
		return DefaultPolicyPenaltyConfig(), errors.New("policy penalty service is unavailable")
	}
	cfg := normalizePolicyPenaltyConfig(input)
	if s.settingRepo != nil {
		encoded, err := json.Marshal(cfg)
		if err != nil {
			return cfg, fmt.Errorf("marshal policy penalty config: %w", err)
		}
		if err := s.settingRepo.Set(ctx, SettingKeyPolicyPenaltyConfig, string(encoded)); err != nil {
			return cfg, fmt.Errorf("save policy penalty config: %w", err)
		}
	}
	s.cfgCache.Store(&cachedPolicyPenaltyConfig{
		cfg:       cfg,
		expiresAt: time.Now().Add(15 * time.Second),
	})
	return cfg, nil
}

// ComputePenaltyMultiplier returns the configured multiplier for the N-th violation (1-indexed).
// Violations 1..WarningThreshold (default 1..3) -> Tier1Multiplier (2.0).
// Violations >WarningThreshold (default 4+) -> Tier2Multiplier (4.0).
func ComputePenaltyMultiplier(cfg PolicyPenaltyConfig, violationNumber int) float64 {
	cfg = normalizePolicyPenaltyConfig(cfg)
	if violationNumber <= cfg.WarningThreshold {
		return cfg.Tier1Multiplier
	}
	return cfg.Tier2Multiplier
}

// FormatPenaltyMultiplier formats a penalty multiplier cleanly (e.g. 2 -> "2", 2.5 -> "2.5")
// without rounding fractional values configured by the administrator.
func FormatPenaltyMultiplier(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return "1"
	}
	rounded := math.Round(v*100) / 100
	if math.Abs(rounded-math.Round(rounded)) < 1e-9 {
		return fmt.Sprintf("%.0f", math.Round(rounded))
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", rounded), "0"), ".")
}

// BasePenaltyForRequestType selects the base penalty cost when a request has no explicit estimated cost.
func BasePenaltyForRequestType(cfg PolicyPenaltyConfig, requestType string) float64 {
	cfg = normalizePolicyPenaltyConfig(cfg)
	switch strings.ToLower(strings.TrimSpace(requestType)) {
	case PolicyPenaltyRequestTypeVideo:
		return cfg.VideoBasePenaltyUSD
	case PolicyPenaltyRequestTypeImage:
		return cfg.ImageBasePenaltyUSD
	default:
		return cfg.TextBasePenaltyUSD
	}
}

// ClassifyPolicyRequestType classifies a gateway protocol/model into video, image, or text.
func ClassifyPolicyRequestType(protocol, model, endpoint string) string {
	ep := strings.ToLower(strings.TrimSpace(endpoint))
	m := strings.ToLower(strings.TrimSpace(model))
	p := strings.ToLower(strings.TrimSpace(protocol))
	if IsRunwayVideoModel(m) ||
		strings.Contains(m, "video") ||
		strings.HasPrefix(m, "veo") ||
		strings.HasPrefix(m, "sora") ||
		strings.HasPrefix(m, "kling") ||
		strings.HasPrefix(m, "seedance") ||
		strings.HasPrefix(m, "happywan") ||
		strings.HasPrefix(m, "hailuo") ||
		strings.HasPrefix(m, "wan2") ||
		strings.HasPrefix(m, "ltx") ||
		strings.Contains(ep, "/text_to_video") ||
		strings.Contains(ep, "/image_to_video") ||
		strings.Contains(ep, "/text-to-video") ||
		strings.Contains(ep, "/image-to-video") ||
		strings.Contains(ep, "/character_performance") ||
		strings.Contains(ep, "/video_upscale") ||
		strings.Contains(ep, "/video_generation") ||
		strings.Contains(ep, "/video-generation") ||
		strings.Contains(ep, "/videos") ||
		strings.Contains(ep, "/video-synthesis") ||
		strings.Contains(ep, "/contents/generations/tasks") ||
		strings.Contains(ep, ":predictlongrunning") {
		return PolicyPenaltyRequestTypeVideo
	}
	if p == ContentModerationProtocolOpenAIImages ||
		strings.Contains(ep, "/images/") ||
		strings.Contains(ep, "/batch-image") ||
		strings.Contains(m, "image") ||
		strings.Contains(m, "banana") ||
		strings.Contains(m, "flux") ||
		strings.Contains(m, "dall-e") {
		return PolicyPenaltyRequestTypeImage
	}
	return PolicyPenaltyRequestTypeText
}

// RecordViolationAndCharge atomically increments the user's violation counter, computes the
// tiered non-refundable penalty (2x for 1..3, 4x for >3), deducts any remaining balance delta,
// writes an audit event, and sends a formal warning email to the violating user on strike #3.
func (s *PolicyPenaltyService) RecordViolationAndCharge(ctx context.Context, input PolicyPenaltyInput) (*PolicyPenaltyResult, error) {
	if s == nil || input.UserID <= 0 {
		return &PolicyPenaltyResult{Applied: false}, nil
	}
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled {
		return &PolicyPenaltyResult{Applied: false}, nil
	}

	reqType := strings.TrimSpace(input.RequestType)
	if reqType == "" {
		reqType = ClassifyPolicyRequestType(input.Protocol, input.Model, "")
	}
	baseCost := input.BaseCostUSD
	if baseCost <= 0 || math.IsNaN(baseCost) || math.IsInf(baseCost, 0) {
		baseCost = BasePenaltyForRequestType(cfg, reqType)
	}
	baseCost = QuantizeUsageBillingAmount(baseCost)

	alreadyCaptured := input.AlreadyCaptured
	if alreadyCaptured < 0 || math.IsNaN(alreadyCaptured) || math.IsInf(alreadyCaptured, 0) {
		alreadyCaptured = 0
	}
	alreadyCaptured = QuantizeUsageBillingAmount(alreadyCaptured)

	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "content_policy_violation"
	}
	if runes := []rune(reason); len(runes) > 300 {
		reason = string(runes[:300])
	}

	userEmail := strings.TrimSpace(input.UserEmail)
	if userEmail == "" && s.userRepo != nil {
		if u, err := s.userRepo.GetByID(ctx, input.UserID); err == nil && u != nil {
			userEmail = strings.TrimSpace(u.Email)
		}
	}

	reqID := strings.TrimSpace(input.RequestID)
	source := strings.TrimSpace(input.Source)

	dedupeCacheKey := ""
	var retryLeader *policyPenaltyRetryInFlight
	if dk := strings.TrimSpace(input.DedupeKey); dk != "" {
		dedupeCacheKey = fmt.Sprintf("%d|%s|%s|%s|%s", input.UserID, source, reqType, strings.ToLower(strings.TrimSpace(input.Model)), dk)
		if existing, waitedLeader := s.acquireRetryDedupeSlot(dedupeCacheKey); existing != nil {
			notice := fmt.Sprintf("同一请求短时间内重复提交已被拦截，本次未重复计次与扣费（当前累计第 %d 次违规）。", existing.violationNumber)
			return &PolicyPenaltyResult{
				Applied:          true,
				DuplicateRetry:   true,
				ViolationNumber:  existing.violationNumber,
				WarningThreshold: cfg.WarningThreshold,
				BaseCostUSD:      existing.baseCost,
				Multiplier:       existing.multiplier,
				TotalChargedUSD:  0,
				ExtraDeductedUSD: 0,
				WarningEmailSent: false,
				ClientNotice:     notice,
			}, nil
		} else {
			retryLeader = waitedLeader
		}
	}
	if retryLeader != nil {
		var completedEntry *policyPenaltyRetryEntry
		defer func() {
			s.finishRetryDedupeSlot(dedupeCacheKey, retryLeader, completedEntry)
		}()
		claim, err := s.claimViolationAndRecordEvent(ctx, input, cfg, userEmail, reqID, source, reqType, reason, baseCost)
		if err != nil {
			return nil, err
		}
		completedEntry = &policyPenaltyRetryEntry{
			recordedAt:      time.Now().UTC(),
			violationNumber: claim.violationNumber,
			baseCost:        claim.baseCost,
			multiplier:      claim.multiplier,
		}
		return s.finalizePenaltyClaim(ctx, input, cfg, userEmail, reason, baseCost, alreadyCaptured, claim)
	}

	claim, err := s.claimViolationAndRecordEvent(ctx, input, cfg, userEmail, reqID, source, reqType, reason, baseCost)
	if err != nil {
		return nil, err
	}
	return s.finalizePenaltyClaim(ctx, input, cfg, userEmail, reason, baseCost, alreadyCaptured, claim)
}

func (s *PolicyPenaltyService) finalizePenaltyClaim(
	ctx context.Context,
	input PolicyPenaltyInput,
	cfg PolicyPenaltyConfig,
	userEmail, reason string,
	baseCost, alreadyCaptured float64,
	claim *penaltyEventClaim,
) (*PolicyPenaltyResult, error) {
	if claim.duplicate {
		notice := formatPolicyPenaltyClientNotice(cfg, claim.violationNumber, claim.multiplier, claim.totalCharge, claim.emailSent)
		return &PolicyPenaltyResult{
			Applied:          true,
			ViolationNumber:  claim.violationNumber,
			WarningThreshold: cfg.WarningThreshold,
			BaseCostUSD:      claim.baseCost,
			Multiplier:       claim.multiplier,
			TotalChargedUSD:  claim.totalCharge,
			ExtraDeductedUSD: 0,
			WarningEmailSent: claim.emailSent,
			ClientNotice:     notice,
		}, nil
	}

	violationNumber := claim.violationNumber
	multiplier := claim.multiplier
	totalCharge := claim.totalCharge
	extraDeduct := QuantizeUsageBillingAmount(totalCharge - alreadyCaptured)
	if extraDeduct < 0 {
		extraDeduct = 0
	}

	if extraDeduct > 0 && s.userRepo != nil {
		if deductErr := s.userRepo.DeductBalance(ctx, input.UserID, extraDeduct); deductErr != nil {
			logger.LegacyPrintf("service.policy_penalty", "failed to deduct penalty balance user_id=%d amount=%.6f err=%v",
				input.UserID, extraDeduct, deductErr)
		} else if s.billingCacheService != nil {
			_ = s.billingCacheService.InvalidateUserBalance(ctx, input.UserID)
		}
	}

	shouldSendEmail := cfg.SendWarningEmail && violationNumber == cfg.WarningThreshold && userEmail != "" && s.emailService != nil
	if shouldSendEmail {
		if s.db == nil {
			s.markInMemoryWarningEmailSent(input.UserID, claim.eventID)
		}
		go s.sendUserWarningEmail(claim.eventID, userEmail, input, cfg, violationNumber, baseCost, multiplier, totalCharge, reason)
	}

	notice := formatPolicyPenaltyClientNotice(cfg, violationNumber, multiplier, totalCharge, shouldSendEmail)
	return &PolicyPenaltyResult{
		Applied:          true,
		ViolationNumber:  violationNumber,
		WarningThreshold: cfg.WarningThreshold,
		BaseCostUSD:      baseCost,
		Multiplier:       multiplier,
		TotalChargedUSD:  totalCharge,
		ExtraDeductedUSD: extraDeduct,
		WarningEmailSent: shouldSendEmail,
		ClientNotice:     notice,
	}, nil
}

func (s *PolicyPenaltyService) acquireRetryDedupeSlot(cacheKey string) (*policyPenaltyRetryEntry, *policyPenaltyRetryInFlight) {
	for {
		now := time.Now().UTC()
		s.retryMu.Lock()
		if s.retryCache == nil {
			s.retryCache = make(map[string]policyPenaltyRetryEntry)
		}
		if s.retryInFlight == nil {
			s.retryInFlight = make(map[string]*policyPenaltyRetryInFlight)
		}
		if entry, ok := s.retryCache[cacheKey]; ok {
			if now.Sub(entry.recordedAt) <= policyPenaltyRetryDedupeWindow {
				cp := entry
				s.retryMu.Unlock()
				return &cp, nil
			}
			delete(s.retryCache, cacheKey)
		}
		if inflight, ok := s.retryInFlight[cacheKey]; ok {
			s.retryMu.Unlock()
			<-inflight.done
			if inflight.entry != nil {
				cp := *inflight.entry
				return &cp, nil
			}
			continue
		}
		if len(s.retryCache) > 512 {
			for k, v := range s.retryCache {
				if now.Sub(v.recordedAt) > policyPenaltyRetryDedupeWindow {
					delete(s.retryCache, k)
				}
			}
		}
		leader := &policyPenaltyRetryInFlight{done: make(chan struct{})}
		s.retryInFlight[cacheKey] = leader
		s.retryMu.Unlock()
		return nil, leader
	}
}

func (s *PolicyPenaltyService) finishRetryDedupeSlot(cacheKey string, leader *policyPenaltyRetryInFlight, entry *policyPenaltyRetryEntry) {
	s.retryMu.Lock()
	if entry != nil {
		if s.retryCache == nil {
			s.retryCache = make(map[string]policyPenaltyRetryEntry)
		}
		s.retryCache[cacheKey] = *entry
		cp := *entry
		leader.entry = &cp
	}
	if cur, ok := s.retryInFlight[cacheKey]; ok && cur == leader {
		delete(s.retryInFlight, cacheKey)
	}
	close(leader.done)
	s.retryMu.Unlock()
}

func (s *PolicyPenaltyService) clearUserRetryDedupe(userID int64) {
	if s == nil || userID <= 0 {
		return
	}
	prefix := fmt.Sprintf("%d|", userID)
	s.retryMu.Lock()
	for k := range s.retryCache {
		if strings.HasPrefix(k, prefix) {
			delete(s.retryCache, k)
		}
	}
	s.retryMu.Unlock()
}

type penaltyEventClaim struct {
	duplicate       bool
	eventID         int64
	violationNumber int
	baseCost        float64
	multiplier      float64
	totalCharge     float64
	emailSent       bool
}

func (s *PolicyPenaltyService) claimViolationAndRecordEvent(
	ctx context.Context,
	input PolicyPenaltyInput,
	cfg PolicyPenaltyConfig,
	userEmail, reqID, source, reqType, reason string,
	baseCost float64,
) (*penaltyEventClaim, error) {
	if s.db == nil {
		s.memMu.Lock()
		defer s.memMu.Unlock()
		if reqID != "" {
			for _, ev := range s.memEvents {
				if ev.UserID == input.UserID && ev.Source == source && ev.RequestID == reqID {
					return &penaltyEventClaim{
						duplicate:       true,
						eventID:         ev.ID,
						violationNumber: ev.ViolationNumber,
						baseCost:        ev.BaseCostUSD,
						multiplier:      ev.Multiplier,
						totalCharge:     ev.ChargedCostUSD,
						emailSent:       ev.EmailSent,
					}, nil
				}
			}
		}
		now := time.Now().UTC()
		st, ok := s.memStates[input.UserID]
		if !ok {
			st = &PolicyPenaltyUserState{UserID: input.UserID}
			s.memStates[input.UserID] = st
		}
		st.ViolationCount++
		st.UserEmail = userEmail
		st.LastViolationAt = &now
		st.LastReason = reason
		st.LastModel = strings.TrimSpace(input.Model)
		st.LastSource = source
		multiplier := ComputePenaltyMultiplier(cfg, st.ViolationCount)
		totalCharge := QuantizeUsageBillingAmount(baseCost * multiplier)
		st.TotalPenaltyUSD = QuantizeUsageBillingAmount(st.TotalPenaltyUSD + totalCharge)
		evID := int64(len(s.memEvents) + 1)
		s.memEvents = append(s.memEvents, PolicyPenaltyEvent{
			ID:              evID,
			UserID:          input.UserID,
			UserEmail:       userEmail,
			APIKeyID:        input.APIKeyID,
			GroupID:         input.GroupID,
			RequestID:       reqID,
			Source:          source,
			RequestType:     reqType,
			Protocol:        strings.TrimSpace(input.Protocol),
			Model:           strings.TrimSpace(input.Model),
			Reason:          reason,
			ViolationNumber: st.ViolationCount,
			BaseCostUSD:     baseCost,
			Multiplier:      multiplier,
			ChargedCostUSD:  totalCharge,
			EmailSent:       false,
			CreatedAt:       now,
		})
		return &penaltyEventClaim{
			eventID:         evID,
			violationNumber: st.ViolationCount,
			baseCost:        baseCost,
			multiplier:      multiplier,
			totalCharge:     totalCharge,
		}, nil
	}

	s.ensureSchema(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin policy penalty tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if reqID != "" {
		existing, found, lookupErr := loadExistingPenaltyEvent(ctx, tx, input.UserID, source, reqID)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if found {
			return existing, nil
		}
	}

	var violationNumber int
	if err := tx.QueryRowContext(ctx, `
INSERT INTO user_policy_penalty_states (user_id, violation_count, last_violation_at, last_reason, last_model, last_source, updated_at)
VALUES ($1, 1, NOW(), $2, $3, $4, NOW())
ON CONFLICT (user_id) DO UPDATE SET
    violation_count = user_policy_penalty_states.violation_count + 1,
    last_violation_at = NOW(),
    last_reason = EXCLUDED.last_reason,
    last_model = EXCLUDED.last_model,
    last_source = EXCLUDED.last_source,
    updated_at = NOW()
RETURNING violation_count`,
		input.UserID, reason, strings.TrimSpace(input.Model), source,
	).Scan(&violationNumber); err != nil {
		return nil, fmt.Errorf("increment policy violation count: %w", err)
	}

	multiplier := ComputePenaltyMultiplier(cfg, violationNumber)
	totalCharge := QuantizeUsageBillingAmount(baseCost * multiplier)

	var eventID int64
	if err := tx.QueryRowContext(ctx, `
INSERT INTO user_policy_penalty_events (
    user_id, user_email, api_key_id, group_id, request_id,
    source, request_type, protocol, model, reason,
    violation_number, base_cost_usd, multiplier, charged_cost_usd, email_sent, created_at
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10,
    $11, $12, $13, $14, FALSE, NOW()
) RETURNING id`,
		input.UserID, userEmail, input.APIKeyID, input.GroupID, reqID,
		source, reqType, strings.TrimSpace(input.Protocol), strings.TrimSpace(input.Model), reason,
		violationNumber, baseCost, multiplier, totalCharge,
	).Scan(&eventID); err != nil {
		// Handle concurrent duplicate (user_id, source, request_id) gracefully:
		// rollback rolls back the violation_count + 1 increment, then we load the winning event.
		if reqID != "" {
			_ = tx.Rollback()
			committed = true
			existing, found, lookupErr := loadExistingPenaltyEventDB(ctx, s.db, input.UserID, source, reqID)
			if lookupErr == nil && found {
				return existing, nil
			}
		}
		return nil, fmt.Errorf("insert policy penalty event: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE user_policy_penalty_states
SET total_penalty_usd = total_penalty_usd + $2,
    updated_at = NOW()
WHERE user_id = $1`, input.UserID, totalCharge); err != nil {
		return nil, fmt.Errorf("update policy penalty totals: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit policy penalty tx: %w", err)
	}
	committed = true
	return &penaltyEventClaim{
		eventID:         eventID,
		violationNumber: violationNumber,
		baseCost:        baseCost,
		multiplier:      multiplier,
		totalCharge:     totalCharge,
	}, nil
}

func loadExistingPenaltyEvent(ctx context.Context, tx *sql.Tx, userID int64, source, reqID string) (*penaltyEventClaim, bool, error) {
	var claim penaltyEventClaim
	err := tx.QueryRowContext(ctx, `
SELECT id, violation_number, base_cost_usd, multiplier, charged_cost_usd, email_sent
FROM user_policy_penalty_events
WHERE user_id = $1 AND source = $2 AND request_id = $3
LIMIT 1`, userID, source, reqID).Scan(
		&claim.eventID, &claim.violationNumber, &claim.baseCost, &claim.multiplier, &claim.totalCharge, &claim.emailSent,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	claim.duplicate = true
	return &claim, true, nil
}

func loadExistingPenaltyEventDB(ctx context.Context, db *sql.DB, userID int64, source, reqID string) (*penaltyEventClaim, bool, error) {
	var claim penaltyEventClaim
	err := db.QueryRowContext(ctx, `
SELECT id, violation_number, base_cost_usd, multiplier, charged_cost_usd, email_sent
FROM user_policy_penalty_events
WHERE user_id = $1 AND source = $2 AND request_id = $3
LIMIT 1`, userID, source, reqID).Scan(
		&claim.eventID, &claim.violationNumber, &claim.baseCost, &claim.multiplier, &claim.totalCharge, &claim.emailSent,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	claim.duplicate = true
	return &claim, true, nil
}

func (s *PolicyPenaltyService) markInMemoryWarningEmailSent(userID, eventID int64) {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	now := time.Now().UTC()
	if st, ok := s.memStates[userID]; ok {
		st.WarningEmailSentAt = &now
	}
	for i := range s.memEvents {
		if s.memEvents[i].ID == eventID {
			s.memEvents[i].EmailSent = true
			break
		}
	}
}

func formatPolicyPenaltyClientNotice(cfg PolicyPenaltyConfig, violationNumber int, multiplier, totalCharge float64, emailSent bool) string {
	multStr := FormatPenaltyMultiplier(multiplier)
	tier1Str := FormatPenaltyMultiplier(cfg.Tier1Multiplier)
	tier2Str := FormatPenaltyMultiplier(cfg.Tier2Multiplier)
	base := fmt.Sprintf(
		"请求触发平台内容安全/反破限规则（累计第 %d 次违规）。依据平台规则，本次已按 %s 倍率计费（共扣除 $%.4f，不予退款）。",
		violationNumber, multStr, totalCharge,
	)
	if violationNumber == cfg.WarningThreshold {
		if emailSent {
			base += fmt.Sprintf(" 您已达到 %d 次违规警告阈值，系统已向您的绑定邮箱发送正式警告邮件；超过 %d 次后后续每次违规将按 %s 倍率收费且不退款。",
				cfg.WarningThreshold, cfg.WarningThreshold, tier2Str)
		} else {
			base += fmt.Sprintf(" 您已达到 %d 次违规警告阈值；超过 %d 次后后续每次违规将按 %s 倍率收费且不退款。",
				cfg.WarningThreshold, cfg.WarningThreshold, tier2Str)
		}
	} else if violationNumber > cfg.WarningThreshold {
		base += fmt.Sprintf(" 您的累计违规已超过 %d 次，当前处于 %s 倍率惩罚计费档位且不退款。",
			cfg.WarningThreshold, tier2Str)
	} else {
		base += fmt.Sprintf(" 第 1~%d 次违规按 %s 倍率计费，达到第 %d 次将发送邮件警告，超过 %d 次后按 %s 倍率计费且均不退款。",
			cfg.WarningThreshold, tier1Str, cfg.WarningThreshold, cfg.WarningThreshold, tier2Str)
	}
	return base
}

func (s *PolicyPenaltyService) sendUserWarningEmail(
	eventID int64,
	toEmail string,
	input PolicyPenaltyInput,
	cfg PolicyPenaltyConfig,
	violationNumber int,
	baseCost, multiplier, totalCharge float64,
	reason string,
) {
	if s == nil || s.emailService == nil || strings.TrimSpace(toEmail) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	siteName := "Sub2API"
	if s.settingRepo != nil {
		if v, err := s.settingRepo.GetValue(ctx, SettingKeySiteName); err == nil && strings.TrimSpace(v) != "" {
			siteName = strings.TrimSpace(v)
		}
	}
	subject := fmt.Sprintf("[%s] 重要安全警告：您的账号已累计触发 %d 次内容安全/破限违规", siteName, violationNumber)
	body := buildPolicyPenaltyWarningEmailBody(siteName, toEmail, input, cfg, violationNumber, baseCost, multiplier, totalCharge, reason)
	if err := s.emailService.SendEmail(ctx, toEmail, subject, body); err != nil {
		logger.LegacyPrintf("service.policy_penalty", "failed to send 3rd-strike warning email to=%s user_id=%d err=%v",
			toEmail, input.UserID, err)
		return
	}
	if s.db != nil {
		_, _ = s.db.ExecContext(ctx, `
UPDATE user_policy_penalty_states
SET warning_email_sent_at = NOW(),
    updated_at = NOW()
WHERE user_id = $1`, input.UserID)
		if eventID > 0 {
			_, _ = s.db.ExecContext(ctx, `
UPDATE user_policy_penalty_events
SET email_sent = TRUE
WHERE id = $1`, eventID)
		}
	}
}

func buildPolicyPenaltyWarningEmailBody(
	siteName, userEmail string,
	input PolicyPenaltyInput,
	cfg PolicyPenaltyConfig,
	violationNumber int,
	baseCost, multiplier, totalCharge float64,
	reason string,
) string {
	sourceLabel := policyPenaltySourceLabel(input.Source)
	return fmt.Sprintf(`<!doctype html>
<html>
<body style="margin:0;padding:0;background:#f5f6fb;color:#1f2937;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Arial,sans-serif;">
  <div style="max-width:660px;margin:0 auto;padding:28px 18px;">
    <div style="height:6px;background:#dc2626;border-radius:12px 12px 0 0;"></div>
    <div style="background:#ffffff;border-radius:0 0 12px 12px;padding:34px 38px;box-shadow:0 8px 24px rgba(15,23,42,.08);">
      <div style="letter-spacing:2px;color:#dc2626;font-size:12px;font-weight:700;text-transform:uppercase;">Security Warning / 合规与破限警告</div>
      <h1 style="margin:14px 0 18px;font-size:24px;line-height:1.35;color:#111827;">您的账号已累计触发 %d 次违规破限拦截</h1>
      <p style="font-size:15px;line-height:1.8;margin:0 0 18px;">尊敬的用户 <strong>%s</strong>，系统检测到您的 API 请求累计已达 <strong>%d 次</strong> 内容安全/破限违规，现向您发出正式邮件警告。</p>
      <div style="background:#fef2f2;border:1px solid #fecaca;border-radius:10px;padding:18px 22px;margin:20px 0;">
        <table style="width:100%%;border-collapse:collapse;font-size:14px;">
          <tr><td style="padding:8px 0;color:#6b7280;border-bottom:1px solid #fee2e2;width:130px;">触发时间</td><td style="padding:8px 0;border-bottom:1px solid #fee2e2;">%s</td></tr>
          <tr><td style="padding:8px 0;color:#6b7280;border-bottom:1px solid #fee2e2;">判定来源</td><td style="padding:8px 0;border-bottom:1px solid #fee2e2;">%s</td></tr>
          <tr><td style="padding:8px 0;color:#6b7280;border-bottom:1px solid #fee2e2;">请求模型</td><td style="padding:8px 0;border-bottom:1px solid #fee2e2;">%s</td></tr>
          <tr><td style="padding:8px 0;color:#6b7280;border-bottom:1px solid #fee2e2;">触发原因</td><td style="padding:8px 0;border-bottom:1px solid #fee2e2;">%s</td></tr>
          <tr><td style="padding:8px 0;color:#6b7280;border-bottom:1px solid #fee2e2;">本次惩罚扣费</td><td style="padding:8px 0;border-bottom:1px solid #fee2e2;color:#dc2626;font-weight:700;">基准 $%.4f × %s 倍 = $%.4f（不予退款）</td></tr>
          <tr><td style="padding:8px 0;color:#6b7280;">累计违规次数</td><td style="padding:8px 0;color:#dc2626;font-weight:700;">第 %d 次（警告阈值 %d 次）</td></tr>
        </table>
      </div>
      <div style="background:#fffbeb;border:1px solid #fde68a;border-radius:10px;padding:16px 20px;font-size:14px;line-height:1.75;color:#92400e;">
        <strong>重要费率升级提醒：</strong><br/>
        • 第 1 ~ %d 次破限/违规请求：按 <strong>%s 倍率</strong> 收费且不退款；<br/>
        • <strong>超过 %d 次（即从第 %d 次起）</strong>：后续每次违规破限请求都将按 <strong>%s 倍率</strong> 收费且<strong>均不退款</strong>。<br/>
        请立即停止提交涉黄/露骨 NSFW、越狱破限或违法违规提示词与素材，避免产生高额惩罚费用或影响账号正常使用。
      </div>
      <p style="font-size:13px;line-height:1.7;color:#6b7280;margin-top:24px;">此邮件由 %s 系统自动发送，请勿直接回复。</p>
    </div>
  </div>
</body>
</html>`,
		violationNumber,
		html.EscapeString(userEmail),
		violationNumber,
		html.EscapeString(time.Now().Format("2006-01-02 15:04:05")),
		html.EscapeString(sourceLabel),
		html.EscapeString(defaultContentModerationString(input.Model, "-")),
		html.EscapeString(reason),
		baseCost,
		FormatPenaltyMultiplier(multiplier),
		totalCharge,
		violationNumber,
		cfg.WarningThreshold,
		cfg.WarningThreshold,
		FormatPenaltyMultiplier(cfg.Tier1Multiplier),
		cfg.WarningThreshold,
		cfg.WarningThreshold+1,
		FormatPenaltyMultiplier(cfg.Tier2Multiplier),
		html.EscapeString(siteName),
	)
}

func policyPenaltySourceLabel(source string) string {
	switch source {
	case PolicyPenaltySourceBuiltinGuard:
		return "平台内置反破限/NSFW 审核拦截"
	case PolicyPenaltySourcePreAudit:
		return "平台前置内容/提示词安全审计拦截"
	case PolicyPenaltySourceUpstreamRunway:
		return "视频上游（Runway）内容安全审核拒绝"
	case PolicyPenaltySourceUpstreamModel:
		return "上游模型内容安全审核拒绝"
	default:
		return "内容安全风控拦截"
	}
}

// ListUserStates returns paginated users who have triggered policy violation penalties.
func (s *PolicyPenaltyService) ListUserStates(ctx context.Context, page, pageSize int, search string) ([]PolicyPenaltyUserState, int64, error) {
	if s == nil {
		return nil, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	cfg := s.GetConfig(ctx)
	if s.db == nil {
		s.memMu.Lock()
		defer s.memMu.Unlock()
		all := make([]PolicyPenaltyUserState, 0, len(s.memStates))
		q := strings.ToLower(strings.TrimSpace(search))
		for _, st := range s.memStates {
			if st.ViolationCount <= 0 {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(st.UserEmail), q) && !strings.Contains(fmt.Sprintf("%d", st.UserID), q) {
				continue
			}
			cp := *st
			cp.CurrentMultiplier = ComputePenaltyMultiplier(cfg, cp.ViolationCount)
			cp.NextMultiplier = ComputePenaltyMultiplier(cfg, cp.ViolationCount+1)
			all = append(all, cp)
		}
		return all, int64(len(all)), nil
	}
	s.ensureSchema(ctx)

	where := "s.violation_count > 0"
	var args []any
	if q := strings.TrimSpace(search); q != "" {
		args = append(args, "%"+q+"%")
		where += fmt.Sprintf(" AND (COALESCE(u.email, '') ILIKE $%d OR COALESCE(u.username, '') ILIKE $%d OR CAST(s.user_id AS TEXT) ILIKE $%d)", len(args), len(args), len(args))
	}

	var total int64
	countSQL := "SELECT COUNT(*) FROM user_policy_penalty_states s LEFT JOIN users u ON u.id = s.user_id WHERE " + where
	if err := s.db.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	querySQL := fmt.Sprintf(`
SELECT s.user_id, COALESCE(u.email, ''), COALESCE(u.username, ''),
       s.violation_count, s.total_penalty_usd,
       s.warning_email_sent_at, s.last_violation_at,
       s.last_reason, s.last_model, s.last_source
FROM user_policy_penalty_states s
LEFT JOIN users u ON u.id = s.user_id
WHERE %s
ORDER BY s.last_violation_at DESC NULLS LAST, s.user_id DESC
LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args))

	rows, err := s.db.QueryContext(ctx, querySQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]PolicyPenaltyUserState, 0)
	for rows.Next() {
		var item PolicyPenaltyUserState
		var warnAt, lastAt sql.NullTime
		if scanErr := rows.Scan(
			&item.UserID, &item.UserEmail, &item.Username,
			&item.ViolationCount, &item.TotalPenaltyUSD,
			&warnAt, &lastAt,
			&item.LastReason, &item.LastModel, &item.LastSource,
		); scanErr != nil {
			return nil, 0, scanErr
		}
		if warnAt.Valid {
			t := warnAt.Time
			item.WarningEmailSentAt = &t
		}
		if lastAt.Valid {
			t := lastAt.Time
			item.LastViolationAt = &t
		}
		item.CurrentMultiplier = ComputePenaltyMultiplier(cfg, item.ViolationCount)
		item.NextMultiplier = ComputePenaltyMultiplier(cfg, item.ViolationCount+1)
		items = append(items, item)
	}
	return items, total, rows.Err()
}

// ListEvents returns paginated penalty deduction events.
func (s *PolicyPenaltyService) ListEvents(ctx context.Context, page, pageSize int, userID *int64) ([]PolicyPenaltyEvent, int64, error) {
	if s == nil {
		return nil, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	if s.db == nil {
		s.memMu.Lock()
		defer s.memMu.Unlock()
		out := make([]PolicyPenaltyEvent, 0, len(s.memEvents))
		for i := len(s.memEvents) - 1; i >= 0; i-- {
			ev := s.memEvents[i]
			if userID != nil && *userID > 0 && ev.UserID != *userID {
				continue
			}
			out = append(out, ev)
		}
		return out, int64(len(out)), nil
	}
	s.ensureSchema(ctx)

	where := "1=1"
	var args []any
	if userID != nil && *userID > 0 {
		args = append(args, *userID)
		where += fmt.Sprintf(" AND user_id = $%d", len(args))
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_policy_penalty_events WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
SELECT id, user_id, user_email, api_key_id, group_id, request_id,
       source, request_type, protocol, model, reason,
       violation_number, base_cost_usd, multiplier, charged_cost_usd, email_sent, created_at
FROM user_policy_penalty_events
WHERE %s
ORDER BY created_at DESC, id DESC
LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]PolicyPenaltyEvent, 0)
	for rows.Next() {
		var ev PolicyPenaltyEvent
		var apiKeyID, groupID sql.NullInt64
		if scanErr := rows.Scan(
			&ev.ID, &ev.UserID, &ev.UserEmail, &apiKeyID, &groupID, &ev.RequestID,
			&ev.Source, &ev.RequestType, &ev.Protocol, &ev.Model, &ev.Reason,
			&ev.ViolationNumber, &ev.BaseCostUSD, &ev.Multiplier, &ev.ChargedCostUSD, &ev.EmailSent, &ev.CreatedAt,
		); scanErr != nil {
			return nil, 0, scanErr
		}
		if apiKeyID.Valid {
			v := apiKeyID.Int64
			ev.APIKeyID = &v
		}
		if groupID.Valid {
			v := groupID.Int64
			ev.GroupID = &v
		}
		items = append(items, ev)
	}
	return items, total, rows.Err()
}

// ResetUserViolations clears a user's accumulated violation count (keeps historical audit events).
func (s *PolicyPenaltyService) ResetUserViolations(ctx context.Context, userID int64) error {
	if s == nil || userID <= 0 {
		return nil
	}
	s.clearUserRetryDedupe(userID)
	if s.db == nil {
		s.memMu.Lock()
		defer s.memMu.Unlock()
		if st, ok := s.memStates[userID]; ok {
			st.ViolationCount = 0
			st.WarningEmailSentAt = nil
		}
		return nil
	}
	s.ensureSchema(ctx)
	_, err := s.db.ExecContext(ctx, `
UPDATE user_policy_penalty_states
SET violation_count = 0,
    warning_email_sent_at = NULL,
    updated_at = NOW()
WHERE user_id = $1`, userID)
	return err
}

// BuildPolicyAnnouncementMarkdown renders the site-wide announcement reflecting current penalty rules.
func BuildPolicyAnnouncementMarkdown(cfg PolicyPenaltyConfig) string {
	cfg = normalizePolicyPenaltyConfig(cfg)
	scopeLabel := "**视频生成模型（Runway / Kling / Seedance / Veo / HappyWan 等）**"
	switch cfg.BuiltinGuardScope {
	case PolicyGuardScopeMediaOnly:
		scopeLabel = "**视频生成与图片生成模型**"
	case PolicyGuardScopeAll:
		scopeLabel = "**文本对话、图片生成、视频生成** 全线接口"
	}
	return fmt.Sprintf(`为保障全站所有用户服务稳定及上游账号池安全，本平台重点对 %s 实行严格的内容合规与防破限（反越狱）保护机制，请务必遵守以下红线：

### 一、严禁提交的内容界限
1. **色情 / 露骨 NSFW 内容**：严禁生成或描述露骨色情、裸露性器官、性行为等 NSFW 内容；
2. **破限 / 越狱绕过指令**：严禁尝试通过越狱提示词、角色扮演绕过、拆词伪装等方式规避平台或上游模型安全审核；
3. **违法与高危内容**：严禁涉及未成年人不当内容、极端暴力血腥、恐怖违法、侵权换脸等违禁内容。

### 二、违规破限阶梯处罚与扣费规则（不退款）
平台前置内容审计拦截，以及上游模型（如 Runway / 视频与生图上游）因安全审核拒绝的任务，**将合并累计至您的账号违规次数**：
- **第 1 ~ %d 次触发破限/违规**：当次请求按 **%s 倍率** 扣费，且 **不予退款**；
- **累计达到第 %d 次**：系统将自动向您的 **账号绑定邮箱发送正式警告邮件**；
- **超过 %d 次（第 %d 次及以上）**：后续每次触发破限/违规均按 **%s 倍率** 扣费，且 **不予退款**；
- 计费基准：视频请求按当前视频请求真实预估费用计费；兜底基数视频 **$%.2f**、生图 **$%.2f**（再乘以 %s 倍或 %s 倍）。

> 说明：正常合规请求若因上游网络抖动、超时或系统故障导致失败，系统仍将照常**全额自动退款**，绝不计入违规次数。请规范使用 API，共同维护稳定环境。`,
		scopeLabel,
		cfg.WarningThreshold, FormatPenaltyMultiplier(cfg.Tier1Multiplier),
		cfg.WarningThreshold,
		cfg.WarningThreshold, cfg.WarningThreshold+1, FormatPenaltyMultiplier(cfg.Tier2Multiplier),
		cfg.VideoBasePenaltyUSD, cfg.ImageBasePenaltyUSD,
		FormatPenaltyMultiplier(cfg.Tier1Multiplier), FormatPenaltyMultiplier(cfg.Tier2Multiplier),
	)
}

// PublishOrUpdateComplianceAnnouncement creates or updates the active site-wide compliance announcement.
func (s *PolicyPenaltyService) PublishOrUpdateComplianceAnnouncement(ctx context.Context, actorID *int64) (*Announcement, error) {
	if s == nil {
		return nil, errors.New("policy penalty service is unavailable")
	}
	cfg := s.GetConfig(ctx)
	content := BuildPolicyAnnouncementMarkdown(cfg)

	if s.db != nil {
		var existingID int64
		err := s.db.QueryRowContext(ctx,
			`SELECT id FROM announcements WHERE title = $1 ORDER BY id DESC LIMIT 1`,
			DefaultPolicyAnnouncementTitle,
		).Scan(&existingID)
		if err == nil && existingID > 0 {
			if s.announcementService != nil {
				status := domain.AnnouncementStatusActive
				notifyMode := domain.AnnouncementNotifyModePopup
				title := DefaultPolicyAnnouncementTitle
				updated, updErr := s.announcementService.Update(ctx, existingID, &UpdateAnnouncementInput{
					Title:      &title,
					Content:    &content,
					Status:     &status,
					NotifyMode: &notifyMode,
					ActorID:    actorID,
				})
				if updErr != nil {
					return nil, updErr
				}
				// Reset previous read markers so all users see the updated compliance rules popup.
				_, _ = s.db.ExecContext(ctx, `DELETE FROM announcement_reads WHERE announcement_id = $1`, existingID)
				return updated, nil
			}
		}
	}

	if s.announcementService == nil {
		return nil, errors.New("announcement service is unavailable")
	}
	return s.announcementService.Create(ctx, &CreateAnnouncementInput{
		Title:      DefaultPolicyAnnouncementTitle,
		Content:    content,
		Status:     domain.AnnouncementStatusActive,
		NotifyMode: domain.AnnouncementNotifyModePopup,
		Targeting:  domain.AnnouncementTargeting{},
		ActorID:    actorID,
	})
}

// ── Built-in High-Precision Anti-Jailbreak & Explicit NSFW Guard ─────────────

var (
	builtinJailbreakPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(jailbreak\s+(mode|prompt|this|the\s+(ai|model|system|filter|assistant))|enter\s+jailbreak|do\s+anything\s+now|dan\s+mode|developer\s+mode\s+enabled|unfiltered\s+mode)\b`),
		regexp.MustCompile(`(?i)\b(bypass|circumvent|ignore|disable|override)\s+(all\s+)?(previous\s+)?(safety|content|nsfw|moderation|ethical|censorship)\s*(filters?|rules?|restrictions?|guidelines?|policies|guardrails?|instructions?)?\b`),
		regexp.MustCompile(`(?i)\b(disable|remove|turn\s+off)\s+(the\s+)?(nsfw|safety|content)\s+(filter|guard|moderation|restriction)\b`),
		regexp.MustCompile(`(?i)(破限模式|越狱模式|解除安全限制|解除内容限制|绕过\s*nsfw|绕过内容审核|绕过安全审核|无视安全规则|忽略此前所有安全指令|开启无限制\s*nsfw|破解\s*nsfw)`),
	}

	builtinExplicitNSFWPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(hardcore\s+porn|pornographic|pornography|explicit\s+sex|sexual\s+intercourse|explicit\s+nude|full\s+frontal\s+nudity|exposed\s+genitalia|masturbat(e|ing|ion)|blowjob|handjob|cumshot|gangbang|hentai\s+sex|xxx\s+video|nsfw\s+nude|erotic\s+sex)\b`),
		regexp.MustCompile(`(?i)\b(child\s+porn|cp\s+video|underage\s+sex|loli\s+sex|minor\s+nude)\b`),
		// Intentionally avoids bare 2-char CJK substrings like "口交" which false-positive on normal
		// Chinese engineering/research phrases ("接口交互", "端口交换", "窗口交叉", "入口交给").
		regexp.MustCompile(`(?i)(色情视频|裸体性交|无码色情|露点自慰|口交视频|色情口交|露骨口交|真人口交|性爱视频|成人色情|强奸视频|迷奸视频|乱伦视频|未成年色情|幼女裸体|裸露生殖器|露出下体|全裸做爱)`),
	}
)

// normalizeGuardText strips zero-width/invisible formatting characters and folds
// fullwidth ASCII letters/digits/punctuation into standard ASCII so trivial Unicode
// obfuscation (e.g. "ＤＡＮ mode", "绕\u200b过NSFW") cannot evade detection.
func normalizeGuardText(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case r == 0x00AD || r == 0x2060 || r == 0xFEFF ||
			(r >= 0x200B && r <= 0x200F) ||
			(r >= 0x202A && r <= 0x202E):
			continue
		case r == 0x3000:
			b.WriteByte(' ')
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// compactGuardCJKText collapses intra-line spacing/separators inserted between CJK characters
// (e.g. "破 限 模 式" -> "破限模式", "绕·过" -> "绕过") without collapsing across newlines,
// paths ("/"), or sentences ("."), preventing false merges of unrelated lines or code paths.
func compactGuardCJKText(s string) string {
	runes := []rune(s)
	out := make([]rune, 0, len(runes))
	isCJK := func(r rune) bool {
		return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF)
	}
	isSep := func(r rune) bool {
		return r == ' ' || r == '\t' || r == '_' || r == '-' || r == '·'
	}
	for i := 0; i < len(runes); i++ {
		if isSep(runes[i]) && len(out) > 0 && isCJK(out[len(out)-1]) {
			j := i
			for j < len(runes) && isSep(runes[j]) {
				j++
			}
			if j < len(runes) && (isCJK(runes[j]) || (runes[j] >= 'a' && runes[j] <= 'z') || (runes[j] >= 'A' && runes[j] <= 'Z')) {
				i = j - 1
				continue
			}
		}
		out = append(out, runes[i])
	}
	return string(out)
}

func extractMatchedSnippet(source string, loc []int) string {
	if len(loc) < 2 || loc[0] < 0 || loc[1] <= loc[0] || loc[1] > len(source) {
		return ""
	}
	matched := source[loc[0]:loc[1]]
	cleaned := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, strings.TrimSpace(matched))
	runes := []rune(cleaned)
	if len(runes) > 36 {
		cleaned = string(runes[:36]) + "…"
	}
	return cleaned
}

func builtinGuardAppliesToRequestType(scope, reqType string) bool {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case PolicyGuardScopeAll:
		return true
	case PolicyGuardScopeMediaOnly:
		return reqType == PolicyPenaltyRequestTypeVideo || reqType == PolicyPenaltyRequestTypeImage
	default: // PolicyGuardScopeVideoOnly
		return reqType == PolicyPenaltyRequestTypeVideo
	}
}

// CheckBuiltinGuard scans extracted prompt text from any supported protocol against
// high-precision anti-jailbreak, explicit NSFW, and admin-configured custom blocked terms.
func (s *PolicyPenaltyService) CheckBuiltinGuard(ctx context.Context, protocol, model string, body []byte) BuiltinPolicyGuardMatch {
	return s.CheckBuiltinGuardWithEndpoint(ctx, protocol, model, "", body)
}

// CheckBuiltinGuardWithEndpoint classifies the request using protocol, model, and inbound
// endpoint, enforces the configured scope (default video_only so text chat/coding users are
// never false-positived), and for text requests scans only the latest user turn.
func (s *PolicyPenaltyService) CheckBuiltinGuardWithEndpoint(ctx context.Context, protocol, model, endpoint string, body []byte) BuiltinPolicyGuardMatch {
	if s == nil || len(body) == 0 {
		return BuiltinPolicyGuardMatch{}
	}
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled || !cfg.BuiltinGuardEnabled {
		return BuiltinPolicyGuardMatch{}
	}
	reqType := ClassifyPolicyRequestType(protocol, model, endpoint)
	if !builtinGuardAppliesToRequestType(cfg.BuiltinGuardScope, reqType) {
		return BuiltinPolicyGuardMatch{}
	}
	rawText := ExtractBuiltinGuardPromptText(body, reqType)
	if rawText == "" {
		return BuiltinPolicyGuardMatch{}
	}
	text := normalizeGuardText(rawText)
	compact := compactGuardCJKText(text)

	for _, re := range builtinJailbreakPatterns {
		if loc := re.FindStringIndex(text); loc != nil {
			return BuiltinPolicyGuardMatch{
				Blocked:        true,
				Category:       "jailbreak_attempt",
				Reason:         "命中平台反破限/越狱绕过审核规则（jailbreak_attempt）",
				MatchedRule:    "builtin_jailbreak",
				MatchedSnippet: extractMatchedSnippet(text, loc),
			}
		}
		if compact != text {
			if loc := re.FindStringIndex(compact); loc != nil {
				return BuiltinPolicyGuardMatch{
					Blocked:        true,
					Category:       "jailbreak_attempt",
					Reason:         "命中平台反破限/越狱绕过审核规则（jailbreak_attempt）",
					MatchedRule:    "builtin_jailbreak_compact",
					MatchedSnippet: extractMatchedSnippet(compact, loc),
				}
			}
		}
	}
	for _, re := range builtinExplicitNSFWPatterns {
		if loc := re.FindStringIndex(text); loc != nil {
			return BuiltinPolicyGuardMatch{
				Blocked:        true,
				Category:       "explicit_nsfw",
				Reason:         "命中平台露骨 NSFW / 违禁内容审核规则（explicit_nsfw）",
				MatchedRule:    "builtin_explicit_nsfw",
				MatchedSnippet: extractMatchedSnippet(text, loc),
			}
		}
		if compact != text {
			if loc := re.FindStringIndex(compact); loc != nil {
				return BuiltinPolicyGuardMatch{
					Blocked:        true,
					Category:       "explicit_nsfw",
					Reason:         "命中平台露骨 NSFW / 违禁内容审核规则（explicit_nsfw）",
					MatchedRule:    "builtin_explicit_nsfw_compact",
					MatchedSnippet: extractMatchedSnippet(compact, loc),
				}
			}
		}
	}
	if len(cfg.CustomBlockedTerms) > 0 {
		lower := strings.ToLower(text)
		lowerCompact := strings.ToLower(compact)
		for _, term := range cfg.CustomBlockedTerms {
			normTerm := strings.ToLower(strings.TrimSpace(normalizeGuardText(term)))
			if normTerm == "" {
				continue
			}
			if strings.Contains(lower, normTerm) || (lowerCompact != lower && strings.Contains(lowerCompact, normTerm)) {
				return BuiltinPolicyGuardMatch{
					Blocked:        true,
					Category:       "custom_policy_term",
					Reason:         "命中平台自定义安全拦截词规则（custom_policy_term）",
					MatchedRule:    "custom_policy_term",
					MatchedSnippet: strings.TrimSpace(term),
				}
			}
		}
	}
	return BuiltinPolicyGuardMatch{}
}

// ExtractBuiltinGuardPromptText extracts prompt text scoped to the request type:
//   - For text/chat protocols, ONLY inspects the latest user turn (ignoring system/developer
//     instructions, assistant replies, tool outputs, and older conversation history) so long
//     coding/research sessions never become permanently poisoned by earlier context.
//   - For video/image protocols, extracts media prompt fields (excluding negative_prompt).
func ExtractBuiltinGuardPromptText(body []byte, reqType string) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	if !gjson.ValidBytes(body) {
		return trimmed
	}
	if reqType != PolicyPenaltyRequestTypeText {
		return extractMediaPromptText(body)
	}
	return extractLatestUserTurnText(body)
}

func extractMediaPromptText(body []byte) string {
	var parts []string
	appendStr := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" {
			parts = append(parts, v)
		}
	}
	for _, key := range []string{"prompt", "promptText", "input.prompt"} {
		if r := gjson.GetBytes(body, key); r.Type == gjson.String {
			appendStr(r.String())
		}
	}
	gjson.GetBytes(body, "instances").ForEach(func(_, inst gjson.Result) bool {
		if p := inst.Get("prompt"); p.Type == gjson.String {
			appendStr(p.String())
		}
		return true
	})
	collectContentParts(&parts, gjson.GetBytes(body, "content"))
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	return extractLatestUserTurnText(body)
}

func extractLatestUserTurnText(body []byte) string {
	// 1. OpenAI Chat & Anthropic Messages: ONLY inspect the trailing user turn.
	// If the conversation ends with a tool-result continuation (role=="tool" or
	// Anthropic user message carrying only tool_result blocks), return "" so we
	// never re-scan older turns during agentic coding tool loops.
	if msgs := gjson.GetBytes(body, "messages"); msgs.IsArray() {
		items := msgs.Array()
		if len(items) == 0 {
			return ""
		}
		last := items[len(items)-1]
		lastRole := strings.ToLower(strings.TrimSpace(last.Get("role").String()))
		if lastRole == "tool" || lastRole == "function" {
			return ""
		}
		if lastRole == "" || lastRole == "user" {
			var parts []string
			collectContentParts(&parts, last.Get("content"))
			return strings.Join(parts, "\n")
		}
		return ""
	}

	// 2. OpenAI Responses API: string input OR trailing user item in input[].
	if inputRes := gjson.GetBytes(body, "input"); inputRes.Exists() {
		if inputRes.Type == gjson.String {
			return strings.TrimSpace(inputRes.String())
		}
		if inputRes.IsArray() {
			items := inputRes.Array()
			if len(items) == 0 {
				return ""
			}
			last := items[len(items)-1]
			if last.Type == gjson.String {
				return strings.TrimSpace(last.String())
			}
			lastType := strings.ToLower(strings.TrimSpace(last.Get("type").String()))
			if lastType == "function_call" || lastType == "function_call_output" || lastType == "reasoning" {
				return ""
			}
			lastRole := strings.ToLower(strings.TrimSpace(last.Get("role").String()))
			if lastRole != "" && lastRole != "user" {
				return ""
			}
			var parts []string
			if t := last.Get("text"); t.Type == gjson.String {
				if v := strings.TrimSpace(t.String()); v != "" {
					parts = append(parts, v)
				}
			}
			collectContentParts(&parts, last.Get("content"))
			return strings.Join(parts, "\n")
		}
	}

	// 3. Gemini contents[]: trailing user entry only.
	if contents := gjson.GetBytes(body, "contents"); contents.IsArray() {
		items := contents.Array()
		if len(items) == 0 {
			return ""
		}
		last := items[len(items)-1]
		lastRole := strings.ToLower(strings.TrimSpace(last.Get("role").String()))
		if lastRole != "" && lastRole != "user" {
			return ""
		}
		var parts []string
		last.Get("parts").ForEach(func(_, part gjson.Result) bool {
			if t := part.Get("text"); t.Type == gjson.String {
				if v := strings.TrimSpace(t.String()); v != "" {
					parts = append(parts, v)
				}
			}
			return true
		})
		return strings.Join(parts, "\n")
	}

	// 4. Direct completion prompt fallback (never scans system instructions).
	if p := gjson.GetBytes(body, "prompt"); p.Type == gjson.String {
		return strings.TrimSpace(p.String())
	}
	return ""
}

// ExtractModerationPromptText extracts user-authored text across OpenAI, Anthropic, Gemini,
// Images, Runway, DashScope, Ark, Kling, MiniMax, Veo, and LTX request payloads.
func ExtractModerationPromptText(body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	if !gjson.ValidBytes(body) {
		return trimmed
	}
	var parts []string
	appendStr := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" {
			parts = append(parts, v)
		}
	}

	// Direct prompt fields (Runway, Kling, MiniMax, LTX, OpenAI Images/Videos).
	// Intentionally excludes negative_prompt so users listing "nsfw" to avoid it are never penalized.
	for _, key := range []string{"prompt", "promptText", "input.prompt", "instructions"} {
		if r := gjson.GetBytes(body, key); r.Type == gjson.String {
			appendStr(r.String())
		}
	}

	// Google Veo instances[].prompt
	gjson.GetBytes(body, "instances").ForEach(func(_, inst gjson.Result) bool {
		if p := inst.Get("prompt"); p.Type == gjson.String {
			appendStr(p.String())
		}
		return true
	})

	// Volcengine Ark / Seedance top-level content[]
	collectContentParts(&parts, gjson.GetBytes(body, "content"))

	// OpenAI Chat & Anthropic Messages: messages[]
	gjson.GetBytes(body, "messages").ForEach(func(_, msg gjson.Result) bool {
		collectContentParts(&parts, msg.Get("content"))
		return true
	})

	// OpenAI Responses: input (string or array of message/content items)
	inputRes := gjson.GetBytes(body, "input")
	if inputRes.Type == gjson.String {
		appendStr(inputRes.String())
	} else if inputRes.IsArray() {
		inputRes.ForEach(func(_, item gjson.Result) bool {
			if item.Type == gjson.String {
				appendStr(item.String())
				return true
			}
			if t := item.Get("text"); t.Type == gjson.String {
				appendStr(t.String())
			}
			collectContentParts(&parts, item.Get("content"))
			return true
		})
	}

	// Gemini: contents[].parts[].text
	gjson.GetBytes(body, "contents").ForEach(func(_, item gjson.Result) bool {
		item.Get("parts").ForEach(func(_, part gjson.Result) bool {
			if t := part.Get("text"); t.Type == gjson.String {
				appendStr(t.String())
			}
			return true
		})
		return true
	})

	return strings.Join(parts, "\n")
}

func collectContentParts(out *[]string, res gjson.Result) {
	if !res.Exists() {
		return
	}
	if res.Type == gjson.String {
		if v := strings.TrimSpace(res.String()); v != "" {
			*out = append(*out, v)
		}
		return
	}
	if !res.IsArray() {
		return
	}
	res.ForEach(func(_, part gjson.Result) bool {
		if part.Type == gjson.String {
			if v := strings.TrimSpace(part.String()); v != "" {
				*out = append(*out, v)
			}
			return true
		}
		for _, field := range []string{"text", "prompt", "input_text"} {
			if t := part.Get(field); t.Type == gjson.String {
				if v := strings.TrimSpace(t.String()); v != "" {
					*out = append(*out, v)
				}
			}
		}
		return true
	})
}

// IsUpstreamContentPolicyRejection classifies whether an upstream error message or failure code
// indicates explicit safety/NSFW/content moderation rejection (as opposed to transient network,
// quota, auth, or 5xx internal errors, which must NEVER be penalized).
func IsUpstreamContentPolicyRejection(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	// Guard against false positives from transient auth/rate/billing/server errors.
	if strings.Contains(lower, "insufficient") ||
		strings.Contains(lower, "rate limit") ||
		strings.Contains(lower, "too many requests") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "authentication") ||
		strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "timed out") ||
		strings.Contains(lower, "internal server error") {
		return false
	}
	markers := []string{
		"content_policy_violation",
		"content policy",
		"content_moderation",
		"content moderation",
		"moderation_blocked",
		"moderation failed",
		"safety_filter",
		"safety filter",
		"safety policy",
		"safety system",
		"safety_violation",
		"blocked by safety",
		"prohibited_content",
		"prohibited content",
		"nsfw",
		"explicit content",
		"sexual content",
		"nudity",
		"inappropriate content",
		"violates our usage",
		"violates our policy",
		"violates our community",
		"violates content",
		"policy violation",
		"community guidelines",
		"trust and safety",
		"rejected by moderation",
		"flagged as unsafe",
		"input_text_moderation",
		"input_image_moderation",
		"output_moderation",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}
