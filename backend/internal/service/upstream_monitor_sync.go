package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyUpstreamMonitorSyncConfig = "upstream_monitor_sync_config"

	DefaultUpstreamMonitorBaseURL         = "https://mmcapi.cn"
	DefaultUpstreamMonitorSyncIntervalMin = 30
	DefaultUpstreamMonitorSyncOffsetMin   = 10
	DefaultUpstreamMonitorTimezone        = "Asia/Shanghai"

	upstreamMonitorCacheFileName  = "upstream-monitor-v4-cache.json"
	upstreamMonitorHTTPTimeout    = 30 * time.Second
	upstreamMonitorMaxBodyBytes   = 32 << 20 // 32 MiB ceiling for upstream matrix/pools
	upstreamMonitorStartupDelay   = 3 * time.Second
	upstreamMonitorUserAgent      = "Sub2API-UpstreamMonitorSync/1.0"
)

// UpstreamMonitorGroupOverride lets admins customize display name/subtitle or hide an upstream group.
type UpstreamMonitorGroupOverride struct {
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
	Hidden      bool   `json:"hidden,omitempty"`
}

// UpstreamMonitorSyncConfig persists admin settings for pulling an upstream Sub2API V4 monitor.
type UpstreamMonitorSyncConfig struct {
	Enabled                 bool                                    `json:"enabled"`
	UpstreamBaseURL         string                                  `json:"upstream_base_url"`
	BearerToken             string                                  `json:"bearer_token,omitempty"`
	UpstreamEmail           string                                  `json:"upstream_email,omitempty"`
	UpstreamPassword        string                                  `json:"upstream_password,omitempty"`
	SyncIntervalMinutes     int                                     `json:"sync_interval_minutes"`
	SyncOffsetMinutes       int                                     `json:"sync_offset_minutes"`
	Timezone                string                                  `json:"timezone"`
	ShowAccountPool         bool                                    `json:"show_account_pool"`
	HideUpstreamPricingText bool                                    `json:"hide_upstream_pricing_text"`
	GroupOverrides          map[string]UpstreamMonitorGroupOverride `json:"group_overrides,omitempty"`
}

// UpstreamMonitorSyncConfigInput is the admin PUT payload; empty secret fields keep existing stored values.
type UpstreamMonitorSyncConfigInput struct {
	Enabled                 bool                                    `json:"enabled"`
	UpstreamBaseURL         string                                  `json:"upstream_base_url"`
	BearerToken             string                                  `json:"bearer_token,omitempty"`
	ClearBearerToken        bool                                    `json:"clear_bearer_token,omitempty"`
	UpstreamEmail           string                                  `json:"upstream_email,omitempty"`
	UpstreamPassword        string                                  `json:"upstream_password,omitempty"`
	ClearPassword           bool                                    `json:"clear_password,omitempty"`
	SyncIntervalMinutes     int                                     `json:"sync_interval_minutes"`
	SyncOffsetMinutes       int                                     `json:"sync_offset_minutes"`
	Timezone                string                                  `json:"timezone"`
	ShowAccountPool         bool                                    `json:"show_account_pool"`
	HideUpstreamPricingText bool                                    `json:"hide_upstream_pricing_text"`
	GroupOverrides          map[string]UpstreamMonitorGroupOverride `json:"group_overrides,omitempty"`
}

// UpstreamMonitorSyncConfigView is the redacted config returned to admin UI (never leaks raw secrets).
type UpstreamMonitorSyncConfigView struct {
	Enabled                 bool                                    `json:"enabled"`
	UpstreamBaseURL         string                                  `json:"upstream_base_url"`
	HasBearerToken          bool                                    `json:"has_bearer_token"`
	BearerTokenPreview      string                                  `json:"bearer_token_preview,omitempty"`
	UpstreamEmail           string                                  `json:"upstream_email,omitempty"`
	HasPassword             bool                                    `json:"has_password"`
	SyncIntervalMinutes     int                                     `json:"sync_interval_minutes"`
	SyncOffsetMinutes       int                                     `json:"sync_offset_minutes"`
	Timezone                string                                  `json:"timezone"`
	ShowAccountPool         bool                                    `json:"show_account_pool"`
	HideUpstreamPricingText bool                                    `json:"hide_upstream_pricing_text"`
	GroupOverrides          map[string]UpstreamMonitorGroupOverride `json:"group_overrides,omitempty"`
}

// ChannelMonitorV4Coverage mirrors upstream Sub2API V4 coverage metadata.
type ChannelMonitorV4Coverage struct {
	RequestedStart string `json:"requested_start"`
	RequestedEnd   string `json:"requested_end"`
	DataThrough    string `json:"data_through"`
	BucketSeconds  int    `json:"bucket_seconds"`
}

type ChannelMonitorV4TTFT struct {
	P50Ms *float64 `json:"p50_ms"`
}

type ChannelMonitorV4Metrics struct {
	HasRequests bool                  `json:"has_requests"`
	SuccessRate *float64              `json:"success_rate,omitempty"`
	CacheRate   *float64              `json:"cache_rate,omitempty"`
	ErrorRate   *float64              `json:"error_rate,omitempty"`
	TTFT        *ChannelMonitorV4TTFT `json:"ttft,omitempty"`
}

type ChannelMonitorV4Health struct {
	TTFT      string `json:"ttft,omitempty"`
	Cache     string `json:"cache,omitempty"`
	ErrorRate string `json:"error_rate,omitempty"`
}

type ChannelMonitorV4Bucket struct {
	BucketStart string                  `json:"bucket_start"`
	Metrics     ChannelMonitorV4Metrics `json:"metrics"`
	Health      ChannelMonitorV4Health  `json:"health"`
}

type ChannelMonitorV4Artwork struct {
	ID          any    `json:"id,omitempty"`
	MonitorID   int64  `json:"monitor_id,omitempty"`
	GroupID     int64  `json:"group_id,omitempty"`
	Platform    string `json:"platform,omitempty"`
	Model       string `json:"model,omitempty"`
	ScheduledAt string `json:"scheduled_at,omitempty"`
	StartedAt   string `json:"started_at,omitempty"`
	DurationMs  int64  `json:"duration_ms,omitempty"`
	Status      string `json:"status,omitempty"`
	SVGContent  string `json:"svg_content,omitempty"`
}

type ChannelMonitorV4Item struct {
	MonitorID    int64                     `json:"monitor_id"`
	GroupID      int64                     `json:"group_id"`
	MonitorName  string                    `json:"monitor_name"`
	GroupName    string                    `json:"group_name"`
	Platform     string                    `json:"platform"`
	Models       []string                  `json:"models"`
	PrimaryModel string                    `json:"primary_model,omitempty"`
	Metrics      ChannelMonitorV4Metrics   `json:"metrics"`
	Buckets      []ChannelMonitorV4Bucket  `json:"buckets"`
	Artworks     []ChannelMonitorV4Artwork `json:"artworks,omitempty"`
	HasClaudePool bool                     `json:"has_claude_pool,omitempty"`
	HasGroupPool  bool                     `json:"has_group_pool,omitempty"`
}

