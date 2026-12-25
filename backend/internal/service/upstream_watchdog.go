package service

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyUpstreamWatchdogConfig = "upstream_watchdog_config"
	SettingKeyUpstreamWatchdogEvents = "upstream_watchdog_events"

	DefaultUpstreamWatchdogThresholdPercent = 85.0
	DefaultUpstreamWatchdogWindowMinutes    = 60
	DefaultUpstreamWatchdogMinSamples       = 5
	DefaultUpstreamWatchdogCheckIntervalSec = 120
	DefaultUpstreamWatchdogCooldownMinutes  = 30
	DefaultUpstreamWatchdogProbeIntervalSec = 300

	upstreamWatchdogMaxHistoryPoints = 20
	upstreamWatchdogMaxEvents        = 50
	upstreamWatchdogProbeTimeout     = 8 * time.Second
)

// UpstreamWatchdogConfig controls active upstream health probing and <85% success-rate email alerting.
type UpstreamWatchdogConfig struct {
	Enabled                 bool     `json:"enabled"`
	SuccessRateThreshold    float64  `json:"success_rate_threshold"`
	WindowMinutes           int      `json:"window_minutes"`
	MinSamples              int      `json:"min_samples"`
	CheckIntervalSeconds    int      `json:"check_interval_seconds"`
	CooldownMinutes         int      `json:"cooldown_minutes"`
	ProbeEnabled            bool     `json:"probe_enabled"`
	ProbeIntervalSeconds    int      `json:"probe_interval_seconds"`
	NotifyOnRecovery        bool     `json:"notify_on_recovery"`
	AlertEmails             []string `json:"alert_emails"`
	EmailDisabledAccountIDs []int64  `json:"email_disabled_account_ids"`
}

func DefaultUpstreamWatchdogConfig() UpstreamWatchdogConfig {
	return UpstreamWatchdogConfig{
		Enabled:                 true,
		SuccessRateThreshold:    DefaultUpstreamWatchdogThresholdPercent,
		WindowMinutes:           DefaultUpstreamWatchdogWindowMinutes,
		MinSamples:              DefaultUpstreamWatchdogMinSamples,
		CheckIntervalSeconds:    DefaultUpstreamWatchdogCheckIntervalSec,
		CooldownMinutes:         DefaultUpstreamWatchdogCooldownMinutes,
		ProbeEnabled:            true,
		ProbeIntervalSeconds:    DefaultUpstreamWatchdogProbeIntervalSec,
		NotifyOnRecovery:        true,
		AlertEmails:             []string{},
		EmailDisabledAccountIDs: []int64{},
	}
}

func NormalizeUpstreamWatchdogConfig(in UpstreamWatchdogConfig) (UpstreamWatchdogConfig, error) {
	cfg := in
	if math.IsNaN(cfg.SuccessRateThreshold) || math.IsInf(cfg.SuccessRateThreshold, 0) {
		return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "success_rate_threshold must be a valid number")
	}
	if cfg.SuccessRateThreshold <= 0 {
		cfg.SuccessRateThreshold = DefaultUpstreamWatchdogThresholdPercent
	}
	if cfg.SuccessRateThreshold < 1 || cfg.SuccessRateThreshold > 100 {
		return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "success_rate_threshold must be between 1 and 100")
	}
	cfg.SuccessRateThreshold = math.Round(cfg.SuccessRateThreshold*10) / 10

	if cfg.WindowMinutes <= 0 {
		cfg.WindowMinutes = DefaultUpstreamWatchdogWindowMinutes
	}
	if cfg.WindowMinutes < 5 || cfg.WindowMinutes > 1440 {
		return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "window_minutes must be between 5 and 1440")
	}

	if cfg.MinSamples <= 0 {
		cfg.MinSamples = DefaultUpstreamWatchdogMinSamples
	}
	if cfg.MinSamples < 1 || cfg.MinSamples > 1000 {
		return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "min_samples must be between 1 and 1000")
	}

	if cfg.CheckIntervalSeconds <= 0 {
		cfg.CheckIntervalSeconds = DefaultUpstreamWatchdogCheckIntervalSec
	}
	if cfg.CheckIntervalSeconds < 30 || cfg.CheckIntervalSeconds > 3600 {
		return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "check_interval_seconds must be between 30 and 3600")
	}

	if cfg.CooldownMinutes <= 0 {
		cfg.CooldownMinutes = DefaultUpstreamWatchdogCooldownMinutes
	}
	if cfg.CooldownMinutes < 1 || cfg.CooldownMinutes > 1440 {
		return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "cooldown_minutes must be between 1 and 1440")
	}

	if cfg.ProbeIntervalSeconds <= 0 {
		cfg.ProbeIntervalSeconds = DefaultUpstreamWatchdogProbeIntervalSec
	}
	if cfg.ProbeIntervalSeconds < 60 || cfg.ProbeIntervalSeconds > 3600 {
		return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "probe_interval_seconds must be between 60 and 3600")
	}

	cleanEmails := make([]string, 0, len(cfg.AlertEmails))
	seen := make(map[string]struct{}, len(cfg.AlertEmails))
	for _, raw := range cfg.AlertEmails {
		email := strings.TrimSpace(raw)
		if email == "" {
			continue
		}
		if !strings.Contains(email, "@") || strings.ContainsAny(email, " \r\n\t,;") {
			return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", fmt.Sprintf("invalid alert email: %s", email))
		}
		lower := strings.ToLower(email)
		if _, exists := seen[lower]; exists {
			continue
		}
		seen[lower] = struct{}{}
		cleanEmails = append(cleanEmails, email)
	}
	cfg.AlertEmails = cleanEmails
	cleanDisabledIDs := make([]int64, 0, len(cfg.EmailDisabledAccountIDs))
	seenDisabledIDs := make(map[int64]struct{}, len(cfg.EmailDisabledAccountIDs))
	for _, accountID := range cfg.EmailDisabledAccountIDs {
		if accountID <= 0 {
			return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "email_disabled_account_ids must contain positive account IDs")
		}
		if _, exists := seenDisabledIDs[accountID]; exists {
			continue
		}
		seenDisabledIDs[accountID] = struct{}{}
		cleanDisabledIDs = append(cleanDisabledIDs, accountID)
	}
	if len(cleanDisabledIDs) > 10000 {
		return cfg, infraerrors.BadRequest("INVALID_WATCHDOG_CONFIG", "at most 10000 account email switches are supported")
	}
	cfg.EmailDisabledAccountIDs = cleanDisabledIDs
	return cfg, nil
}

// GetUpstreamWatchdogConfig loads the persisted watchdog config or returns factory defaults.
func (s *SettingService) GetUpstreamWatchdogConfig(ctx context.Context) UpstreamWatchdogConfig {
	def := DefaultUpstreamWatchdogConfig()
	if s == nil || s.settingRepo == nil {
		return def
	}
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayForwardingDBTimeout)
	defer cancel()
	raw, err := s.settingRepo.GetValue(dbCtx, SettingKeyUpstreamWatchdogConfig)
	if err != nil || strings.TrimSpace(raw) == "" {
		return def
	}
	var parsed UpstreamWatchdogConfig
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return def
	}
	norm, err := NormalizeUpstreamWatchdogConfig(parsed)
	if err != nil {
		return def
	}
	return norm
}

