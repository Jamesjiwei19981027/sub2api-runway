package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

const (
	UpstreamBillingProbeSourceSub2API = "sub2api"
	UpstreamBillingProbeSourceNewAPI  = "newapi_usage_delta"

	newAPIQuotaUnitsPerUSD       = 500000.0
	newAPIDeltaMinLocalCostUSD   = 0.05
	newAPIDeltaMinWindowDuration = 30 * time.Second
	newAPIProbeDefaultUserAgent  = "sub2api-probe/1.0"

	openAICachedTokenAlignmentBlock = 128
	openAITokenInflationClearStreak = 10
)

// UpstreamBillingUsageStatsReader provides the indexed per-account standard-cost
// aggregation needed to derive real upstream multipliers from NewAPI/OneAPI
// cumulative spend deltas without making extra billable LLM requests.
type UpstreamBillingUsageStatsReader interface {
	GetAccountStatsAggregated(ctx context.Context, accountID int64, startTime, endTime time.Time) (*usagestats.UsageStats, error)
}

// UpstreamTokenInflationAnomaly surfaces passive, zero-cost detection of OpenAI
// API-key upstreams returning cached_tokens values not divisible by 128.
// Displayed only in admin UI/API (never triggers email alerts).
type UpstreamTokenInflationAnomaly struct {
	Suspect                   bool      `json:"suspect"`
	AnomalyCount              int64     `json:"anomaly_count"`
	LastAnomalousCachedTokens int       `json:"last_anomalous_cached_tokens"`
	LastAnomalyAt             time.Time `json:"last_anomaly_at"`
}

type openAITokenInflationEntry struct {
	Suspect                   bool
	AnomalyCount              int64
	CleanStreak               int
	LastAnomalousCachedTokens int
	LastAnomalyAt             time.Time
}

type openAITokenInflationTrackerStore struct {
	mu      sync.RWMutex
	entries map[int64]*openAITokenInflationEntry
}

var defaultOpenAITokenInflationTracker = &openAITokenInflationTrackerStore{
	entries: make(map[int64]*openAITokenInflationEntry),
}

