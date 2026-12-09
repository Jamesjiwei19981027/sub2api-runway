package service

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// RunwayCostBasisExtraKey stores per-account acquisition cost settings in accounts.extra.
	RunwayCostBasisExtraKey = "runway_cost_basis"

	// Global fallback acquisition cost settings stored in settings table.
	SettingKeyRunwayDefaultAccountCostUSD = "runway_default_account_cost_usd"
	SettingKeyRunwayDefaultTotalCredits   = "runway_default_total_credits"

	DefaultRunwayAccountCostUSD = 100.0
	DefaultRunwayTotalCredits   = 10000
)

// RunwayCostBasis represents per-account Runway acquisition cost settings
// (we own/purchase the Runway accounts as the upstream provider).
type RunwayCostBasis struct {
	AccountCostUSD   float64 `json:"account_cost_usd"`
	TotalCredits     int     `json:"total_credits"`
	CostPerCreditUSD float64 `json:"cost_per_credit_usd"`
}

// RunwayGlobalCostConfig represents the system-wide default acquisition cost
// used when a Runway account does not specify its own runway_cost_basis.
type RunwayGlobalCostConfig struct {
	DefaultAccountCostUSD   float64 `json:"default_account_cost_usd"`
	DefaultTotalCredits     int     `json:"default_total_credits"`
	DefaultCostPerCreditUSD float64 `json:"default_cost_per_credit_usd"`
}

func defaultRunwayGlobalCostConfig() RunwayGlobalCostConfig {
	return RunwayGlobalCostConfig{
		DefaultAccountCostUSD:   DefaultRunwayAccountCostUSD,
		DefaultTotalCredits:     DefaultRunwayTotalCredits,
		DefaultCostPerCreditUSD: QuantizeUsageBillingAmount(DefaultRunwayAccountCostUSD / float64(DefaultRunwayTotalCredits)),
	}
}