type ChannelMonitorV4SyncMeta struct {
	Source             string `json:"source"` // "upstream_cache" | "local_fallback" | "unconfigured"
	SyncedAt           string `json:"synced_at,omitempty"`
	NextSyncAt         string `json:"next_sync_at,omitempty"`
	SyncIntervalMin    int    `json:"sync_interval_minutes"`
	SyncOffsetMin      int    `json:"sync_offset_minutes"`
	UpstreamConfigured bool   `json:"upstream_configured"`
	Stale              bool   `json:"stale"`
}

type ChannelMonitorV4MatrixResponse struct {
	Coverage ChannelMonitorV4Coverage `json:"coverage"`
	Items    []ChannelMonitorV4Item   `json:"items"`
	SyncMeta ChannelMonitorV4SyncMeta `json:"sync_meta"`
}

type ClaudeMonitorPoolColumns struct {
	Name     bool `json:"name"`
	Platform bool `json:"platform"`
	Status   bool `json:"status"`
	Usage    bool `json:"usage"`
}

type ClaudeMonitorPoolAccount struct {
	Plan      string  `json:"plan"`
	Status    string  `json:"status"`
	Scheduled bool    `json:"scheduled"`
	Priority  int     `json:"priority"`
	Five      float64 `json:"five"`
	FiveEnd   int64   `json:"five_end"`
	Seven     float64 `json:"seven"`
	SevenEnd  int64   `json:"seven_end"`
}

type ClaudeMonitorPoolResponse struct {
	Updated    int64                      `json:"updated"`
	SyncFailed bool                       `json:"sync_failed"`
	Columns    ClaudeMonitorPoolColumns   `json:"columns"`
	Accounts   []ClaudeMonitorPoolAccount `json:"accounts"`
}

type GroupAccountPoolColumns struct {
	Name     bool `json:"name"`
	Platform bool `json:"platform"`
	Status   bool `json:"status"`
	Usage    bool `json:"usage"`
	IQ       bool `json:"iq"`
	Source   bool `json:"source"`
}

type GroupAccountPoolWindow struct {
	Window      string  `json:"window"`
	UsedPercent float64 `json:"used_percent"`
	ResetAt     string  `json:"reset_at,omitempty"`
}

type GroupAccountPoolAccount struct {
	MaskedEmail string                   `json:"masked_email,omitempty"`
	Name        string                   `json:"name,omitempty"`
	Platform    string                   `json:"platform,omitempty"`
	Plan        string                   `json:"plan,omitempty"`
	Status      string                   `json:"status,omitempty"`
	IQAnswer    any                      `json:"iq_answer,omitempty"`
	Source      string                   `json:"source,omitempty"`
	Windows     []GroupAccountPoolWindow `json:"windows,omitempty"`
	Estimate    json.RawMessage          `json:"estimate,omitempty"`
}

type GroupAccountPoolResponse struct {
	Configured bool                      `json:"configured"`
	ServerTime string                    `json:"server_time,omitempty"`
	Columns    GroupAccountPoolColumns   `json:"columns"`
	Accounts   []GroupAccountPoolAccount `json:"accounts"`
}

type UpstreamMonitorSnapshot struct {
	SyncedAt           time.Time                           `json:"synced_at"`
	Matrix             ChannelMonitorV4MatrixResponse      `json:"matrix"`
	AccountPoolVisible bool                                `json:"account_pool_visible"`
	ClaudePool         *ClaudeMonitorPoolResponse          `json:"claude_pool,omitempty"`
	GroupPools         map[int64]*GroupAccountPoolResponse `json:"group_pools,omitempty"`
}

type UpstreamMonitorDetectedGroup struct {
	MonitorID   int64  `json:"monitor_id"`
	GroupID     int64  `json:"group_id"`
	MonitorName string `json:"monitor_name"`
	RawGroupName string `json:"raw_group_name"`
	Platform    string `json:"platform"`
	ArtworkCount int   `json:"artwork_count"`
	AccountCount int   `json:"account_count"`
}

type UpstreamMonitorSyncStatus struct {
	Enabled             bool                           `json:"enabled"`
	HasCredentials      bool                           `json:"has_credentials"`
	Syncing             bool                           `json:"syncing"`
	LastSyncAt          string                         `json:"last_sync_at,omitempty"`
	LastSuccessAt       string                         `json:"last_success_at,omitempty"`
	NextSyncAt          string                         `json:"next_sync_at,omitempty"`
	LastError           string                         `json:"last_error,omitempty"`
	ConsecutiveFailures int                            `json:"consecutive_failures"`
	GroupCount          int                            `json:"group_count"`
	ArtworkCount        int                            `json:"artwork_count"`
	ClaudePoolCount     int                            `json:"claude_pool_count"`
	GroupPoolCounts     map[int64]int                  `json:"group_pool_counts,omitempty"`
	DetectedGroups      []UpstreamMonitorDetectedGroup `json:"detected_groups,omitempty"`
	SyncScheduleSummary string                         `json:"sync_schedule_summary"`
}

func DefaultUpstreamMonitorSyncConfig() UpstreamMonitorSyncConfig {
	return UpstreamMonitorSyncConfig{
		Enabled:                 false,
		UpstreamBaseURL:         DefaultUpstreamMonitorBaseURL,
		SyncIntervalMinutes:     DefaultUpstreamMonitorSyncIntervalMin,
		SyncOffsetMinutes:       DefaultUpstreamMonitorSyncOffsetMin,
		Timezone:                DefaultUpstreamMonitorTimezone,
		ShowAccountPool:         true,
		HideUpstreamPricingText: true,
		GroupOverrides:          map[string]UpstreamMonitorGroupOverride{},
	}
}