// RecordOpenAICachedTokensObservation passively tracks cached_tokens alignment on
// OpenAI API-key accounts. Official OpenAI prompt caching always reports multiples
// of 128 tokens; non-multiples (e.g., 4096 * 1.7 = 6963) indicate upstream usage
// scaling. Zero network cost and zero email spam.
func RecordOpenAICachedTokensObservation(account *Account, cachedTokens int, at time.Time) {
	if account == nil || account.ID <= 0 || cachedTokens <= 0 {
		return
	}
	if account.Type != AccountTypeAPIKey || account.Platform != PlatformOpenAI {
		return
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	defaultOpenAITokenInflationTracker.record(account.ID, cachedTokens, at.UTC())
}

// GetAccountTokenInflationAnomaly returns the active token-inflation suspect badge
// for an account, or nil when no anomaly is currently suspected.
func GetAccountTokenInflationAnomaly(accountID int64) *UpstreamTokenInflationAnomaly {
	if accountID <= 0 {
		return nil
	}
	return defaultOpenAITokenInflationTracker.get(accountID)
}

func resetOpenAITokenInflationTrackerForTest() {
	defaultOpenAITokenInflationTracker.mu.Lock()
	defer defaultOpenAITokenInflationTracker.mu.Unlock()
	defaultOpenAITokenInflationTracker.entries = make(map[int64]*openAITokenInflationEntry)
}

func (t *openAITokenInflationTrackerStore) record(accountID int64, cachedTokens int, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entries == nil {
		t.entries = make(map[int64]*openAITokenInflationEntry)
	}
	entry := t.entries[accountID]
	if cachedTokens%openAICachedTokenAlignmentBlock != 0 {
		if entry == nil {
			entry = &openAITokenInflationEntry{}
			t.entries[accountID] = entry
		}
		entry.Suspect = true
		entry.AnomalyCount++
		entry.CleanStreak = 0
		entry.LastAnomalousCachedTokens = cachedTokens
		entry.LastAnomalyAt = at
		return
	}
	if entry == nil {
		return
	}
	entry.CleanStreak++
	if entry.CleanStreak >= openAITokenInflationClearStreak {
		entry.Suspect = false
	}
}

func (t *openAITokenInflationTrackerStore) get(accountID int64) *UpstreamTokenInflationAnomaly {
	t.mu.RLock()
	defer t.mu.RUnlock()
	entry := t.entries[accountID]
	if entry == nil || !entry.Suspect {
		return nil
	}
	return &UpstreamTokenInflationAnomaly{
		Suspect:                   entry.Suspect,
		AnomalyCount:              entry.AnomalyCount,
		LastAnomalousCachedTokens: entry.LastAnomalousCachedTokens,
		LastAnomalyAt:             entry.LastAnomalyAt,
	}
}

type newAPIUsageReading struct {
	UsedUSD       float64
	BalanceUSD    *float64
	TokenName     string
	EndpointPath  string
	HTTPStatus    int
}

type newAPITokenUsagePayload struct {
	Code    any    `json:"code"`
	Success *bool  `json:"success"`
	Message string `json:"message"`
	Data    *struct {
		Object         string   `json:"object"`
		Name           string   `json:"name"`
		TotalUsed      *float64 `json:"total_used"`
		TotalAvailable *float64 `json:"total_available"`
		TotalGranted   *float64 `json:"total_granted"`
		UnlimitedQuota bool     `json:"unlimited_quota"`
		UserQuota      *struct {
			TotalAvailable *float64 `json:"total_available"`
			TotalUsed      *float64 `json:"total_used"`
		} `json:"user_quota"`
	} `json:"data"`
}

type openAIDashboardBillingUsagePayload struct {
	Object     string   `json:"object"`
	TotalUsage *float64 `json:"total_usage"`
}

func buildNewAPIUsageTokenURL(normalizedBaseURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(normalizedBaseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid base url")
	}
	u := &url.URL{
		Scheme: parsed.Scheme,
		Host:   parsed.Host,
		Path:   "/api/usage/token",
	}
	return u.String(), nil
}

func parseNewAPITokenUsageResponse(body []byte) (*newAPIUsageReading, error) {
	var payload newAPITokenUsagePayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if ok, isBool := payload.Code.(bool); isBool && !ok {
		return nil, fmt.Errorf("newapi token usage code=false")
	}
	if payload.Success != nil && !*payload.Success {
		return nil, fmt.Errorf("newapi token usage success=false")
	}
	if payload.Data == nil || payload.Data.TotalUsed == nil {
		return nil, fmt.Errorf("missing data.total_used")
	}
	usedQuota := *payload.Data.TotalUsed
	if math.IsNaN(usedQuota) || math.IsInf(usedQuota, 0) || usedQuota < 0 {
		return nil, fmt.Errorf("invalid data.total_used")
	}
	reading := &newAPIUsageReading{
		UsedUSD:      usedQuota / newAPIQuotaUnitsPerUSD,
		TokenName:    strings.TrimSpace(payload.Data.Name),
		EndpointPath: "/api/usage/token",
	}
	if payload.Data.UserQuota != nil && payload.Data.UserQuota.TotalAvailable != nil {
		avail := *payload.Data.UserQuota.TotalAvailable
		if !math.IsNaN(avail) && !math.IsInf(avail, 0) {
			bal := math.Max(0, avail/newAPIQuotaUnitsPerUSD)
			reading.BalanceUSD = &bal
		}
	} else if !payload.Data.UnlimitedQuota && payload.Data.TotalAvailable != nil {
		avail := *payload.Data.TotalAvailable
		if !math.IsNaN(avail) && !math.IsInf(avail, 0) {
			bal := math.Max(0, avail/newAPIQuotaUnitsPerUSD)
			reading.BalanceUSD = &bal
		}
	}
	return reading, nil
}

func parseDashboardBillingUsageResponse(body []byte) (*newAPIUsageReading, error) {
	var payload openAIDashboardBillingUsagePayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	if payload.TotalUsage == nil {
		return nil, fmt.Errorf("missing total_usage")
	}
	cents := *payload.TotalUsage
	if math.IsNaN(cents) || math.IsInf(cents, 0) || cents < 0 {
		return nil, fmt.Errorf("invalid total_usage")
	}
	return &newAPIUsageReading{
		UsedUSD:      cents / 100.0,
		EndpointPath: "/v1/dashboard/billing/usage",
	}, nil
}

func (s *UpstreamBillingProbeService) doProbeGET(
	ctx context.Context,
	account *Account,
	targetURL string,
	apiKey string,
	proxyURL string,
	profile HTTPUpstreamProfile,
	tlsProfile *tlsfingerprint.Profile,
) (int, []byte, http.Header, error) {
	probeCtx, cancel := context.WithTimeout(ctx, upstreamBillingProbeRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, targetURL, bytes.NewReader(nil))
	if err != nil {
		return 0, nil, nil, err
	}
	reqCtx := WithHTTPUpstreamProfile(req.Context(), profile)
	req = req.WithContext(WithHTTPUpstreamRedirectsDisabled(reqCtx))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("User-Agent", newAPIProbeDefaultUserAgent)
	account.ApplyHeaderOverrides(req.Header)

	resp, err := s.accountTestService.httpUpstream.DoWithTLS(req, proxyURL, account.ID, account.Concurrency, tlsProfile)
	if err != nil {
		return 0, nil, nil, err
	}
	if resp == nil || resp.Body == nil {
		return 0, nil, nil, fmt.Errorf("empty_response")
	}
	defer func() { _ = resp.Body.Close() }()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, upstreamBillingProbeMaxBodyBytes+1))
	if readErr != nil {
		return resp.StatusCode, nil, resp.Header, readErr
	}
	if len(body) > upstreamBillingProbeMaxBodyBytes {
		return resp.StatusCode, nil, resp.Header, fmt.Errorf("response_too_large")
	}
	return resp.StatusCode, body, resp.Header, nil
}