// UpdateUpstreamWatchdogConfig validates and persists the watchdog configuration.
func (s *SettingService) UpdateUpstreamWatchdogConfig(ctx context.Context, input UpstreamWatchdogConfig) (UpstreamWatchdogConfig, error) {
	norm, err := NormalizeUpstreamWatchdogConfig(input)
	if err != nil {
		return UpstreamWatchdogConfig{}, err
	}
	if s == nil || s.settingRepo == nil {
		return UpstreamWatchdogConfig{}, infraerrors.ServiceUnavailable("SETTING_SERVICE_UNAVAILABLE", "setting service unavailable")
	}
	raw, err := json.Marshal(norm)
	if err != nil {
		return UpstreamWatchdogConfig{}, err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyUpstreamWatchdogConfig, string(raw)); err != nil {
		return UpstreamWatchdogConfig{}, err
	}
	return norm, nil
}

// UpstreamProbeGroupRef identifies a group bound to an upstream account.
type UpstreamProbeGroupRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// UpstreamProbePoint represents one active probe tick.
type UpstreamProbePoint struct {
	CheckedAt  time.Time `json:"checked_at"`
	OK         bool      `json:"ok"`
	Degraded   bool      `json:"degraded,omitempty"`
	LatencyMs  int64     `json:"latency_ms"`
	StatusCode int       `json:"status_code,omitempty"`
	Error      string    `json:"error,omitempty"`
}

// UpstreamAccountProbeStatus is the admin-facing live health & probe snapshot per upstream account.
type UpstreamAccountProbeStatus struct {
	AccountID                 int64                   `json:"account_id"`
	AccountName               string                  `json:"account_name"`
	Platform                  string                  `json:"platform"`
	AccountType               string                  `json:"account_type"`
	AccountStatus             string                  `json:"account_status"`
	Schedulable               bool                    `json:"schedulable"`
	Groups                    []UpstreamProbeGroupRef `json:"groups"`
	ProbeSupported            bool                    `json:"probe_supported"`
	ProbeStatus               string                  `json:"probe_status"` // ok | degraded | error | untested
	LastLatencyMs             int64                   `json:"last_latency_ms"`
	LastStatusCode            int                     `json:"last_status_code,omitempty"`
	LastError                 string                  `json:"last_error,omitempty"`
	LastCheckedAt             *time.Time              `json:"last_checked_at,omitempty"`
	ProbeSuccessRate          *float64                `json:"probe_success_rate,omitempty"`
	ProbeSuccessCount         int                     `json:"probe_success_count"`
	ProbeTotalCount           int                     `json:"probe_total_count"`
	History                   []UpstreamProbePoint    `json:"history"`
	RunwayCreditsRemaining    *int64                  `json:"runway_credits_remaining,omitempty"`
	Alerting                  bool                    `json:"alerting"`
	EmailNotificationsEnabled bool                    `json:"email_notifications_enabled"`
}

// UpstreamTrafficHealthRow summarizes real-traffic success rate for a platform/group channel.
type UpstreamTrafficHealthRow struct {
	TargetKey       string   `json:"target_key"`
	Platform        string   `json:"platform"`
	GroupID         *int64   `json:"group_id,omitempty"`
	GroupName       string   `json:"group_name"`
	SuccessRequests int64    `json:"success_requests"`
	ErrorRequests   int64    `json:"error_requests"`
	TotalRequests   int64    `json:"total_requests"`
	SuccessRate     float64  `json:"success_rate"` // 0..100
	TTFTP50Ms       *int64   `json:"ttft_p50_ms,omitempty"`
	Alerting        bool     `json:"alerting"`
	Status          string   `json:"status"` // healthy | warning | alerting | idle
	HealthScore     *float64 `json:"health_score,omitempty"`
}