func NormalizeUpstreamMonitorSyncConfig(in UpstreamMonitorSyncConfig) (UpstreamMonitorSyncConfig, error) {
	cfg := in
	cfg.UpstreamBaseURL = strings.TrimRight(strings.TrimSpace(cfg.UpstreamBaseURL), "/")
	if cfg.UpstreamBaseURL == "" {
		cfg.UpstreamBaseURL = DefaultUpstreamMonitorBaseURL
	}
	parsedURL, err := url.Parse(cfg.UpstreamBaseURL)
	if err != nil || parsedURL == nil || parsedURL.Host == "" || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") {
		return cfg, infraerrors.BadRequest("INVALID_UPSTREAM_MONITOR_CONFIG", "upstream_base_url must be a valid http(s) URL")
	}
	cfg.BearerToken = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(cfg.BearerToken), "Bearer "))
	cfg.UpstreamEmail = strings.TrimSpace(cfg.UpstreamEmail)
	cfg.UpstreamPassword = strings.TrimSpace(cfg.UpstreamPassword)

	switch cfg.SyncIntervalMinutes {
	case 15, 30, 60:
	case 0:
		cfg.SyncIntervalMinutes = DefaultUpstreamMonitorSyncIntervalMin
	default:
		return cfg, infraerrors.BadRequest("INVALID_UPSTREAM_MONITOR_CONFIG", "sync_interval_minutes must be 15, 30, or 60")
	}

	if cfg.SyncOffsetMinutes < 0 || cfg.SyncOffsetMinutes > 59 {
		return cfg, infraerrors.BadRequest("INVALID_UPSTREAM_MONITOR_CONFIG", "sync_offset_minutes must be between 0 and 59")
	}

	cfg.Timezone = strings.TrimSpace(cfg.Timezone)
	if cfg.Timezone == "" {
		cfg.Timezone = DefaultUpstreamMonitorTimezone
	}

	if len(cfg.GroupOverrides) > 0 {
		clean := make(map[string]UpstreamMonitorGroupOverride, len(cfg.GroupOverrides))
		for k, v := range cfg.GroupOverrides {
			key := strings.TrimSpace(k)
			if key == "" {
				continue
			}
			clean[key] = UpstreamMonitorGroupOverride{
				DisplayName: strings.TrimSpace(v.DisplayName),
				Description: strings.TrimSpace(v.Description),
				Hidden:      v.Hidden,
			}
		}
		cfg.GroupOverrides = clean
	} else {
		cfg.GroupOverrides = map[string]UpstreamMonitorGroupOverride{}
	}
	return cfg, nil
}

func (c UpstreamMonitorSyncConfig) HasCredentials() bool {
	return strings.TrimSpace(c.BearerToken) != "" ||
		(strings.TrimSpace(c.UpstreamEmail) != "" && strings.TrimSpace(c.UpstreamPassword) != "")
}

func maskMonitorSecretPreview(token string) string {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 12 {
		return trimmed[:min(4, len(trimmed))] + "..."
	}
	return trimmed[:8] + "..." + trimmed[len(trimmed)-4:]
}

func (c UpstreamMonitorSyncConfig) ToView() UpstreamMonitorSyncConfigView {
	return UpstreamMonitorSyncConfigView{
		Enabled:                 c.Enabled,
		UpstreamBaseURL:         c.UpstreamBaseURL,
		HasBearerToken:          strings.TrimSpace(c.BearerToken) != "",
		BearerTokenPreview:      maskMonitorSecretPreview(c.BearerToken),
		UpstreamEmail:           c.UpstreamEmail,
		HasPassword:             strings.TrimSpace(c.UpstreamPassword) != "",
		SyncIntervalMinutes:     c.SyncIntervalMinutes,
		SyncOffsetMinutes:       c.SyncOffsetMinutes,
		Timezone:                c.Timezone,
		ShowAccountPool:         c.ShowAccountPool,
		HideUpstreamPricingText: c.HideUpstreamPricingText,
		GroupOverrides:          c.GroupOverrides,
	}
}

// GetUpstreamMonitorSyncConfig loads the persisted config or returns safe defaults.
func (s *SettingService) GetUpstreamMonitorSyncConfig(ctx context.Context) UpstreamMonitorSyncConfig {
	def := DefaultUpstreamMonitorSyncConfig()
	if s == nil || s.settingRepo == nil {
		return def
	}
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayForwardingDBTimeout)
	defer cancel()
	raw, err := s.settingRepo.GetValue(dbCtx, SettingKeyUpstreamMonitorSyncConfig)
	if err != nil || strings.TrimSpace(raw) == "" {
		return def
	}
	var parsed UpstreamMonitorSyncConfig
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return def
	}
	norm, err := NormalizeUpstreamMonitorSyncConfig(parsed)
	if err != nil {
		return def
	}
	return norm
}

// SaveUpstreamMonitorSyncConfig persists a validated UpstreamMonitorSyncConfig.
func (s *SettingService) SaveUpstreamMonitorSyncConfig(ctx context.Context, cfg UpstreamMonitorSyncConfig) (UpstreamMonitorSyncConfig, error) {
	norm, err := NormalizeUpstreamMonitorSyncConfig(cfg)
	if err != nil {
		return norm, err
	}
	if s == nil || s.settingRepo == nil {
		return norm, nil
	}
	raw, err := json.Marshal(norm)
	if err != nil {
		return norm, fmt.Errorf("marshal upstream monitor sync config: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyUpstreamMonitorSyncConfig, string(raw)); err != nil {
		return norm, fmt.Errorf("save upstream monitor sync config: %w", err)
	}
	return norm, nil
}

// loadLocationWithFallback resolves an IANA timezone or defaults safely to UTC+8 when tzdata is absent.
func loadLocationWithFallback(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = DefaultUpstreamMonitorTimezone
	}
	if loc, err := time.LoadLocation(tz); err == nil && loc != nil {
		return loc
	}
	return time.FixedZone("UTC+8", 8*3600)
}

// AlignedSyncMinuteSlots returns sorted minute marks within [0, 60) matching intervalMin and offsetMin.
// For interval=30, offset=10 -> [10, 40] (10 minutes after upstream's :00 hourly Pelican benchmark, plus :40 half-hour refresh).
func AlignedSyncMinuteSlots(intervalMin, offsetMin int) []int {
	if intervalMin != 15 && intervalMin != 30 && intervalMin != 60 {
		intervalMin = DefaultUpstreamMonitorSyncIntervalMin
	}
	if offsetMin < 0 || offsetMin > 59 {
		offsetMin = DefaultUpstreamMonitorSyncOffsetMin
	}
	seen := make(map[int]struct{})
	slots := make([]int, 0, 60/intervalMin+1)
	for m := offsetMin % intervalMin; m < 60; m += intervalMin {
		if _, ok := seen[m]; !ok {
			seen[m] = struct{}{}
			slots = append(slots, m)
		}
	}
	sort.Ints(slots)
	return slots
}

// NextAlignedSyncTime computes the next clock-aligned sync instant strictly after now in loc.
func NextAlignedSyncTime(now time.Time, intervalMin, offsetMin int, loc *time.Location) time.Time {
	if loc == nil {
		loc = loadLocationWithFallback(DefaultUpstreamMonitorTimezone)
	}
	localNow := now.In(loc)
	hourStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), localNow.Hour(), 0, 0, 0, loc)
	slots := AlignedSyncMinuteSlots(intervalMin, offsetMin)
	for _, m := range slots {
		candidate := hourStart.Add(time.Duration(m) * time.Minute)
		if candidate.After(localNow) {
			return candidate
		}
	}
	return hourStart.Add(time.Hour + time.Duration(slots[0])*time.Minute)
}