// probeNewAPIUsageDelta fetches zero-cost cumulative token spend from NewAPI/OneAPI
// compatible relays and computes the real effective billing multiplier against local
// standard total_cost in usage_logs. Returns (nil, nil) when the relay does not
// expose a recognized usage endpoint so callers can fall back to "unsupported".
func (s *UpstreamBillingProbeService) probeNewAPIUsageDelta(
	ctx context.Context,
	account *Account,
	normalizedBaseURL string,
	apiKey string,
	proxyURL string,
	profile HTTPUpstreamProfile,
	tlsProfile *tlsfingerprint.Profile,
	intervalMinutes int,
	now time.Time,
) (*UpstreamBillingProbeSnapshot, error) {
	var reading *newAPIUsageReading

	if tokenUsageURL, err := buildNewAPIUsageTokenURL(normalizedBaseURL); err == nil {
		status, body, _, reqErr := s.doProbeGET(ctx, account, tokenUsageURL, apiKey, proxyURL, profile, tlsProfile)
		if reqErr == nil && status >= 200 && status < 300 {
			if parsed, parseErr := parseNewAPITokenUsageResponse(body); parseErr == nil {
				parsed.HTTPStatus = status
				reading = parsed
			}
		}
	}

	if reading == nil {
		dashboardURL := buildOpenAIEndpointURL(normalizedBaseURL, "/v1/dashboard/billing/usage")
		status, body, _, reqErr := s.doProbeGET(ctx, account, dashboardURL, apiKey, proxyURL, profile, tlsProfile)
		if reqErr == nil && status >= 200 && status < 300 {
			if parsed, parseErr := parseDashboardBillingUsageResponse(body); parseErr == nil {
				parsed.HTTPStatus = status
				reading = parsed
			}
		}
	}

	if reading == nil {
		return nil, nil
	}

	previous := decodeUpstreamBillingProbeSnapshot(account.Extra)
	prevData := map[string]any(nil)
	if previous != nil && previous.Data != nil {
		prevData = previous.Data
	}

	prevAnchorUsedUSD, hasAnchorUsed := resolveAccountExtraNumber(prevData, "newapi_anchor_used_usd")
	prevAnchorAtStr, _ := prevData["newapi_anchor_at"].(string)
	prevAnchorAt, anchorTimeErr := time.Parse(time.RFC3339Nano, prevAnchorAtStr)
	hasValidAnchor := hasAnchorUsed && anchorTimeErr == nil && !prevAnchorAt.IsZero() && now.After(prevAnchorAt) && reading.UsedUSD+1e-6 >= prevAnchorUsedUSD

	prevWasNewAPI := false
	if prevData != nil {
		if src, _ := prevData["probe_source"].(string); src == UpstreamBillingProbeSourceNewAPI {
			prevWasNewAPI = true
		}
	}
	prevMeasuredRate, hasPrevMeasured := resolveAccountExtraNumber(prevData, "resolved_rate_multiplier")
	if !prevWasNewAPI || isNewAPIProbeAwaitingTraffic(prevData) || !hasPrevMeasured || prevMeasuredRate <= 0 {
		hasPrevMeasured = false
	}

	data := map[string]any{
		"object":                  "newapi.usage_delta",
		"schema_version":          1,
		"billing_scope":           "token",
		"probe_source":            UpstreamBillingProbeSourceNewAPI,
		"probe_endpoint":          reading.EndpointPath,
		"peak_rate_enabled":       false,
		"observed_at":             now.UTC().Format(time.RFC3339Nano),
		"upstream_token_used_usd": roundFloat6(reading.UsedUSD),
	}
	if reading.BalanceUSD != nil {
		data["upstream_balance_usd"] = roundFloat4(*reading.BalanceUSD)
	}
	if reading.TokenName != "" {
		data["upstream_token_name"] = reading.TokenName
	}

	allowSync := false
	measuredRate := 0.0

	if hasValidAnchor && s.usageLogRepo != nil {
		stats, statsErr := s.usageLogRepo.GetAccountStatsAggregated(ctx, account.ID, prevAnchorAt, now)
		deltaUpstreamUSD := reading.UsedUSD - prevAnchorUsedUSD
		if deltaUpstreamUSD < 0 {
			deltaUpstreamUSD = 0
		}
		deltaLocalUSD := 0.0
		deltaRequests := int64(0)
		if statsErr == nil && stats != nil {
			deltaLocalUSD = stats.TotalCost
			deltaRequests = stats.TotalRequests
		}

		outlierRejected := false
		if statsErr == nil &&
			deltaRequests >= 1 &&
			deltaLocalUSD >= newAPIDeltaMinLocalCostUSD &&
			deltaUpstreamUSD > 0 &&
			now.Sub(prevAnchorAt) >= newAPIDeltaMinWindowDuration {
			rawRate := deltaUpstreamUSD / deltaLocalUSD
			rounded := math.Round(rawRate*upstreamBillingProbeAccountRateScale) / upstreamBillingProbeAccountRateScale
			if rounded > 0 && rounded <= upstreamBillingRateSyncMaxMultiplier && !math.IsNaN(rounded) && !math.IsInf(rounded, 0) {
				measuredRate = rounded
				allowSync = true
				data["group_rate_multiplier"] = measuredRate
				data["resolved_rate_multiplier"] = measuredRate
				data["effective_rate_multiplier"] = measuredRate
				data["newapi_anchor_used_usd"] = roundFloat6(reading.UsedUSD)
				data["newapi_anchor_at"] = now.UTC().Format(time.RFC3339Nano)
				data["newapi_last_window_upstream_usd"] = roundFloat6(deltaUpstreamUSD)
				data["newapi_last_window_local_usd"] = roundFloat64OrZero(deltaLocalUSD)
				data["newapi_last_window_requests"] = deltaRequests
				data["newapi_awaiting_traffic"] = false
			} else if rounded > upstreamBillingRateSyncMaxMultiplier || math.IsInf(rawRate, 0) {
				// Outlier (e.g. external key sharing spiked upstream spend):
				// do NOT overwrite rate_multiplier, but advance the anchor so future
				// dedicated traffic recovers cleanly instead of staying poisoned.
				outlierRejected = true
				data["newapi_anchor_used_usd"] = roundFloat6(reading.UsedUSD)
				data["newapi_anchor_at"] = now.UTC().Format(time.RFC3339Nano)
				data["newapi_last_outlier_rejected"] = true
				data["newapi_last_outlier_raw_rate"] = roundFloat4(math.Min(rawRate, 999999))
				copyPreviousNewAPIMeasurement(prevData, data, prevWasNewAPI, hasPrevMeasured, prevMeasuredRate, account.BillingRateMultiplier())
				slog.Warn("upstream_billing_newapi_outlier_rejected",
					"account_id", account.ID,
					"delta_upstream_usd", deltaUpstreamUSD,
					"delta_local_usd", deltaLocalUSD,
					"raw_rate", rawRate,
				)
			}
		}

		idleDrained := false
		if !allowSync && !outlierRejected && statsErr == nil && deltaRequests == 0 && deltaLocalUSD == 0 && deltaUpstreamUSD > 0 {
			// Two-stage confirmed idle drain:
			// Non-billable upstream usage (admin connectivity tests, startup Responses probes,
			// or cleared usage_logs) can increment reading.UsedUSD while local user requests == 0.
			// Stage 1 records the first observation without moving the anchor yet (protecting any
			// in-flight streaming request whose usage_logs row commits right after this probe).
			// Stage 2 (>= newAPIDeltaMinWindowDuration later, still 0 local requests) confirms
			// the prior drift was purely idle and advances the anchor so it never inflates the
			// next real >= $0.05 user traffic window.
			prevIdleUsedUSD, hasPrevIdleUsed := resolveAccountExtraNumber(prevData, "newapi_idle_seen_used_usd")
			prevIdleAtStr, _ := prevData["newapi_idle_seen_at"].(string)
			prevIdleAt, idleTimeErr := time.Parse(time.RFC3339Nano, prevIdleAtStr)
			hasValidPrevIdle := hasPrevIdleUsed && idleTimeErr == nil && !prevIdleAt.IsZero() &&
				prevIdleUsedUSD+1e-6 >= prevAnchorUsedUSD &&
				reading.UsedUSD+1e-6 >= prevIdleUsedUSD &&
				now.Sub(prevIdleAt) >= newAPIDeltaMinWindowDuration

			if hasValidPrevIdle {
				idleDrained = true
				if reading.UsedUSD <= prevIdleUsedUSD+1e-6 {
					data["newapi_anchor_used_usd"] = roundFloat6(reading.UsedUSD)
					data["newapi_anchor_at"] = now.UTC().Format(time.RFC3339Nano)
					data["newapi_pending_upstream_usd"] = 0.0
					data["newapi_pending_local_usd"] = 0.0
					data["newapi_pending_requests"] = int64(0)
				} else {
					data["newapi_anchor_used_usd"] = roundFloat6(prevIdleUsedUSD)
					data["newapi_anchor_at"] = prevIdleAt.UTC().Format(time.RFC3339Nano)
					data["newapi_pending_upstream_usd"] = roundFloat6(math.Max(0, reading.UsedUSD-prevIdleUsedUSD))
					data["newapi_pending_local_usd"] = 0.0
					data["newapi_pending_requests"] = int64(0)
					data["newapi_idle_seen_used_usd"] = roundFloat6(reading.UsedUSD)
					data["newapi_idle_seen_at"] = now.UTC().Format(time.RFC3339Nano)
				}
				copyPreviousNewAPIMeasurement(prevData, data, prevWasNewAPI, hasPrevMeasured, prevMeasuredRate, account.BillingRateMultiplier())
			} else {
				if hasPrevIdleUsed && idleTimeErr == nil && !prevIdleAt.IsZero() &&
					reading.UsedUSD <= prevIdleUsedUSD+1e-6 && reading.UsedUSD+1e-6 >= prevIdleUsedUSD {
					data["newapi_idle_seen_used_usd"] = roundFloat6(prevIdleUsedUSD)
					data["newapi_idle_seen_at"] = prevIdleAt.UTC().Format(time.RFC3339Nano)
				} else {
					data["newapi_idle_seen_used_usd"] = roundFloat6(reading.UsedUSD)
					data["newapi_idle_seen_at"] = now.UTC().Format(time.RFC3339Nano)
				}
			}
		}

		if !allowSync && !outlierRejected && !idleDrained {
			// Keep the existing anchor so traffic keeps accumulating until the
			// minimum local standard cost threshold is reached.
			data["newapi_anchor_used_usd"] = roundFloat6(prevAnchorUsedUSD)
			data["newapi_anchor_at"] = prevAnchorAt.UTC().Format(time.RFC3339Nano)
			data["newapi_pending_upstream_usd"] = roundFloat6(deltaUpstreamUSD)
			data["newapi_pending_local_usd"] = roundFloat6(deltaLocalUSD)
			data["newapi_pending_requests"] = deltaRequests
			copyPreviousNewAPIMeasurement(prevData, data, prevWasNewAPI, hasPrevMeasured, prevMeasuredRate, account.BillingRateMultiplier())
		}
	} else {
		// Initial anchor or counter reset: establish clean baseline without mutating rate_multiplier.
		data["newapi_anchor_used_usd"] = roundFloat6(reading.UsedUSD)
		data["newapi_anchor_at"] = now.UTC().Format(time.RFC3339Nano)
		copyPreviousNewAPIMeasurement(prevData, data, prevWasNewAPI, hasPrevMeasured, prevMeasuredRate, account.BillingRateMultiplier())
	}

	snapshot := &UpstreamBillingProbeSnapshot{
		Status:        UpstreamBillingProbeStatusOK,
		Data:          data,
		ReceivedAt:    probeTimePtr(now),
		FreshUntil:    probeTimePtr(now.Add(2 * time.Duration(intervalMinutes) * time.Minute)),
		LastAttemptAt: now,
		NextProbeAt:   now.Add(nextProbeDelay(intervalMinutes, 0)),
		HTTPStatus:    reading.HTTPStatus,
	}

	var syncRate *float64
	previousRate := account.BillingRateMultiplier()
	if allowSync && upstreamBillingRateSyncEnabled(account) {
		if value, valid := upstreamBillingProbeSyncRate(data); valid {
			syncRate = &value
			snapshot.SyncedRateMultiplier = &value
		}
	}

	if err := s.updateSnapshot(ctx, account, snapshot, syncRate); err != nil {
		return nil, err
	}
	if syncRate != nil {
		slog.Info("upstream_billing_rate_sync_applied",
			"source", UpstreamBillingProbeSourceNewAPI,
			"account_id", account.ID,
			"old_rate_multiplier", previousRate,
			"new_rate_multiplier", *syncRate,
		)
		s.notifyAccountRateUpdated(ctx, account.ID)
	}
	return snapshot, nil
}