func parseFlexibleFloat(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, !math.IsNaN(v) && !math.IsInf(v, 0)
	case float32:
		f := float64(v)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

func parseFlexibleInt(raw any) (int, bool) {
	f, ok := parseFlexibleFloat(raw)
	if !ok {
		return 0, false
	}
	return int(math.Round(f)), true
}

// ParseRunwayCostBasisFromExtra extracts a validated RunwayCostBasis from accounts.extra.
// Returns nil when not configured or invalid.
func ParseRunwayCostBasisFromExtra(extra map[string]any) *RunwayCostBasis {
	if len(extra) == 0 {
		return nil
	}
	raw, exists := extra[RunwayCostBasisExtraKey]
	if !exists || raw == nil {
		return nil
	}
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	accountCost, hasCost := parseFlexibleFloat(m["account_cost_usd"])
	totalCredits, hasCredits := parseFlexibleInt(m["total_credits"])
	if !hasCost || !hasCredits || accountCost < 0 || totalCredits <= 0 {
		return nil
	}
	return &RunwayCostBasis{
		AccountCostUSD:   QuantizeUsageBillingAmount(accountCost),
		TotalCredits:     totalCredits,
		CostPerCreditUSD: QuantizeUsageBillingAmount(accountCost / float64(totalCredits)),
	}
}

// NormalizeRunwayCostBasisExtra validates and normalizes extra["runway_cost_basis"]
// during account creation/update. Explicit nil or empty map clears the per-account override.
func NormalizeRunwayCostBasisExtra(platform string, extra map[string]any) (map[string]any, error) {
	if extra == nil {
		return nil, nil
	}
	raw, exists := extra[RunwayCostBasisExtraKey]
	if !exists {
		return extra, nil
	}
	if platform != PlatformRunway {
		delete(extra, RunwayCostBasisExtraKey)
		return extra, nil
	}
	if raw == nil {
		delete(extra, RunwayCostBasisExtraKey)
		return extra, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, infraerrors.BadRequest("INVALID_RUNWAY_COST_BASIS", "runway_cost_basis must be an object")
	}
	if len(m) == 0 {
		delete(extra, RunwayCostBasisExtraKey)
		return extra, nil
	}
	// Allow explicit clearing when both fields are empty/nil.
	if m["account_cost_usd"] == nil && m["total_credits"] == nil {
		delete(extra, RunwayCostBasisExtraKey)
		return extra, nil
	}
	accountCost, hasCost := parseFlexibleFloat(m["account_cost_usd"])
	totalCredits, hasCredits := parseFlexibleInt(m["total_credits"])
	if !hasCost || accountCost < 0 || accountCost > 1_000_000 {
		return nil, infraerrors.BadRequest("INVALID_RUNWAY_COST_BASIS", "account_cost_usd must be between 0 and 1,000,000")
	}
	if !hasCredits || totalCredits <= 0 || totalCredits > 100_000_000 {
		return nil, infraerrors.BadRequest("INVALID_RUNWAY_COST_BASIS", "total_credits must be a positive integer")
	}
	perCredit := QuantizeUsageBillingAmount(accountCost / float64(totalCredits))
	extra[RunwayCostBasisExtraKey] = map[string]any{
		"account_cost_usd":    QuantizeUsageBillingAmount(accountCost),
		"total_credits":       totalCredits,
		"cost_per_credit_usd": perCredit,
	}
	return extra, nil
}

// ResolveRunwayCostPerCredit resolves the effective USD cost per Runway credit for an account.
// Priority: per-account runway_cost_basis -> global default config.
func ResolveRunwayCostPerCredit(account *Account, globalCfg RunwayGlobalCostConfig) (float64, string) {
	if account != nil {
		if basis := ParseRunwayCostBasisFromExtra(account.Extra); basis != nil {
			return basis.CostPerCreditUSD, "account"
		}
	}
	if globalCfg.DefaultTotalCredits > 0 && globalCfg.DefaultAccountCostUSD >= 0 {
		return QuantizeUsageBillingAmount(globalCfg.DefaultAccountCostUSD / float64(globalCfg.DefaultTotalCredits)), "global_default"
	}
	def := defaultRunwayGlobalCostConfig()
	return def.DefaultCostPerCreditUSD, "global_default"
}

// CalculateRunwayOwnCost calculates the real acquisition cost (USD) for a settled
// Runway video task from its consumed Runway credits and per-credit cost.
func CalculateRunwayOwnCost(credits int, costPerCreditUSD float64) float64 {
	if credits <= 0 || costPerCreditUSD <= 0 || math.IsNaN(costPerCreditUSD) || math.IsInf(costPerCreditUSD, 0) {
		return 0
	}
	return QuantizeUsageBillingAmount(float64(credits) * costPerCreditUSD)
}

// GetRunwayGlobalCostConfig reads the system-wide default Runway acquisition cost config.
func (s *SettingService) GetRunwayGlobalCostConfig(ctx context.Context) RunwayGlobalCostConfig {
	cfg := defaultRunwayGlobalCostConfig()
	if s == nil || s.settingRepo == nil {
		return cfg
	}
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayForwardingDBTimeout)
	defer cancel()
	values, err := s.settingRepo.GetMultiple(dbCtx, []string{
		SettingKeyRunwayDefaultAccountCostUSD,
		SettingKeyRunwayDefaultTotalCredits,
	})
	if err != nil || len(values) == 0 {
		return cfg
	}
	if rawCost, ok := values[SettingKeyRunwayDefaultAccountCostUSD]; ok && strings.TrimSpace(rawCost) != "" {
		if parsed, parseErr := strconv.ParseFloat(strings.TrimSpace(rawCost), 64); parseErr == nil && parsed >= 0 && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
			cfg.DefaultAccountCostUSD = QuantizeUsageBillingAmount(parsed)
		}
	}
	if rawCredits, ok := values[SettingKeyRunwayDefaultTotalCredits]; ok && strings.TrimSpace(rawCredits) != "" {
		if parsed, parseErr := strconv.Atoi(strings.TrimSpace(rawCredits)); parseErr == nil && parsed > 0 {
			cfg.DefaultTotalCredits = parsed
		}
	}
	cfg.DefaultCostPerCreditUSD = QuantizeUsageBillingAmount(cfg.DefaultAccountCostUSD / float64(cfg.DefaultTotalCredits))
	return cfg
}

// UpdateRunwayGlobalCostConfig persists the system-wide default Runway acquisition cost config.
func (s *SettingService) UpdateRunwayGlobalCostConfig(ctx context.Context, accountCostUSD float64, totalCredits int) (RunwayGlobalCostConfig, error) {
	if math.IsNaN(accountCostUSD) || math.IsInf(accountCostUSD, 0) || accountCostUSD < 0 || accountCostUSD > 1_000_000 {
		return RunwayGlobalCostConfig{}, infraerrors.BadRequest("INVALID_RUNWAY_COST_CONFIG", "default_account_cost_usd must be between 0 and 1,000,000")
	}
	if totalCredits <= 0 || totalCredits > 100_000_000 {
		return RunwayGlobalCostConfig{}, infraerrors.BadRequest("INVALID_RUNWAY_COST_CONFIG", "default_total_credits must be a positive integer")
	}
	if s == nil || s.settingRepo == nil {
		return RunwayGlobalCostConfig{}, infraerrors.ServiceUnavailable("SETTING_SERVICE_UNAVAILABLE", "setting service unavailable")
	}
	normalizedCost := QuantizeUsageBillingAmount(accountCostUSD)
	if err := s.settingRepo.SetMultiple(ctx, map[string]string{
		SettingKeyRunwayDefaultAccountCostUSD: strconv.FormatFloat(normalizedCost, 'f', -1, 64),
		SettingKeyRunwayDefaultTotalCredits:   strconv.Itoa(totalCredits),
	}); err != nil {
		return RunwayGlobalCostConfig{}, err
	}
	return RunwayGlobalCostConfig{
		DefaultAccountCostUSD:   normalizedCost,
		DefaultTotalCredits:     totalCredits,
		DefaultCostPerCreditUSD: QuantizeUsageBillingAmount(normalizedCost / float64(totalCredits)),
	}, nil
}