// FormatSyncScheduleSummary builds a concise human-readable description of the sync minute marks.
func FormatSyncScheduleSummary(intervalMin, offsetMin int) string {
	slots := AlignedSyncMinuteSlots(intervalMin, offsetMin)
	parts := make([]string, 0, len(slots))
	for _, m := range slots {
		parts = append(parts, fmt.Sprintf(":%02d", m))
	}
	return fmt.Sprintf("每小时 %s 自动同步（与上游整点测试相差 %d 分钟）", strings.Join(parts, " / "), offsetMin)
}

// UpstreamMonitorSyncService pulls and caches an upstream Sub2API V4 monitor on a clock-aligned schedule.
type UpstreamMonitorSyncService struct {
	settingService *SettingService
	monitorV2Svc   *ChannelMonitorV2Service
	httpClient     *http.Client
	dataDir        string
	nowFunc        func() time.Time

	mu                  sync.RWMutex
	snapshot            *UpstreamMonitorSnapshot
	syncing             bool
	lastSyncAt          time.Time
	lastSuccessAt       time.Time
	lastError           string
	consecutiveFailures int

	syncMu       sync.Mutex
	startOnce    sync.Once
	stopCh       chan struct{}
	rescheduleCh chan struct{}
}

func NewUpstreamMonitorSyncService(
	settingService *SettingService,
	monitorV2Svc *ChannelMonitorV2Service,
	dataDir string,
) *UpstreamMonitorSyncService {
	svc := &UpstreamMonitorSyncService{
		settingService: settingService,
		monitorV2Svc:   monitorV2Svc,
		httpClient: &http.Client{
			Timeout: upstreamMonitorHTTPTimeout,
		},
		dataDir:      strings.TrimSpace(dataDir),
		nowFunc:      time.Now,
		stopCh:       make(chan struct{}),
		rescheduleCh: make(chan struct{}, 1),
	}
	svc.loadCacheFromDisk()
	return svc
}

func (s *UpstreamMonitorSyncService) SetHTTPClientForTest(client *http.Client) {
	if s != nil && client != nil {
		s.httpClient = client
	}
}

func (s *UpstreamMonitorSyncService) SetNowFuncForTest(fn func() time.Time) {
	if s != nil && fn != nil {
		s.nowFunc = fn
	}
}

func (s *UpstreamMonitorSyncService) cacheFilePath() string {
	dir := strings.TrimSpace(s.dataDir)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("DATA_DIR"))
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, upstreamMonitorCacheFileName)
}

func (s *UpstreamMonitorSyncService) loadCacheFromDisk() {
	path := s.cacheFilePath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return
	}
	var snap UpstreamMonitorSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		slog.Warn("upstream_monitor_sync: ignore corrupt cache file", "path", path, "error", err)
		return
	}
	if snap.GroupPools == nil {
		snap.GroupPools = map[int64]*GroupAccountPoolResponse{}
	}
	s.mu.Lock()
	s.snapshot = &snap
	if !snap.SyncedAt.IsZero() {
		s.lastSyncAt = snap.SyncedAt
		s.lastSuccessAt = snap.SyncedAt
	}
	s.mu.Unlock()
}

func (s *UpstreamMonitorSyncService) persistCacheToDisk(snap *UpstreamMonitorSnapshot) {
	path := s.cacheFilePath()
	if path == "" || snap == nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		slog.Warn("upstream_monitor_sync: create cache dir failed", "error", err)
		return
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		slog.Warn("upstream_monitor_sync: marshal cache failed", "error", err)
		return
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o600); err != nil {
		slog.Warn("upstream_monitor_sync: write temp cache failed", "error", err)
		return
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		slog.Warn("upstream_monitor_sync: rename cache failed", "error", err)
	}
}

// Start launches the clock-aligned background sync loop (idempotent).
func (s *UpstreamMonitorSyncService) Start() {
	if s == nil {
		return
	}
	s.startOnce.Do(func() {
		go s.runLoop()
	})
}

// Stop terminates the background sync loop.
func (s *UpstreamMonitorSyncService) Stop() {
	if s == nil {
		return
	}
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

func (s *UpstreamMonitorSyncService) notifyReschedule() {
	select {
	case s.rescheduleCh <- struct{}{}:
	default:
	}
}

func (s *UpstreamMonitorSyncService) runLoop() {
	// Initial warm sync shortly after startup if enabled & cache is missing/stale.
	startupTimer := time.NewTimer(upstreamMonitorStartupDelay)
	select {
	case <-s.stopCh:
		startupTimer.Stop()
		return
	case <-startupTimer.C:
		s.maybeStartupSync()
	}

	for {
		cfg := s.GetConfig(context.Background())
		loc := loadLocationWithFallback(cfg.Timezone)
		now := s.nowFunc()
		nextAt := NextAlignedSyncTime(now, cfg.SyncIntervalMinutes, cfg.SyncOffsetMinutes, loc)
		waitDur := nextAt.Sub(now)
		if waitDur < time.Second {
			waitDur = time.Second
		}
		timer := time.NewTimer(waitDur)
		select {
		case <-s.stopCh:
			timer.Stop()
			return
		case <-s.rescheduleCh:
			timer.Stop()
			continue
		case <-timer.C:
			curCfg := s.GetConfig(context.Background())
			if curCfg.Enabled && curCfg.HasCredentials() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				if _, err := s.SyncNow(ctx); err != nil {
					slog.Warn("upstream_monitor_sync: scheduled sync failed", "error", err)
				}
				cancel()
			}
		}
	}
}