// UpstreamWatchdogAlertEvent records an alert, recovery, or test notification email.
type UpstreamWatchdogAlertEvent struct {
	ID           string    `json:"id"`
	TargetKey    string    `json:"target_key"`
	TargetName   string    `json:"target_name"`
	Platform     string    `json:"platform"`
	Source       string    `json:"source"`     // traffic | probe | test
	EventType    string    `json:"event_type"` // alert | recovery | test
	SuccessRate  float64   `json:"success_rate"`
	Threshold    float64   `json:"threshold"`
	SuccessCount int64     `json:"success_count"`
	TotalCount   int64     `json:"total_count"`
	Message      string    `json:"message"`
	Recipients   []string  `json:"recipients"`
	EmailSent    bool      `json:"email_sent"`
	EmailError   string    `json:"email_error,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// UpstreamWatchdogStatusResponse is returned to the admin Channel Monitor / Watchdog panel.
type UpstreamWatchdogStatusResponse struct {
	Config          UpstreamWatchdogConfig       `json:"config"`
	SMTPConfigured  bool                         `json:"smtp_configured"`
	AdminEmails     []string                     `json:"admin_emails"`
	LastRunAt       *time.Time                   `json:"last_run_at,omitempty"`
	LastProbeAt     *time.Time                   `json:"last_probe_at,omitempty"`
	AlertingCount   int                          `json:"alerting_count"`
	Accounts        []UpstreamAccountProbeStatus `json:"accounts"`
	TrafficChannels []UpstreamTrafficHealthRow   `json:"traffic_channels"`
	Events          []UpstreamWatchdogAlertEvent `json:"events"`
}

// UpstreamPublicProbePoint is the sanitized user-facing probe slot (no URLs, keys, or errors).
type UpstreamPublicProbePoint struct {
	CheckedAt time.Time `json:"checked_at"`
	OK        bool      `json:"ok"`
	Degraded  bool      `json:"degraded,omitempty"`
	LatencyMs int64     `json:"latency_ms"`
}

// UpstreamPublicGroupProbe is the sanitized user-facing per-group live probe summary shown on /monitor.
type UpstreamPublicGroupProbe struct {
	GroupID       int64                      `json:"group_id"`
	GroupName     string                     `json:"group_name"`
	Platform      string                     `json:"platform"`
	Status        string                     `json:"status"` // operational | degraded | down | unknown
	SuccessRate   *float64                   `json:"success_rate,omitempty"`
	AvgLatencyMs  int64                      `json:"avg_latency_ms"`
	OnlineNodes   int                        `json:"online_nodes"`
	TotalNodes    int                        `json:"total_nodes"`
	LastCheckedAt *time.Time                 `json:"last_checked_at,omitempty"`
	History       []UpstreamPublicProbePoint `json:"history"`
}

type upstreamWatchdogAlertState struct {
	Alerting      bool
	LastAlertAt   time.Time
	LastRate      float64
	LastTargetStr string
}

type upstreamAccountProbeState struct {
	History                []UpstreamProbePoint
	RunwayCreditsRemaining *int64
}

// UpstreamWatchdogEmailSender abstracts EmailService for testability.
type UpstreamWatchdogEmailSender interface {
	GetSMTPConfig(ctx context.Context) (*SMTPConfig, error)
	SendEmail(ctx context.Context, to, subject, body string) error
}

// UpstreamWatchdogTrafficReader abstracts ChannelMonitorV2Service matrix queries for testability.
type UpstreamWatchdogTrafficReader interface {
	ParseFilter(rangeValue string, platforms, models []string, groupIDs []int64) (ChannelMonitorV2Filter, error)
	Matrix(ctx context.Context, filter ChannelMonitorV2Filter, groupBy ChannelMonitorV2GroupBy, admin bool) (*ChannelMonitorV2Matrix, error)
}

// UpstreamWatchdogService probes upstream accounts/channels and fires email alerts
// whenever an upstream's success rate drops below the configured threshold (default 85%).
type UpstreamWatchdogService struct {
	adminService     AdminService
	settingService   *SettingService
	emailService     UpstreamWatchdogEmailSender
	monitorV2Service UpstreamWatchdogTrafficReader
	runwayService    *RunwayVideoService
	httpClient       *http.Client
	now              func() time.Time

	mu          sync.RWMutex
	configMu    sync.Mutex
	probes      map[int64]*upstreamAccountProbeState
	alertStates map[string]*upstreamWatchdogAlertState
	events      []UpstreamWatchdogAlertEvent
	eventsReady bool
	lastRunAt   *time.Time
	lastProbeAt *time.Time

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
}

func NewUpstreamWatchdogService(
	adminService AdminService,
	settingService *SettingService,
	emailService UpstreamWatchdogEmailSender,
	monitorV2Service UpstreamWatchdogTrafficReader,
	runwayService *RunwayVideoService,
) *UpstreamWatchdogService {
	return &UpstreamWatchdogService{
		adminService:     adminService,
		settingService:   settingService,
		emailService:     emailService,
		monitorV2Service: monitorV2Service,
		runwayService:    runwayService,
		httpClient: &http.Client{
			Timeout: upstreamWatchdogProbeTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now:         func() time.Time { return time.Now().UTC() },
		probes:      make(map[int64]*upstreamAccountProbeState),
		alertStates: make(map[string]*upstreamWatchdogAlertState),
		stopCh:      make(chan struct{}),
	}
}

// Start launches the periodic background watchdog loop. Safe to call multiple times.
func (s *UpstreamWatchdogService) Start() {
	if s == nil {
		return
	}
	s.startOnce.Do(func() {
		go s.loop()
	})
}

// Stop halts the background watchdog loop.
func (s *UpstreamWatchdogService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		if s.stopCh != nil {
			close(s.stopCh)
		}
	})
}

func (s *UpstreamWatchdogService) loop() {
	// Wait briefly on startup so DB/caches finish warming up before the first check.
	select {
	case <-time.After(15 * time.Second):
	case <-s.stopCh:
		return
	}

	for {
		cfg := s.GetConfig(context.Background())
		if cfg.Enabled {
			runCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			shouldProbe := cfg.ProbeEnabled && s.probeIntervalElapsed(time.Duration(cfg.ProbeIntervalSeconds)*time.Second)
			if shouldProbe {
				_, _ = s.ProbeAccounts(runCtx, 0)
			}
			_, _ = s.EvaluateOnce(runCtx)
			cancel()
		}

		waitSec := cfg.CheckIntervalSeconds
		if waitSec < 30 {
			waitSec = 30
		}
		timer := time.NewTimer(time.Duration(waitSec) * time.Second)
		select {
		case <-timer.C:
		case <-s.stopCh:
			timer.Stop()
			return
		}
	}
}

func (s *UpstreamWatchdogService) probeIntervalElapsed(interval time.Duration) bool {
	s.mu.RLock()
	last := s.lastProbeAt
	s.mu.RUnlock()
	if last == nil {
		return true
	}
	return s.now().Sub(*last) >= interval
}

func (s *UpstreamWatchdogService) GetConfig(ctx context.Context) UpstreamWatchdogConfig {
	if s == nil || s.settingService == nil {
		return DefaultUpstreamWatchdogConfig()
	}
	return s.settingService.GetUpstreamWatchdogConfig(ctx)
}

func (s *UpstreamWatchdogService) UpdateConfig(ctx context.Context, input UpstreamWatchdogConfig) (UpstreamWatchdogConfig, error) {
	if s == nil || s.settingService == nil {
		return UpstreamWatchdogConfig{}, infraerrors.ServiceUnavailable("SETTING_SERVICE_UNAVAILABLE", "setting service unavailable")
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if input.EmailDisabledAccountIDs == nil {
		input.EmailDisabledAccountIDs = s.GetConfig(ctx).EmailDisabledAccountIDs
	}
	return s.settingService.UpdateUpstreamWatchdogConfig(ctx, input)
}

// SetAccountEmailNotificationsEnabled persists the per-account toggle used by
// active probe alerts. Aggregated real-traffic channel alerts remain global.
func (s *UpstreamWatchdogService) SetAccountEmailNotificationsEnabled(ctx context.Context, accountID int64, enabled bool) (UpstreamWatchdogConfig, error) {
	if s == nil || s.settingService == nil {
		return UpstreamWatchdogConfig{}, infraerrors.ServiceUnavailable("SETTING_SERVICE_UNAVAILABLE", "setting service unavailable")
	}
	if accountID <= 0 {
		return UpstreamWatchdogConfig{}, infraerrors.BadRequest("INVALID_ACCOUNT_ID", "invalid upstream account ID")
	}
	accounts, _, err := s.listAllAccounts(ctx)
	if err != nil {
		return UpstreamWatchdogConfig{}, err
	}
	found := false
	for i := range accounts {
		if accounts[i].ID != accountID {
			continue
		}
		if !isAccountProbeSupported(&accounts[i]) {
			return UpstreamWatchdogConfig{}, infraerrors.BadRequest("ACCOUNT_PROBE_UNSUPPORTED", "this account does not support per-account probe email notifications")
		}
		found = true
		break
	}
	if !found {
		return UpstreamWatchdogConfig{}, infraerrors.NotFound("ACCOUNT_NOT_FOUND", "upstream account not found")
	}

	s.configMu.Lock()
	defer s.configMu.Unlock()
	cfg := s.GetConfig(ctx)
	disabled := make(map[int64]struct{}, len(cfg.EmailDisabledAccountIDs)+1)
	for _, id := range cfg.EmailDisabledAccountIDs {
		disabled[id] = struct{}{}
	}
	if enabled {
		delete(disabled, accountID)
	} else {
		disabled[accountID] = struct{}{}
	}
	cfg.EmailDisabledAccountIDs = make([]int64, 0, len(disabled))
	for id := range disabled {
		cfg.EmailDisabledAccountIDs = append(cfg.EmailDisabledAccountIDs, id)
	}
	sort.Slice(cfg.EmailDisabledAccountIDs, func(i, j int) bool { return cfg.EmailDisabledAccountIDs[i] < cfg.EmailDisabledAccountIDs[j] })
	updated, err := s.settingService.UpdateUpstreamWatchdogConfig(ctx, cfg)
	if err != nil {
		return UpstreamWatchdogConfig{}, err
	}
	if enabled {
		// Re-enabling mail for an account already below threshold should send on
		// the next check instead of waiting out the cooldown started while muted.
		s.mu.Lock()
		if state := s.alertStates[fmt.Sprintf("probe:%d", accountID)]; state != nil && state.Alerting {
			state.LastAlertAt = time.Time{}
		}
		s.mu.Unlock()
	}
	return updated, nil
}

func (s *UpstreamWatchdogService) ensureEventsLoaded(ctx context.Context) {
	s.mu.RLock()
	ready := s.eventsReady
	s.mu.RUnlock()
	if ready || s.settingService == nil || s.settingService.settingRepo == nil {
		return
	}
	raw, err := s.settingService.settingRepo.GetValue(ctx, SettingKeyUpstreamWatchdogEvents)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.eventsReady {
		return
	}
	if err == nil && strings.TrimSpace(raw) != "" {
		var loaded []UpstreamWatchdogAlertEvent
		if unmarshalErr := json.Unmarshal([]byte(raw), &loaded); unmarshalErr == nil {
			s.events = loaded
		}
	}
	s.eventsReady = true
}

func (s *UpstreamWatchdogService) appendEvent(ctx context.Context, evt UpstreamWatchdogAlertEvent) {
	s.ensureEventsLoaded(ctx)
	s.mu.Lock()
	s.events = append([]UpstreamWatchdogAlertEvent{evt}, s.events...)
	if len(s.events) > upstreamWatchdogMaxEvents {
		s.events = s.events[:upstreamWatchdogMaxEvents]
	}
	snapshot := make([]UpstreamWatchdogAlertEvent, len(s.events))
	copy(snapshot, s.events)
	s.mu.Unlock()

	if s.settingService != nil && s.settingService.settingRepo != nil {
		if raw, err := json.Marshal(snapshot); err == nil {
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			_ = s.settingService.settingRepo.Set(saveCtx, SettingKeyUpstreamWatchdogEvents, string(raw))
		}
	}
}

func (s *UpstreamWatchdogService) listAllAccounts(ctx context.Context) ([]Account, map[int64]string, error) {
	if s.adminService == nil {
		return nil, nil, nil
	}
	accounts, _, err := s.adminService.ListAccounts(ctx, 1, 500, "", "", "", "", 0, "", "id", "asc")
	if err != nil {
		return nil, nil, err
	}
	proxies, _ := s.adminService.GetAllProxies(ctx)
	proxyMap := make(map[int64]string, len(proxies))
	for _, p := range proxies {
		proxyMap[p.ID] = p.URL()
	}
	return accounts, proxyMap, nil
}

func (s *UpstreamWatchdogService) listAdminEmails(ctx context.Context) []string {
	if s.adminService == nil {
		return nil
	}
	users, _, err := s.adminService.ListUsers(ctx, 1, 50, UserListFilters{
		Role:   RoleAdmin,
		Status: StatusActive,
	}, "id", "asc")
	if err != nil {
		return nil
	}
	emails := make([]string, 0, len(users))
	seen := make(map[string]struct{}, len(users))
	for _, u := range users {
		e := strings.TrimSpace(u.Email)
		if e == "" || !strings.Contains(e, "@") {
			continue
		}
		lower := strings.ToLower(e)
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		emails = append(emails, e)
	}
	return emails
}

func (s *UpstreamWatchdogService) resolveAlertRecipients(ctx context.Context, cfg UpstreamWatchdogConfig) []string {
	if len(cfg.AlertEmails) > 0 {
		out := make([]string, len(cfg.AlertEmails))
		copy(out, cfg.AlertEmails)
		return out
	}
	return s.listAdminEmails(ctx)
}

func (s *UpstreamWatchdogService) isSMTPConfigured(ctx context.Context) bool {
	if s.emailService == nil {
		return false
	}
	cfg, err := s.emailService.GetSMTPConfig(ctx)
	return err == nil && cfg != nil && strings.TrimSpace(cfg.Host) != ""
}

// ProbeAccounts runs live health probes for either one specific account (accountID > 0)
// or all active schedulable accounts (accountID == 0).
func (s *UpstreamWatchdogService) ProbeAccounts(ctx context.Context, accountID int64) ([]UpstreamAccountProbeStatus, error) {
	accounts, proxyMap, err := s.listAllAccounts(ctx)
	if err != nil {
		return nil, err
	}

	targets := make([]Account, 0, len(accounts))
	for _, acc := range accounts {
		if accountID > 0 {
			if acc.ID == accountID {
				targets = append(targets, acc)
				break
			}
			continue
		}
		if acc.Status != StatusActive {
			continue
		}
		targets = append(targets, acc)
	}

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range targets {
		acc := targets[i]
		if !isAccountProbeSupported(&acc) {
			continue
		}
		proxyURL := ""
		if acc.ProxyID != nil && *acc.ProxyID > 0 {
			proxyURL = proxyMap[*acc.ProxyID]
		}
		wg.Add(1)
		go func(a Account, pURL string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			pt, credits := s.probeSingleAccount(ctx, &a, pURL)
			s.recordProbePoint(a.ID, pt, credits)
		}(acc, proxyURL)
	}
	wg.Wait()

	now := s.now()
	s.mu.Lock()
	s.lastProbeAt = &now
	s.mu.Unlock()

	return applyUpstreamWatchdogAccountEmailSettings(s.buildAccountStatuses(accounts), s.GetConfig(ctx)), nil
}

func applyUpstreamWatchdogAccountEmailSettings(statuses []UpstreamAccountProbeStatus, cfg UpstreamWatchdogConfig) []UpstreamAccountProbeStatus {
	disabled := make(map[int64]struct{}, len(cfg.EmailDisabledAccountIDs))
	for _, id := range cfg.EmailDisabledAccountIDs {
		disabled[id] = struct{}{}
	}
	for i := range statuses {
		_, isDisabled := disabled[statuses[i].AccountID]
		statuses[i].EmailNotificationsEnabled = statuses[i].ProbeSupported && !isDisabled
	}
	return statuses
}

func (s *UpstreamWatchdogService) recordProbePoint(accountID int64, pt UpstreamProbePoint, runwayCredits *int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.probes[accountID]
	if !ok {
		st = &upstreamAccountProbeState{}
		s.probes[accountID] = st
	}
	st.History = append(st.History, pt)
	if len(st.History) > upstreamWatchdogMaxHistoryPoints {
		st.History = st.History[len(st.History)-upstreamWatchdogMaxHistoryPoints:]
	}
	if runwayCredits != nil {
		val := *runwayCredits
		st.RunwayCreditsRemaining = &val
	}
}

func isAccountProbeSupported(acc *Account) bool {
	if acc == nil {
		return false
	}
	if acc.Platform == PlatformRunway {
		return strings.TrimSpace(acc.GetCredential("access_token")) != "" ||
			strings.TrimSpace(acc.GetCredential("token")) != ""
	}
	if strings.TrimSpace(acc.GetCredential("api_key")) != "" {
		return true
	}
	return false
}

func defaultUpstreamProbeBaseURL(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case PlatformOpenAI:
		return "https://api.openai.com"
	case PlatformAnthropic:
		return "https://api.anthropic.com"
	case PlatformGemini:
		return "https://generativelanguage.googleapis.com"
	case PlatformDeepseek:
		return "https://api.deepseek.com"
	case PlatformGrok:
		return "https://api.x.ai"
	case PlatformKimi:
		return "https://api.moonshot.cn"
	case PlatformZhipu:
		return "https://open.bigmodel.cn/api/paas/v4"
	case PlatformMiniMax:
		return "https://api.minimaxi.com"
	default:
		return ""
	}
}

func buildUpstreamProbeRequest(ctx context.Context, acc *Account) (*http.Request, error) {
	apiKey := strings.TrimSpace(acc.GetCredential("api_key"))
	if apiKey == "" {
		return nil, fmt.Errorf("missing api_key")
	}
	baseURL := strings.TrimSpace(acc.GetBaseURL())
	if baseURL == "" {
		baseURL = defaultUpstreamProbeBaseURL(acc.Platform)
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		return nil, fmt.Errorf("missing base_url")
	}

	var probeURL string
	platform := strings.ToLower(strings.TrimSpace(acc.Platform))
	switch platform {
	case PlatformGemini:
		if strings.HasSuffix(baseURL, "/v1beta") || strings.HasSuffix(baseURL, "/v1") {
			probeURL = baseURL + "/models?pageSize=1"
		} else {
			probeURL = baseURL + "/v1beta/models?pageSize=1"
		}
	case PlatformAnthropic:
		if strings.HasSuffix(baseURL, "/v1") {
			probeURL = baseURL + "/models?limit=1"
		} else {
			probeURL = baseURL + "/v1/models?limit=1"
		}
	default:
		if strings.HasSuffix(baseURL, "/v1") || strings.HasSuffix(baseURL, "/v4") {
			probeURL = baseURL + "/models"
		} else {
			probeURL = baseURL + "/v1/models"
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Sub2API-UpstreamProbe/1.0")
	switch platform {
	case PlatformAnthropic:
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case PlatformGemini:
		req.Header.Set("x-goog-api-key", apiKey)
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	return req, nil
}

func (s *UpstreamWatchdogService) httpClientForProxy(proxyURL string) *http.Client {
	trimmed := strings.TrimSpace(proxyURL)
	if trimmed == "" {
		return s.httpClient
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return s.httpClient
	}
	return &http.Client{
		Timeout: upstreamWatchdogProbeTimeout,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(parsed),
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (s *UpstreamWatchdogService) probeSingleAccount(ctx context.Context, acc *Account, proxyURL string) (UpstreamProbePoint, *int64) {
	started := time.Now()
	now := s.now()
	probeCtx, cancel := context.WithTimeout(ctx, upstreamWatchdogProbeTimeout)
	defer cancel()

	if acc.Platform == PlatformRunway {
		token := strings.TrimSpace(acc.GetCredential("access_token"))
		if token == "" {
			token = strings.TrimSpace(acc.GetCredential("token"))
		}
		teamID := RunwayWorkspaceIDFromCredentials(acc.Credentials)
		var (
			res *RunwayLoginResult
			err error
		)
		if s.runwayService != nil {
			res, err = s.runwayService.InspectTokenForWorkspace(probeCtx, proxyURL, token, teamID)
		} else {
			res, err = InspectRunwayWebTokenForWorkspace(probeCtx, nil, proxyURL, token, teamID)
		}
		latency := time.Since(started).Milliseconds()
		if err != nil {
			statusCode := 0
			var loginErr *RunwayLoginError
			if errorsAs(err, &loginErr) && loginErr != nil {
				statusCode = loginErr.Status
			}
			return UpstreamProbePoint{
				CheckedAt:  now,
				OK:         false,
				LatencyMs:  latency,
				StatusCode: statusCode,
				Error:      sanitizeProbeError(err.Error()),
			}, nil
		}
		var credits *int64
		if res != nil {
			for i := range res.Teams {
				if teamID == "" || res.Teams[i].ID == teamID {
					if res.Teams[i].CreditsRemaining != nil {
						v := int64(*res.Teams[i].CreditsRemaining)
						credits = &v
					}
					break
				}
			}
		}
		return UpstreamProbePoint{
			CheckedAt:  now,
			OK:         true,
			LatencyMs:  latency,
			StatusCode: http.StatusOK,
		}, credits
	}

	req, err := buildUpstreamProbeRequest(probeCtx, acc)
	if err != nil {
		return UpstreamProbePoint{
			CheckedAt: now,
			OK:        false,
			LatencyMs: time.Since(started).Milliseconds(),
			Error:     sanitizeProbeError(err.Error()),
		}, nil
	}

	resp, err := s.httpClientForProxy(proxyURL).Do(req)
	latency := time.Since(started).Milliseconds()
	if err != nil {
		return UpstreamProbePoint{
			CheckedAt: now,
			OK:        false,
			LatencyMs: latency,
			Error:     sanitizeProbeError(err.Error()),
		}, nil
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return UpstreamProbePoint{
			CheckedAt:  now,
			OK:         true,
			LatencyMs:  latency,
			StatusCode: resp.StatusCode,
		}, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return UpstreamProbePoint{
			CheckedAt:  now,
			OK:         true,
			Degraded:   true,
			LatencyMs:  latency,
			StatusCode: resp.StatusCode,
			Error:      "HTTP 429 rate limited",
		}, nil
	default:
		return UpstreamProbePoint{
			CheckedAt:  now,
			OK:         false,
			LatencyMs:  latency,
			StatusCode: resp.StatusCode,
			Error:      fmt.Sprintf("HTTP %d", resp.StatusCode),
		}, nil
	}
}

func errorsAs[T error](err error, target *T) bool {
	if err == nil {
		return false
	}
	if v, ok := err.(T); ok {
		*target = v
		return true
	}
	type unwrapper interface{ Unwrap() error }
	for err != nil {
		if v, ok := err.(T); ok {
			*target = v
			return true
		}
		u, ok := err.(unwrapper)
		if !ok {
			break
		}
		err = u.Unwrap()
	}
	return false
}

func sanitizeProbeError(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > 160 {
		msg = msg[:160] + "..."
	}
	// Never echo potential bearer/api-key fragments.
	if idx := strings.Index(strings.ToLower(msg), "sk-"); idx >= 0 {
		msg = msg[:idx] + "sk-***"
	}
	if idx := strings.Index(strings.ToLower(msg), "bearer "); idx >= 0 {
		msg = msg[:idx] + "Bearer ***"
	}
	return msg
}

func (s *UpstreamWatchdogService) fetchTrafficChannels(ctx context.Context, cfg UpstreamWatchdogConfig) []UpstreamTrafficHealthRow {
	if s.monitorV2Service == nil {
		return nil
	}
	rangeKey := "90m"
	if cfg.WindowMinutes > 90 {
		rangeKey = "24h"
	}
	filter, err := s.monitorV2Service.ParseFilter(rangeKey, nil, nil, nil)
	if err != nil {
		return nil
	}
	matrix, err := s.monitorV2Service.Matrix(ctx, filter, ChannelMonitorV2GroupByPlatformGroup, true)
	if err != nil || matrix == nil {
		return nil
	}

	rows := make([]UpstreamTrafficHealthRow, 0, len(matrix.Items))
	for _, item := range matrix.Items {
		total := item.Metrics.RequestCount
		rate := 100.0
		if total > 0 {
			rate = math.Round(item.Metrics.SuccessRate*1000) / 10
		}
		groupLabel := item.GroupName
		if groupLabel == "" && item.GroupID != nil {
			groupLabel = fmt.Sprintf("Group #%d", *item.GroupID)
		}
		if groupLabel == "" {
			if item.Model != "" {
				groupLabel = item.Model
			} else {
				groupLabel = item.Platform
			}
		}
		targetKey := fmt.Sprintf("traffic:%s:%d", item.Platform, derefInt64(item.GroupID))
		alerting := total >= int64(cfg.MinSamples) && rate < cfg.SuccessRateThreshold
		status := "healthy"
		switch {
		case total == 0:
			status = "idle"
		case alerting:
			status = "alerting"
		case rate < cfg.SuccessRateThreshold+5:
			status = "warning"
		}
		rows = append(rows, UpstreamTrafficHealthRow{
			TargetKey:       targetKey,
			Platform:        item.Platform,
			GroupID:         item.GroupID,
			GroupName:       groupLabel,
			SuccessRequests: item.Metrics.SuccessRequests,
			ErrorRequests:   item.Metrics.ErrorRequests,
			TotalRequests:   total,
			SuccessRate:     rate,
			TTFTP50Ms:       item.Metrics.TTFT.P50Ms,
			Alerting:        alerting,
			Status:          status,
			HealthScore:     item.Health.Score,
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Alerting != rows[j].Alerting {
			return rows[i].Alerting
		}
		if rows[i].TotalRequests != rows[j].TotalRequests {
			return rows[i].TotalRequests > rows[j].TotalRequests
		}
		return rows[i].TargetKey < rows[j].TargetKey
	})
	return rows
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// EvaluateOnce checks all traffic channels and active probe histories against the configured threshold
// (default 85%), sending alert/recovery emails with per-target cooldown.
func (s *UpstreamWatchdogService) EvaluateOnce(ctx context.Context) (*UpstreamWatchdogStatusResponse, error) {
	cfg := s.GetConfig(ctx)
	now := s.now()
	s.mu.Lock()
	s.lastRunAt = &now
	s.mu.Unlock()

	accounts, _, err := s.listAllAccounts(ctx)
	if err != nil {
		return nil, err
	}
	trafficRows := s.fetchTrafficChannels(ctx, cfg)
	accountStatuses := applyUpstreamWatchdogAccountEmailSettings(s.buildAccountStatuses(accounts), cfg)

	if cfg.Enabled {
		// 1. Evaluate real-traffic channels (platform + group)
		for _, ch := range trafficRows {
			if ch.TotalRequests < int64(cfg.MinSamples) {
				continue
			}
			targetName := fmt.Sprintf("%s / %s", ch.Platform, ch.GroupName)
			s.evaluateTarget(ctx, cfg, ch.TargetKey, targetName, ch.Platform, "traffic", ch.SuccessRate, ch.SuccessRequests, ch.TotalRequests, "", true)
		}
		// 2. Evaluate active probe rolling success rates per account
		for _, acc := range accountStatuses {
			if !acc.ProbeSupported || acc.ProbeTotalCount < cfg.MinSamples || acc.ProbeSuccessRate == nil {
				continue
			}
			targetKey := fmt.Sprintf("probe:%d", acc.AccountID)
			targetName := fmt.Sprintf("%s (%s)", acc.AccountName, acc.Platform)
			s.evaluateTarget(
				ctx,
				cfg,
				targetKey,
				targetName,
				acc.Platform,
				"probe",
				*acc.ProbeSuccessRate,
				int64(acc.ProbeSuccessCount),
				int64(acc.ProbeTotalCount),
				acc.LastError,
				acc.EmailNotificationsEnabled,
			)
		}
	}

	return s.GetStatus(ctx)
}

func (s *UpstreamWatchdogService) evaluateTarget(
	ctx context.Context,
	cfg UpstreamWatchdogConfig,
	targetKey, targetName, platform, source string,
	successRate float64,
	successCount, totalCount int64,
	detailErr string,
	emailEnabled bool,
) {
	now := s.now()
	cooldown := time.Duration(cfg.CooldownMinutes) * time.Minute
	breached := successRate < cfg.SuccessRateThreshold

	s.mu.Lock()
	st, ok := s.alertStates[targetKey]
	if !ok {
		st = &upstreamWatchdogAlertState{}
		s.alertStates[targetKey] = st
	}

	var eventType string
	if breached {
		inCooldown := !st.LastAlertAt.IsZero() && now.Sub(st.LastAlertAt) < cooldown
		if !st.Alerting || !inCooldown {
			st.Alerting = true
			st.LastAlertAt = now
			st.LastRate = successRate
			st.LastTargetStr = targetName
			eventType = "alert"
		}
	} else if st.Alerting {
		st.Alerting = false
		st.LastRate = successRate
		if cfg.NotifyOnRecovery {
			eventType = "recovery"
		}
	}
	s.mu.Unlock()

	if eventType == "" {
		return
	}

	subject, body, summary := buildWatchdogEmailContent(eventType, targetName, platform, source, successRate, cfg.SuccessRateThreshold, successCount, totalCount, detailErr, now)
	recipients := []string{}
	var sent bool
	var sendErr string
	if emailEnabled {
		recipients = s.resolveAlertRecipients(ctx, cfg)
		sent, sendErr = s.dispatchEmails(ctx, recipients, subject, body)
	} else {
		sendErr = "该上游账号已关闭单点探测邮件通知"
	}

	evt := UpstreamWatchdogAlertEvent{
		ID:           fmt.Sprintf("wd-%d-%d", now.UnixMilli(), len(targetKey)),
		TargetKey:    targetKey,
		TargetName:   targetName,
		Platform:     platform,
		Source:       source,
		EventType:    eventType,
		SuccessRate:  successRate,
		Threshold:    cfg.SuccessRateThreshold,
		SuccessCount: successCount,
		TotalCount:   totalCount,
		Message:      summary,
		Recipients:   recipients,
		EmailSent:    sent,
		EmailError:   sendErr,
		CreatedAt:    now,
	}
	s.appendEvent(ctx, evt)
}

// SendTestAlertEmail sends a test watchdog email to verify SMTP delivery.
func (s *UpstreamWatchdogService) SendTestAlertEmail(ctx context.Context, targetEmail string) (UpstreamWatchdogAlertEvent, error) {
	cfg := s.GetConfig(ctx)
	recipients := s.resolveAlertRecipients(ctx, cfg)
	if trimmed := strings.TrimSpace(targetEmail); trimmed != "" {
		if !strings.Contains(trimmed, "@") || strings.ContainsAny(trimmed, " \r\n\t,;") {
			return UpstreamWatchdogAlertEvent{}, infraerrors.BadRequest("INVALID_EMAIL", "invalid email address")
		}
		recipients = []string{trimmed}
	}
	if len(recipients) == 0 {
		return UpstreamWatchdogAlertEvent{}, infraerrors.BadRequest("NO_ALERT_RECIPIENTS", "请先填写告警收件邮箱或配置管理员邮箱")
	}

	now := s.now()
	subject, body, summary := buildWatchdogEmailContent("test", "上游看门狗测试渠道", "all", "test", 78.5, cfg.SuccessRateThreshold, 15, 20, "这是一封来自 Sub2API 上游看门狗的测试告警邮件，确认邮件通道工作正常。", now)
	sent, sendErr := s.dispatchEmails(ctx, recipients, subject, body)

	evt := UpstreamWatchdogAlertEvent{
		ID:           fmt.Sprintf("wd-test-%d", now.UnixMilli()),
		TargetKey:    "test",
		TargetName:   "测试告警邮件",
		Platform:     "all",
		Source:       "test",
		EventType:    "test",
		SuccessRate:  78.5,
		Threshold:    cfg.SuccessRateThreshold,
		SuccessCount: 15,
		TotalCount:   20,
		Message:      summary,
		Recipients:   recipients,
		EmailSent:    sent,
		EmailError:   sendErr,
		CreatedAt:    now,
	}
	s.appendEvent(ctx, evt)
	if !sent {
		return evt, infraerrors.ServiceUnavailable("WATCHDOG_EMAIL_FAILED", sendErr)
	}
	return evt, nil
}

func (s *UpstreamWatchdogService) dispatchEmails(ctx context.Context, recipients []string, subject, htmlBody string) (bool, string) {
	if len(recipients) == 0 {
		return false, "未配置告警收件人邮箱"
	}
	if s.emailService == nil {
		return false, "邮件服务未初始化"
	}
	if !s.isSMTPConfigured(ctx) {
		return false, "尚未在「系统设置 → 邮件配置」中配置 SMTP 服务器"
	}
	var errs []string
	sentCount := 0
	for _, to := range recipients {
		if err := s.emailService.SendEmail(ctx, to, subject, htmlBody); err != nil {
			slog.Warn("upstream_watchdog: send email failed", "to", to, "error", err)
			errs = append(errs, fmt.Sprintf("%s: %v", to, err))
		} else {
			sentCount++
		}
	}
	if sentCount == 0 {
		return false, strings.Join(errs, "; ")
	}
	if len(errs) > 0 {
		return true, "部分收件人发送失败: " + strings.Join(errs, "; ")
	}
	return true, ""
}

func buildWatchdogEmailContent(
	eventType, targetName, platform, source string,
	rate, threshold float64,
	successCount, totalCount int64,
	detailErr string,
	at time.Time,
) (subject, body, summary string) {
	sourceLabel := "真实请求流量"
	if source == "probe" {
		sourceLabel = "定时主动探活"
	} else if source == "test" {
		sourceLabel = "手动测试"
	}
	timeStr := at.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05 CST")

	var badgeColor, heading string
	switch eventType {
	case "recovery":
		badgeColor = "#059669"
		heading = "上游渠道成功率已恢复"
		subject = fmt.Sprintf("[Sub2API 上游看门狗恢复] %s 成功率已恢复至 %.1f%%", targetName, rate)
		summary = fmt.Sprintf("%s（%s）成功率恢复至 %.1f%%（≥ %.1f%%，%d/%d）", targetName, sourceLabel, rate, threshold, successCount, totalCount)
	case "test":
		badgeColor = "#2563eb"
		heading = "上游看门狗测试告警邮件"
		subject = fmt.Sprintf("[Sub2API 上游看门狗测试] 告警阈值 %.1f%% 邮件通道验证", threshold)
		summary = fmt.Sprintf("测试邮件：当前配置告警阈值为 %.1f%%", threshold)
	default:
		badgeColor = "#dc2626"
		heading = "上游渠道成功率低于告警阈值"
		subject = fmt.Sprintf("[Sub2API 上游看门狗告警] %s 成功率 %.1f%% 低于 %.1f%%", targetName, rate, threshold)
		summary = fmt.Sprintf("%s（%s）成功率跌至 %.1f%%（阈值 %.1f%%，成功 %d / 总计 %d）", targetName, sourceLabel, rate, threshold, successCount, totalCount)
	}

	detailBlock := ""
	if strings.TrimSpace(detailErr) != "" {
		detailBlock = fmt.Sprintf(`<tr><td style="padding:8px 12px;color:#64748b;border-bottom:1px solid #e2e8f0;">异常详情</td><td style="padding:8px 12px;color:#0f172a;border-bottom:1px solid #e2e8f0;">%s</td></tr>`, html.EscapeString(detailErr))
	}

	body = fmt.Sprintf(`<!DOCTYPE html>
<html><body style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;background:#f8fafc;padding:24px;color:#0f172a;">
  <div style="max-width:600px;margin:0 auto;background:#ffffff;border:1px solid #e2e8f0;border-radius:12px;overflow:hidden;">
    <div style="background:%s;color:#ffffff;padding:16px 20px;">
      <h2 style="margin:0;font-size:18px;">%s</h2>
      <p style="margin:4px 0 0;font-size:12px;opacity:0.9;">Sub2API 上游渠道看门狗 · %s</p>
    </div>
    <div style="padding:20px;">
      <table style="width:100%%;border-collapse:collapse;font-size:14px;">
        <tr><td style="padding:8px 12px;color:#64748b;border-bottom:1px solid #e2e8f0;width:130px;">上游目标</td><td style="padding:8px 12px;font-weight:600;border-bottom:1px solid #e2e8f0;">%s</td></tr>
        <tr><td style="padding:8px 12px;color:#64748b;border-bottom:1px solid #e2e8f0;">所属平台</td><td style="padding:8px 12px;border-bottom:1px solid #e2e8f0;">%s</td></tr>
        <tr><td style="padding:8px 12px;color:#64748b;border-bottom:1px solid #e2e8f0;">监测来源</td><td style="padding:8px 12px;border-bottom:1px solid #e2e8f0;">%s</td></tr>
        <tr><td style="padding:8px 12px;color:#64748b;border-bottom:1px solid #e2e8f0;">当前成功率</td><td style="padding:8px 12px;font-weight:700;color:%s;border-bottom:1px solid #e2e8f0;">%.1f%%（成功 %d / 总计 %d）</td></tr>
        <tr><td style="padding:8px 12px;color:#64748b;border-bottom:1px solid #e2e8f0;">告警阈值</td><td style="padding:8px 12px;border-bottom:1px solid #e2e8f0;">低于 %.1f%% 触发告警</td></tr>
        %s
      </table>
      <p style="margin:16px 0 0;font-size:12px;color:#64748b;">请登录 Sub2API 管理后台「渠道管理 → 渠道监控」查看上游探测详情并及时切换/排查异常上游。</p>
    </div>
  </div>
</body></html>`,
		badgeColor,
		html.EscapeString(heading),
		html.EscapeString(timeStr),
		html.EscapeString(targetName),
		html.EscapeString(platform),
		html.EscapeString(sourceLabel),
		badgeColor,
		rate, successCount, totalCount,
		threshold,
		detailBlock,
	)
	return subject, body, summary
}

func (s *UpstreamWatchdogService) buildAccountStatuses(accounts []Account) []UpstreamAccountProbeStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]UpstreamAccountProbeStatus, 0, len(accounts))
	for _, acc := range accounts {
		groups := make([]UpstreamProbeGroupRef, 0, len(acc.Groups))
		for _, g := range acc.Groups {
			if g != nil {
				groups = append(groups, UpstreamProbeGroupRef{ID: g.ID, Name: g.Name})
			}
		}
		item := UpstreamAccountProbeStatus{
			AccountID:      acc.ID,
			AccountName:    acc.Name,
			Platform:       acc.Platform,
			AccountType:    acc.Type,
			AccountStatus:  acc.Status,
			Schedulable:    acc.Schedulable,
			Groups:         groups,
			ProbeSupported: isAccountProbeSupported(&acc),
			ProbeStatus:    "untested",
			History:        []UpstreamProbePoint{},
		}
		if st, ok := s.probes[acc.ID]; ok && st != nil && len(st.History) > 0 {
			hist := make([]UpstreamProbePoint, len(st.History))
			copy(hist, st.History)
			item.History = hist
			item.RunwayCreditsRemaining = st.RunwayCreditsRemaining
			last := hist[len(hist)-1]
			checkedAt := last.CheckedAt
			item.LastCheckedAt = &checkedAt
			item.LastLatencyMs = last.LatencyMs
			item.LastStatusCode = last.StatusCode
			item.LastError = last.Error
			if last.OK {
				if last.Degraded {
					item.ProbeStatus = "degraded"
				} else {
					item.ProbeStatus = "ok"
				}
			} else {
				item.ProbeStatus = "error"
			}
			okCount := 0
			for _, pt := range hist {
				if pt.OK {
					okCount++
				}
			}
			item.ProbeSuccessCount = okCount
			item.ProbeTotalCount = len(hist)
			rate := math.Round(float64(okCount)/float64(len(hist))*1000) / 10
			item.ProbeSuccessRate = &rate
		}
		if ast, ok := s.alertStates[fmt.Sprintf("probe:%d", acc.ID)]; ok && ast != nil && ast.Alerting {
			item.Alerting = true
		}
		out = append(out, item)
	}
	return out
}

// GetStatus returns the full admin watchdog status, active probes, traffic health, and recent alert events.
func (s *UpstreamWatchdogService) GetStatus(ctx context.Context) (*UpstreamWatchdogStatusResponse, error) {
	s.ensureEventsLoaded(ctx)
	cfg := s.GetConfig(ctx)
	accounts, _, err := s.listAllAccounts(ctx)
	if err != nil {
		return nil, err
	}
	accountStatuses := applyUpstreamWatchdogAccountEmailSettings(s.buildAccountStatuses(accounts), cfg)
	trafficRows := s.fetchTrafficChannels(ctx, cfg)

	s.mu.RLock()
	eventsCopy := make([]UpstreamWatchdogAlertEvent, len(s.events))
	copy(eventsCopy, s.events)
	lastRun := s.lastRunAt
	lastProbe := s.lastProbeAt
	alertingCount := 0
	for _, st := range s.alertStates {
		if st != nil && st.Alerting {
			alertingCount++
		}
	}
	s.mu.RUnlock()

	return &UpstreamWatchdogStatusResponse{
		Config:          cfg,
		SMTPConfigured:  s.isSMTPConfigured(ctx),
		AdminEmails:     s.listAdminEmails(ctx),
		LastRunAt:       lastRun,
		LastProbeAt:     lastProbe,
		AlertingCount:   alertingCount,
		Accounts:        accountStatuses,
		TrafficChannels: trafficRows,
		Events:          eventsCopy,
	}, nil
}

// GetPublicGroupProbes builds the sanitized user-facing live probe summary grouped by channel group.
// Never exposes account names, upstream URLs, credentials, or raw error text.
func (s *UpstreamWatchdogService) GetPublicGroupProbes(ctx context.Context, allowedGroupIDs []int64, restrictGroups bool) ([]UpstreamPublicGroupProbe, error) {
	if restrictGroups && len(allowedGroupIDs) == 0 {
		return []UpstreamPublicGroupProbe{}, nil
	}
	accounts, _, err := s.listAllAccounts(ctx)
	if err != nil {
		return nil, err
	}
	allowedSet := make(map[int64]struct{}, len(allowedGroupIDs))
	for _, id := range allowedGroupIDs {
		allowedSet[id] = struct{}{}
	}

	statuses := s.buildAccountStatuses(accounts)
	type agg struct {
		groupID       int64
		groupName     string
		platform      string
		totalNodes    int
		onlineNodes   int
		degradedNodes int
		testedNodes   int
		latencySum    int64
		latencyCnt    int64
		okTotal       int
		probeTotal    int
		lastChecked   *time.Time
		history       []UpstreamPublicProbePoint
	}
	byGroup := make(map[int64]*agg)
	for _, st := range statuses {
		if st.AccountStatus != StatusActive {
			continue
		}
		for _, g := range st.Groups {
			if restrictGroups {
				if _, ok := allowedSet[g.ID]; !ok {
					continue
				}
			}
			a, exists := byGroup[g.ID]
			if !exists {
				a = &agg{
					groupID:   g.ID,
					groupName: g.Name,
					platform:  st.Platform,
				}
				byGroup[g.ID] = a
			}
			a.totalNodes++
			if st.ProbeStatus == "ok" || st.ProbeStatus == "degraded" {
				a.onlineNodes++
			}
			if st.ProbeStatus == "degraded" {
				a.degradedNodes++
			}
			if st.ProbeTotalCount > 0 {
				a.testedNodes++
				a.okTotal += st.ProbeSuccessCount
				a.probeTotal += st.ProbeTotalCount
				if st.LastLatencyMs > 0 {
					a.latencySum += st.LastLatencyMs
					a.latencyCnt++
				}
				if st.LastCheckedAt != nil && (a.lastChecked == nil || st.LastCheckedAt.After(*a.lastChecked)) {
					t := *st.LastCheckedAt
					a.lastChecked = &t
				}
				if len(st.History) > len(a.history) {
					pts := make([]UpstreamPublicProbePoint, 0, len(st.History))
					for _, pt := range st.History {
						pts = append(pts, UpstreamPublicProbePoint{
							CheckedAt: pt.CheckedAt,
							OK:        pt.OK,
							Degraded:  pt.Degraded,
							LatencyMs: pt.LatencyMs,
						})
					}
					a.history = pts
				}
			}
		}
	}

	out := make([]UpstreamPublicGroupProbe, 0, len(byGroup))
	for _, a := range byGroup {
		status := "unknown"
		var successRate *float64
		if a.probeTotal > 0 {
			r := math.Round(float64(a.okTotal)/float64(a.probeTotal)*1000) / 10
			successRate = &r
			switch {
			case a.onlineNodes == 0:
				status = "down"
			case a.degradedNodes > 0 || a.onlineNodes < a.testedNodes || r < DefaultUpstreamWatchdogThresholdPercent:
				status = "degraded"
			default:
				status = "operational"
			}
		}
		var avgLat int64
		if a.latencyCnt > 0 {
			avgLat = a.latencySum / a.latencyCnt
		}
		hist := a.history
		if hist == nil {
			hist = []UpstreamPublicProbePoint{}
		}
		out = append(out, UpstreamPublicGroupProbe{
			GroupID:       a.groupID,
			GroupName:     a.groupName,
			Platform:      a.platform,
			Status:        status,
			SuccessRate:   successRate,
			AvgLatencyMs:  avgLat,
			OnlineNodes:   a.onlineNodes,
			TotalNodes:    a.totalNodes,
			LastCheckedAt: a.lastChecked,
			History:       hist,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Platform != out[j].Platform {
			return out[i].Platform < out[j].Platform
		}
		return out[i].GroupID < out[j].GroupID
	})
	return out, nil
}