// isNewAPIProbeAwaitingTraffic reports whether a newapi_usage_delta snapshot has
// not yet completed a real >= $0.05 local traffic measurement window. In addition
// to honoring explicit newapi_awaiting_traffic=true, it also treats legacy
// zero-traffic snapshots lacking newapi_last_window_requests >= 1 as awaiting
// traffic so previously corrupted placeholder snapshots self-heal automatically.
func isNewAPIProbeAwaitingTraffic(data map[string]any) bool {
	if data == nil {
		return false
	}
	if awaiting, ok := data["newapi_awaiting_traffic"].(bool); ok && awaiting {
		return true
	}
	src, _ := data["probe_source"].(string)
	obj, _ := data["object"].(string)
	if src == UpstreamBillingProbeSourceNewAPI || obj == "newapi.usage_delta" {
		reqs, ok := resolveAccountExtraNumber(data, "newapi_last_window_requests")
		if !ok || reqs < 1 {
			return true
		}
	}
	return false
}

func copyPreviousNewAPIMeasurement(
	prevData map[string]any,
	target map[string]any,
	prevWasNewAPI bool,
	hasPrevMeasured bool,
	prevMeasuredRate float64,
	accountRate float64,
) {
	if prevWasNewAPI && hasPrevMeasured {
		target["group_rate_multiplier"] = prevMeasuredRate
		target["resolved_rate_multiplier"] = prevMeasuredRate
		target["effective_rate_multiplier"] = prevMeasuredRate
		target["newapi_awaiting_traffic"] = false
		for _, k := range []string{
			"newapi_last_window_upstream_usd",
			"newapi_last_window_local_usd",
			"newapi_last_window_requests",
		} {
			if v, ok := prevData[k]; ok {
				target[k] = v
			}
		}
		return
	}
	provisional := accountRate
	if provisional < 0 || math.IsNaN(provisional) || math.IsInf(provisional, 0) {
		provisional = 1.0
	}
	target["group_rate_multiplier"] = provisional
	target["resolved_rate_multiplier"] = provisional
	target["effective_rate_multiplier"] = provisional
	target["newapi_awaiting_traffic"] = true
}

func roundFloat4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func roundFloat6(v float64) float64 {
	return math.Round(v*1000000) / 1000000
}

func roundFloat64OrZero(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return roundFloat6(v)
}