func (s *UpstreamMonitorSyncService) maybeStartupSync() {
	cfg := s.GetConfig(context.Background())
	if !cfg.Enabled || !cfg.HasCredentials() {
		return
	}
	s.mu.RLock()
	hasFreshCache := s.snapshot != nil && s.nowFunc().Sub(s.snapshot.SyncedAt) < time.Duration(cfg.SyncIntervalMinutes)*time.Minute
	s.mu.RUnlock()
	if hasFreshCache {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := s.SyncNow(ctx); err != nil {
		slog.Warn("upstream_monitor_sync: initial startup sync failed", "error", err)
	}
}

func (s *UpstreamMonitorSyncService) GetConfig(ctx context.Context) UpstreamMonitorSyncConfig {
	if s == nil || s.settingService == nil {
		return DefaultUpstreamMonitorSyncConfig()
	}
	return s.settingService.GetUpstreamMonitorSyncConfig(ctx)
}

func (s *UpstreamMonitorSyncService) GetConfigView(ctx context.Context) UpstreamMonitorSyncConfigView {
	return s.GetConfig(ctx).ToView()
}

func (s *UpstreamMonitorSyncService) UpdateConfig(ctx context.Context, input UpstreamMonitorSyncConfigInput) (UpstreamMonitorSyncConfigView, error) {
	existing := s.GetConfig(ctx)
	next := UpstreamMonitorSyncConfig{
		Enabled:                 input.Enabled,
		UpstreamBaseURL:         input.UpstreamBaseURL,
		BearerToken:             existing.BearerToken,
		UpstreamEmail:           input.UpstreamEmail,
		UpstreamPassword:        existing.UpstreamPassword,
		SyncIntervalMinutes:     input.SyncIntervalMinutes,
		SyncOffsetMinutes:       input.SyncOffsetMinutes,
		Timezone:                input.Timezone,
		ShowAccountPool:         input.ShowAccountPool,
		HideUpstreamPricingText: input.HideUpstreamPricingText,
		GroupOverrides:          input.GroupOverrides,
	}
	if input.ClearBearerToken {
		next.BearerToken = ""
	} else if trimmed := strings.TrimSpace(input.BearerToken); trimmed != "" {
		next.BearerToken = trimmed
	}
	if input.ClearPassword {
		next.UpstreamPassword = ""
	} else if trimmed := strings.TrimSpace(input.UpstreamPassword); trimmed != "" {
		next.UpstreamPassword = trimmed
	}
	saved, err := s.settingService.SaveUpstreamMonitorSyncConfig(ctx, next)
	if err != nil {
		return UpstreamMonitorSyncConfigView{}, err
	}
	s.notifyReschedule()
	return saved.ToView(), nil
}

func (s *UpstreamMonitorSyncService) GetStatus(ctx context.Context) UpstreamMonitorSyncStatus {
	cfg := s.GetConfig(ctx)
	loc := loadLocationWithFallback(cfg.Timezone)
	nextAt := NextAlignedSyncTime(s.nowFunc(), cfg.SyncIntervalMinutes, cfg.SyncOffsetMinutes, loc)

	s.mu.RLock()
	defer s.mu.RUnlock()

	st := UpstreamMonitorSyncStatus{
		Enabled:             cfg.Enabled,
		HasCredentials:      cfg.HasCredentials(),
		Syncing:             s.syncing,
		LastError:           s.lastError,
		ConsecutiveFailures: s.consecutiveFailures,
		SyncScheduleSummary: FormatSyncScheduleSummary(cfg.SyncIntervalMinutes, cfg.SyncOffsetMinutes),
	}
	if cfg.Enabled {
		st.NextSyncAt = nextAt.UTC().Format(time.RFC3339)
	}
	if !s.lastSyncAt.IsZero() {
		st.LastSyncAt = s.lastSyncAt.UTC().Format(time.RFC3339)
	}
	if !s.lastSuccessAt.IsZero() {
		st.LastSuccessAt = s.lastSuccessAt.UTC().Format(time.RFC3339)
	}
	if s.snapshot != nil {
		st.GroupCount = len(s.snapshot.Matrix.Items)
		if s.snapshot.ClaudePool != nil {
			st.ClaudePoolCount = len(s.snapshot.ClaudePool.Accounts)
		}
		if len(s.snapshot.GroupPools) > 0 {
			st.GroupPoolCounts = make(map[int64]int, len(s.snapshot.GroupPools))
			for gid, pool := range s.snapshot.GroupPools {
				if pool != nil && pool.Configured {
					st.GroupPoolCounts[gid] = len(pool.Accounts)
				}
			}
		}
		st.DetectedGroups = make([]UpstreamMonitorDetectedGroup, 0, len(s.snapshot.Matrix.Items))
		for _, item := range s.snapshot.Matrix.Items {
			st.ArtworkCount += len(item.Artworks)
			accCount := 0
			if isClaudeMonitorPoolItem(item) && s.snapshot.ClaudePool != nil {
				accCount = len(s.snapshot.ClaudePool.Accounts)
			} else if pool := s.snapshot.GroupPools[item.GroupID]; pool != nil && pool.Configured {
				accCount = len(pool.Accounts)
			}
			st.DetectedGroups = append(st.DetectedGroups, UpstreamMonitorDetectedGroup{
				MonitorID:    item.MonitorID,
				GroupID:      item.GroupID,
				MonitorName:  item.MonitorName,
				RawGroupName: item.GroupName,
				Platform:     item.Platform,
				ArtworkCount: len(item.Artworks),
				AccountCount: accCount,
			})
		}
	}
	return st
}

var errUpstreamMonitorUnauthorized = errors.New("upstream monitor returned 401 unauthorized")

// SyncNow fetches matrix, access, claude-pool and group pools from the configured upstream and caches them atomically.
func (s *UpstreamMonitorSyncService) SyncNow(ctx context.Context) (UpstreamMonitorSyncStatus, error) {
	if s == nil {
		return UpstreamMonitorSyncStatus{}, infraerrors.InternalServer("UPSTREAM_MONITOR_UNAVAILABLE", "upstream monitor sync service unavailable")
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	cfg := s.GetConfig(ctx)
	if !cfg.HasCredentials() {
		return s.GetStatus(ctx), infraerrors.BadRequest("UPSTREAM_MONITOR_CREDENTIALS_REQUIRED", "请先配置上游 Bearer Token 或上游登录账号密码")
	}

	s.mu.Lock()
	s.syncing = true
	s.lastSyncAt = s.nowFunc().UTC()
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.syncing = false
		s.mu.Unlock()
	}()

	token := strings.TrimSpace(cfg.BearerToken)
	if token == "" && cfg.UpstreamEmail != "" && cfg.UpstreamPassword != "" {
		loggedInToken, loginErr := s.loginUpstream(ctx, cfg.UpstreamBaseURL, cfg.UpstreamEmail, cfg.UpstreamPassword)
		if loginErr != nil {
			s.recordSyncFailure(loginErr)
			return s.GetStatus(ctx), loginErr
		}
		token = loggedInToken
		s.persistRefreshedToken(ctx, cfg, token)
	}

	snap, err := s.fetchFullSnapshot(ctx, cfg, token)
	if errors.Is(err, errUpstreamMonitorUnauthorized) && cfg.UpstreamEmail != "" && cfg.UpstreamPassword != "" {
		// Automatically re-authenticate once on expired JWT.
		loggedInToken, loginErr := s.loginUpstream(ctx, cfg.UpstreamBaseURL, cfg.UpstreamEmail, cfg.UpstreamPassword)
		if loginErr == nil && loggedInToken != "" {
			token = loggedInToken
			s.persistRefreshedToken(ctx, cfg, token)
			snap, err = s.fetchFullSnapshot(ctx, cfg, token)
		} else if loginErr != nil {
			err = fmt.Errorf("上游 Token 已失效，自动重登也失败: %w", loginErr)
		}
	}
	if err != nil {
		s.recordSyncFailure(err)
		return s.GetStatus(ctx), err
	}

	snap.SyncedAt = s.nowFunc().UTC()
	s.mu.Lock()
	s.snapshot = snap
	s.lastSuccessAt = snap.SyncedAt
	s.lastError = ""
	s.consecutiveFailures = 0
	s.mu.Unlock()

	s.persistCacheToDisk(snap)
	return s.GetStatus(ctx), nil
}

func (s *UpstreamMonitorSyncService) recordSyncFailure(err error) {
	s.mu.Lock()
	s.lastError = err.Error()
	s.consecutiveFailures++
	s.mu.Unlock()
}

func (s *UpstreamMonitorSyncService) persistRefreshedToken(ctx context.Context, cfg UpstreamMonitorSyncConfig, newToken string) {
	if s.settingService == nil || strings.TrimSpace(newToken) == "" {
		return
	}
	cfg.BearerToken = strings.TrimSpace(newToken)
	if _, err := s.settingService.SaveUpstreamMonitorSyncConfig(ctx, cfg); err != nil {
		slog.Warn("upstream_monitor_sync: persist refreshed token failed", "error", err)
	}
}

func (s *UpstreamMonitorSyncService) loginUpstream(ctx context.Context, baseURL, email, password string) (string, error) {
	payload, _ := json.Marshal(map[string]string{
		"email":    email,
		"password": password,
	})
	endpoint := strings.TrimRight(baseURL, "/") + "/api/v1/auth/login"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", upstreamMonitorUserAgent)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求上游登录接口失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("读取上游登录响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("上游登录失败 (HTTP %d): %s", resp.StatusCode, truncateMonitorErrBody(body))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		Token       string `json:"token"`
		Data        struct {
			AccessToken string `json:"access_token"`
			Token       string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("解析上游登录响应失败: %w", err)
	}
	for _, candidate := range []string{parsed.Data.AccessToken, parsed.Data.Token, parsed.AccessToken, parsed.Token} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed, nil
		}
	}
	return "", fmt.Errorf("上游登录成功但响应未包含 access_token（如上游开启了人机验证，请改为直接粘贴上游 Bearer Token）")
}

func (s *UpstreamMonitorSyncService) fetchUpstreamJSON(ctx context.Context, targetURL, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", upstreamMonitorUserAgent)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求上游监控接口失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, upstreamMonitorMaxBodyBytes))
	if err != nil {
		return fmt.Errorf("读取上游监控响应失败: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return errUpstreamMonitorUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("上游接口返回 HTTP %d: %s", resp.StatusCode, truncateMonitorErrBody(body))
	}

	// Sub2API standard envelope: {"code": 0, "message": "success", "data": ...}
	var envelope struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && len(bytes.TrimSpace(envelope.Data)) > 0 {
		if envelope.Code != 0 {
			return fmt.Errorf("上游接口返回业务错误 code=%d: %s", envelope.Code, strings.TrimSpace(envelope.Message))
		}
		if err := json.Unmarshal(envelope.Data, out); err != nil {
			return fmt.Errorf("解析上游 data 字段失败: %w", err)
		}
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("解析上游 JSON 响应失败: %w", err)
	}
	return nil
}

func (s *UpstreamMonitorSyncService) fetchFullSnapshot(ctx context.Context, cfg UpstreamMonitorSyncConfig, token string) (*UpstreamMonitorSnapshot, error) {
	base := strings.TrimRight(cfg.UpstreamBaseURL, "/")
	tzParam := url.QueryEscape(cfg.Timezone)

	var matrix ChannelMonitorV4MatrixResponse
	matrixURL := fmt.Sprintf("%s/api/v1/channel-monitor-v4/matrix?timezone=%s", base, tzParam)
	if err := s.fetchUpstreamJSON(ctx, matrixURL, token, &matrix); err != nil {
		return nil, err
	}
	for i := range matrix.Items {
		for j := range matrix.Items[i].Artworks {
			matrix.Items[i].Artworks[j].SVGContent = sanitizeMonitorSVG(matrix.Items[i].Artworks[j].SVGContent)
		}
	}

	snap := &UpstreamMonitorSnapshot{
		Matrix:             matrix,
		AccountPoolVisible: false,
		GroupPools:         make(map[int64]*GroupAccountPoolResponse),
	}

	// Fetch account-pool visibility (non-fatal if upstream hides pool).
	var access struct {
		Visible bool `json:"visible"`
	}
	accessURL := fmt.Sprintf("%s/api/v1/account-pool/access?timezone=%s", base, tzParam)
	if err := s.fetchUpstreamJSON(ctx, accessURL, token, &access); err == nil {
		snap.AccountPoolVisible = access.Visible
	} else if errors.Is(err, errUpstreamMonitorUnauthorized) {
		return nil, err
	}

	if snap.AccountPoolVisible {
		fetchedClaude := false
		for _, item := range matrix.Items {
			if !fetchedClaude && isClaudeMonitorPoolItem(item) {
				var claudePool ClaudeMonitorPoolResponse
				claudeURL := fmt.Sprintf("%s/api/v1/channel-monitor-v4/claude-pool?timezone=%s", base, tzParam)
				if err := s.fetchUpstreamJSON(ctx, claudeURL, token, &claudePool); err == nil {
					snap.ClaudePool = &claudePool
					fetchedClaude = true
				} else if errors.Is(err, errUpstreamMonitorUnauthorized) {
					return nil, err
				}
			}
			if item.GroupID > 0 {
				if _, already := snap.GroupPools[item.GroupID]; !already {
					var groupPool GroupAccountPoolResponse
					groupURL := fmt.Sprintf("%s/api/v1/account-pool/groups/%d?version=4&timezone=%s", base, item.GroupID, tzParam)
					if err := s.fetchUpstreamJSON(ctx, groupURL, token, &groupPool); err == nil {
						snap.GroupPools[item.GroupID] = &groupPool
					} else if errors.Is(err, errUpstreamMonitorUnauthorized) {
						return nil, err
					}
				}
			}
		}
	}

	return snap, nil
}

func isClaudeMonitorPoolItem(item ChannelMonitorV4Item) bool {
	return strings.EqualFold(strings.TrimSpace(item.Platform), "anthropic") &&
		strings.EqualFold(strings.TrimSpace(item.MonitorName), "claude")
}

// HasActiveUpstreamCache reports whether enabled upstream sync currently holds a non-empty cached snapshot.
func (s *UpstreamMonitorSyncService) HasActiveUpstreamCache(ctx context.Context) bool {
	if s == nil {
		return false
	}
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot != nil && len(s.snapshot.Matrix.Items) > 0
}

// GetViewerMatrix returns the sanitized V4 matrix for users/admins from cache, falling back to local V2 traffic if unconfigured.
func (s *UpstreamMonitorSyncService) GetViewerMatrix(ctx context.Context, filter ChannelMonitorV2Filter, admin bool) (*ChannelMonitorV4MatrixResponse, error) {
	cfg := s.GetConfig(ctx)
	loc := loadLocationWithFallback(cfg.Timezone)
	nextAt := NextAlignedSyncTime(s.nowFunc(), cfg.SyncIntervalMinutes, cfg.SyncOffsetMinutes, loc)

	s.mu.RLock()
	snap := s.snapshot
	s.mu.RUnlock()

	if cfg.Enabled && snap != nil && len(snap.Matrix.Items) > 0 {
		out := s.projectSnapshotMatrix(snap, cfg, nextAt)
		return &out, nil
	}

	// Fallback: build a clean 48-hour V4 matrix from our local ChannelMonitorV2Service if available.
	if s.monitorV2Svc != nil {
		if localResp, ok := s.buildLocalFallbackMatrix(ctx, filter, admin, cfg, nextAt); ok {
			return localResp, nil
		}
	}

	nowUTC := s.nowFunc().UTC()
	endHour := nowUTC.Truncate(time.Hour).Add(time.Hour)
	startHour := endHour.Add(-48 * time.Hour)
	return &ChannelMonitorV4MatrixResponse{
		Coverage: ChannelMonitorV4Coverage{
			RequestedStart: startHour.Format(time.RFC3339),
			RequestedEnd:   endHour.Format(time.RFC3339),
			DataThrough:    nowUTC.Format(time.RFC3339),
			BucketSeconds:  3600,
		},
		Items: []ChannelMonitorV4Item{},
		SyncMeta: ChannelMonitorV4SyncMeta{
			Source:             "unconfigured",
			SyncIntervalMin:    cfg.SyncIntervalMinutes,
			SyncOffsetMin:      cfg.SyncOffsetMinutes,
			UpstreamConfigured: cfg.Enabled && cfg.HasCredentials(),
		},
	}, nil
}

func (s *UpstreamMonitorSyncService) projectSnapshotMatrix(
	snap *UpstreamMonitorSnapshot,
	cfg UpstreamMonitorSyncConfig,
	nextAt time.Time,
) ChannelMonitorV4MatrixResponse {
	items := make([]ChannelMonitorV4Item, 0, len(snap.Matrix.Items))
	for _, rawItem := range snap.Matrix.Items {
		override, hasOverride := lookupMonitorGroupOverride(cfg.GroupOverrides, rawItem.MonitorName)
		if hasOverride && override.Hidden {
			continue
		}
		item := rawItem
		if hasOverride && override.DisplayName != "" {
			item.MonitorName = override.DisplayName
		}
		if hasOverride && override.Description != "" {
			item.GroupName = override.Description
		} else if cfg.HideUpstreamPricingText {
			item.GroupName = sanitizeUpstreamGroupDescription(item.Platform, item.GroupName)
		}
		item.HasClaudePool = cfg.ShowAccountPool && snap.AccountPoolVisible && isClaudeMonitorPoolItem(rawItem) && snap.ClaudePool != nil && len(snap.ClaudePool.Accounts) > 0
		if pool := snap.GroupPools[rawItem.GroupID]; cfg.ShowAccountPool && snap.AccountPoolVisible && pool != nil && pool.Configured && len(pool.Accounts) > 0 {
			item.HasGroupPool = true
		}
		items = append(items, item)
	}

	staleThreshold := time.Duration(cfg.SyncIntervalMinutes*2+15) * time.Minute
	stale := !snap.SyncedAt.IsZero() && s.nowFunc().Sub(snap.SyncedAt) > staleThreshold

	return ChannelMonitorV4MatrixResponse{
		Coverage: snap.Matrix.Coverage,
		Items:    items,
		SyncMeta: ChannelMonitorV4SyncMeta{
			Source:             "upstream_cache",
			SyncedAt:           snap.SyncedAt.UTC().Format(time.RFC3339),
			NextSyncAt:         nextAt.UTC().Format(time.RFC3339),
			SyncIntervalMin:    cfg.SyncIntervalMinutes,
			SyncOffsetMin:      cfg.SyncOffsetMinutes,
			UpstreamConfigured: cfg.Enabled && cfg.HasCredentials(),
			Stale:              stale,
		},
	}
}

func (s *UpstreamMonitorSyncService) buildLocalFallbackMatrix(
	ctx context.Context,
	filter ChannelMonitorV2Filter,
	admin bool,
	cfg UpstreamMonitorSyncConfig,
	nextAt time.Time,
) (*ChannelMonitorV4MatrixResponse, bool) {
	nowUTC := s.nowFunc().UTC()
	endHour := nowUTC.Truncate(time.Hour).Add(time.Hour)
	startHour := endHour.Add(-48 * time.Hour)

	v2Filter := filter
	v2Filter.Range = "24h"
	// Use 24h range to pull hourly buckets cleanly from ChannelMonitorV2.
	v2Matrix, err := s.monitorV2Svc.Matrix(ctx, v2Filter, ChannelMonitorV2GroupByPlatformGroup, admin)
	if err != nil || v2Matrix == nil {
		return nil, false
	}

	items := make([]ChannelMonitorV4Item, 0, len(v2Matrix.Items))
	for idx, row := range v2Matrix.Items {
		name := strings.TrimSpace(row.GroupName)
		if name == "" {
			name = strings.TrimSpace(row.Platform)
		}
		if name == "" {
			continue
		}
		var groupID int64
		if row.GroupID != nil {
			groupID = *row.GroupID
		}
		successRate := 1.0 - row.Metrics.ErrorRate
		hasReq := row.Metrics.RequestCount > 0 || row.Metrics.SuccessRequests > 0 || row.Metrics.ErrorRequests > 0
		if !hasReq && string(row.Health.Overall) != "unknown" && string(row.Health.Overall) != "" {
			hasReq = true
		}
		buckets := make([]ChannelMonitorV4Bucket, 0, len(row.Buckets))
		for _, b := range row.Buckets {
			bHasReq := b.Metrics.RequestCount > 0 || (string(b.Health.Overall) != "unknown" && string(b.Health.Overall) != "")
			bSuccess := 1.0 - b.Metrics.ErrorRate
			bErr := b.Metrics.ErrorRate
			bCache := b.Metrics.CacheRate
			var ttft *ChannelMonitorV4TTFT
			if b.Metrics.TTFT.P50Ms != nil {
				v := float64(*b.Metrics.TTFT.P50Ms)
				ttft = &ChannelMonitorV4TTFT{P50Ms: &v}
			}
			buckets = append(buckets, ChannelMonitorV4Bucket{
				BucketStart: b.BucketStart.UTC().Format(time.RFC3339),
				Metrics: ChannelMonitorV4Metrics{
					HasRequests: bHasReq,
					SuccessRate: floatPtrIf(bHasReq, bSuccess),
					CacheRate:   floatPtrIf(bHasReq, bCache),
					ErrorRate:   floatPtrIf(bHasReq, bErr),
					TTFT:        ttft,
				},
				Health: ChannelMonitorV4Health{
					TTFT:      string(b.Health.TTFT),
					Cache:     string(b.Health.Cache),
					ErrorRate: string(b.Health.ErrorRate),
				},
			})
		}
		items = append(items, ChannelMonitorV4Item{
			MonitorID:   int64(idx + 1),
			GroupID:     groupID,
			MonitorName: name,
			GroupName:   neutralPlatformDescription(row.Platform),
			Platform:    row.Platform,
			Models:      []string{},
			Metrics: ChannelMonitorV4Metrics{
				HasRequests: hasReq,
				SuccessRate: floatPtrIf(hasReq, successRate),
			},
			Buckets: buckets,
		})
	}

	dataThrough := v2Matrix.Coverage.DataThrough
	if dataThrough.IsZero() {
		dataThrough = nowUTC
	}
	nextSyncStr := ""
	if cfg.Enabled {
		nextSyncStr = nextAt.UTC().Format(time.RFC3339)
	}
	return &ChannelMonitorV4MatrixResponse{
		Coverage: ChannelMonitorV4Coverage{
			RequestedStart: startHour.Format(time.RFC3339),
			RequestedEnd:   endHour.Format(time.RFC3339),
			DataThrough:    dataThrough.UTC().Format(time.RFC3339),
			BucketSeconds:  3600,
		},
		Items: items,
		SyncMeta: ChannelMonitorV4SyncMeta{
			Source:             "local_fallback",
			NextSyncAt:         nextSyncStr,
			SyncIntervalMin:    cfg.SyncIntervalMinutes,
			SyncOffsetMin:      cfg.SyncOffsetMinutes,
			UpstreamConfigured: cfg.Enabled && cfg.HasCredentials(),
		},
	}, true
}

func (s *UpstreamMonitorSyncService) GetAccountPoolVisible(ctx context.Context) bool {
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled || !cfg.ShowAccountPool {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot != nil && s.snapshot.AccountPoolVisible
}

func (s *UpstreamMonitorSyncService) GetClaudePool(ctx context.Context) *ClaudeMonitorPoolResponse {
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled || !cfg.ShowAccountPool {
		return &ClaudeMonitorPoolResponse{
			Columns:  ClaudeMonitorPoolColumns{Name: true, Platform: true, Status: true, Usage: true},
			Accounts: []ClaudeMonitorPoolAccount{},
		}
	}
	s.mu.RLock()
	snap := s.snapshot
	s.mu.RUnlock()
	if snap == nil || snap.ClaudePool == nil {
		return &ClaudeMonitorPoolResponse{
			Columns:  ClaudeMonitorPoolColumns{Name: true, Platform: true, Status: true, Usage: true},
			Accounts: []ClaudeMonitorPoolAccount{},
		}
	}
	return snap.ClaudePool
}

func (s *UpstreamMonitorSyncService) GetGroupPool(ctx context.Context, groupID int64) *GroupAccountPoolResponse {
	cfg := s.GetConfig(ctx)
	if !cfg.Enabled || !cfg.ShowAccountPool || groupID <= 0 {
		return &GroupAccountPoolResponse{
			Configured: false,
			Accounts:   []GroupAccountPoolAccount{},
		}
	}
	s.mu.RLock()
	snap := s.snapshot
	s.mu.RUnlock()
	if snap == nil || snap.GroupPools == nil {
		return &GroupAccountPoolResponse{
			Configured: false,
			Accounts:   []GroupAccountPoolAccount{},
		}
	}
	if pool := snap.GroupPools[groupID]; pool != nil {
		return pool
	}
	return &GroupAccountPoolResponse{
		Configured: false,
		Accounts:   []GroupAccountPoolAccount{},
	}
}

func lookupMonitorGroupOverride(overrides map[string]UpstreamMonitorGroupOverride, name string) (UpstreamMonitorGroupOverride, bool) {
	if len(overrides) == 0 {
		return UpstreamMonitorGroupOverride{}, false
	}
	if v, ok := overrides[name]; ok {
		return v, true
	}
	target := strings.ToLower(strings.TrimSpace(name))
	for k, v := range overrides {
		if strings.ToLower(strings.TrimSpace(k)) == target {
			return v, true
		}
	}
	return UpstreamMonitorGroupOverride{}, false
}

var upstreamPricingAdKeywords = []string{
	"倍率", "散户", "毛毛虫", "mmcapi", "充值", "折扣", "打折", "rmb", "人民币", "¥", "￥",
}

func sanitizeUpstreamGroupDescription(platform, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return neutralPlatformDescription(platform)
	}
	lower := strings.ToLower(trimmed)
	for _, kw := range upstreamPricingAdKeywords {
		if strings.Contains(lower, kw) {
			return neutralPlatformDescription(platform)
		}
	}
	return trimmed
}

func neutralPlatformDescription(platform string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "openai":
		return "OpenAI 企业级高可用号池"
	case "anthropic":
		return "Anthropic Claude 高可用号池"
	case "gemini":
		return "Google Gemini 高可用号池"
	case "runway":
		return "Runway 视频生成号池"
	default:
		return "高可用模型号池"
	}
}

var (
	svgScriptTagRe        = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)
	svgForeignObjTagRe    = regexp.MustCompile(`(?is)<foreignObject\b[^>]*>.*?</foreignObject>`)
	svgEventAttrRe        = regexp.MustCompile(`(?i)\s+on[a-z]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)`)
	svgJavaScriptHrefRe   = regexp.MustCompile(`(?i)(?:xlink:)?href\s*=\s*(?:"\s*javascript:[^"]*"|'\s*javascript:[^']*')`)
)

func sanitizeMonitorSVG(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	cleaned := svgScriptTagRe.ReplaceAllString(trimmed, "")
	cleaned = svgForeignObjTagRe.ReplaceAllString(cleaned, "")
	cleaned = svgEventAttrRe.ReplaceAllString(cleaned, "")
	cleaned = svgJavaScriptHrefRe.ReplaceAllString(cleaned, "")
	return strings.TrimSpace(cleaned)
}

func truncateMonitorErrBody(body []byte) string {
	s := strings.TrimSpace(string(body))
	if len(s) > 200 {
		return s[:200] + "..."
	}
	return s
}

func floatPtrIf(cond bool, v float64) *float64 {
	if !cond {
		return nil
	}
	return &v
}

// ParseMonitorGroupID parses a group ID path param cleanly.
func ParseMonitorGroupID(raw string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, infraerrors.BadRequest("INVALID_GROUP_ID", "invalid group_id")
	}
	return id, nil
}
