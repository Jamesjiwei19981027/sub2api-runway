package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/sync/singleflight"
)

const (
	// SettingKeyRunwayAutoPricingConfig persists the global default + sparse per-group
	// simplified Runway video auto-cost pricing rules in the settings table.
	SettingKeyRunwayAutoPricingConfig = "runway_auto_pricing_config"

	RunwayPricingModeInherit     = "inherit"
	RunwayPricingModeAutoCost    = "auto_cost"
	RunwayPricingModeFixedCredit = "fixed_credit"

	RunwayCostAggregationMax = "max"
	RunwayCostAggregationAvg = "avg"

	DefaultRunwayAutoMarkupMultiplier = 1.30
	DefaultRunwayRoundingStepUSD100   = 0.05

	minRunwayAutoMarkupMultiplier = 1.0
	maxRunwayAutoMarkupMultiplier = 10.0
	maxRunwayRoundingStepUSD100   = 10.0
	maxRunwayUSDPer100Credits     = 1000.0

	runwayCostAnomalyHighRatio = 3.0
	runwayCostAnomalyLowRatio  = 0.2

	runwayAutoPricingCacheTTL        = 15 * time.Second
	runwayLegacyStaticGridThreshold  = 3
	runwayPricingRoundingFloatEps    = 1e-9
	runwayAutoPricingChargeTolerance = 1e-9
)

// RunwayPricingRule defines the simplified zero-multiplier pricing policy for Runway
// video generation either globally or on a specific group.
type RunwayPricingRule struct {
	Mode                  string  `json:"mode"`
	MarkupMultiplier      float64 `json:"markup_multiplier,omitempty"`
	CostAggregation       string  `json:"cost_aggregation,omitempty"`
	RoundingStepUSD100    float64 `json:"rounding_step_usd_100,omitempty"`
	FixedUSDPer100Credits float64 `json:"fixed_usd_per_100_credits,omitempty"`
	MinUSDPer100Credits   float64 `json:"min_usd_per_100_credits,omitempty"`
	MaxUSDPer100Credits   float64 `json:"max_usd_per_100_credits,omitempty"`
}

// RunwayAutoPricingStore is the JSON payload persisted under SettingKeyRunwayAutoPricingConfig.
type RunwayAutoPricingStore struct {
	Global RunwayPricingRule           `json:"global"`
	Groups map[int64]RunwayPricingRule `json:"groups,omitempty"`
}

// RunwayCostAccountSample exposes one Runway account's acquisition cost & pool inclusion
// status strictly to administrators (never returned on user-facing APIs).
type RunwayCostAccountSample struct {
	AccountID            int64   `json:"account_id"`
	AccountName          string  `json:"account_name"`
	Status               string  `json:"status"`
	Schedulable          bool    `json:"schedulable"`
	CreditsRemaining     *int    `json:"credits_remaining,omitempty"`
	CostPerCreditUSD     float64 `json:"cost_per_credit_usd"`
	CostPer100CreditsUSD float64 `json:"cost_per_100_credits_usd"`
	CostSource           string  `json:"cost_source"` // "account" | "global_default"
	IncludedInPool       bool    `json:"included_in_pool"`
	ExcludeReason        string  `json:"exclude_reason,omitempty"`
	CostAnomaly          bool    `json:"cost_anomaly"`
	CostAnomalyRatio     float64 `json:"cost_anomaly_ratio,omitempty"`
}

// RunwayGroupPricingSnapshot is the resolved zero-multiplier pricing state for a group.
type RunwayGroupPricingSnapshot struct {
	GroupID                  int64                     `json:"group_id"`
	GroupName                string                    `json:"group_name,omitempty"`
	ConfiguredRule           RunwayPricingRule         `json:"configured_rule"`
	EffectiveRule            RunwayPricingRule         `json:"effective_rule"`
	EffectiveMode            string                    `json:"effective_mode"` // "auto_cost" | "fixed_credit"
	InheritedFromGlobal      bool                      `json:"inherited_from_global"`
	GlobalCostConfig         RunwayGlobalCostConfig    `json:"global_cost_config"`
	BaseCostPerCreditUSD     float64                   `json:"base_cost_per_credit_usd"`
	BaseCostPer100CreditsUSD float64                   `json:"base_cost_per_100_credits_usd"`
	CostSource               string                    `json:"cost_source"` // "group_accounts" | "global_default"
	ActiveAccountCount       int                       `json:"active_account_count"`
	TotalRunwayAccountCount  int                       `json:"total_runway_account_count"`
	HasCostAnomaly           bool                      `json:"has_cost_anomaly"`
	RawUSDPer100Credits      float64                   `json:"raw_usd_per_100_credits"`
	EffectiveUSDPer100Credits float64                  `json:"effective_usd_per_100_credits"`
	EffectiveUSDPerCredit    float64                   `json:"effective_usd_per_credit"`
	EstimatedMarginPercent   float64                   `json:"estimated_margin_percent"`
	IsBelowCost              bool                      `json:"is_below_cost"`
	OverrideModelCount       int                       `json:"override_model_count"`
	LegacyStaticGridDetected bool                      `json:"legacy_static_grid_detected"`
	Accounts                 []RunwayCostAccountSample `json:"accounts,omitempty"`
}

// RunwayModelPreviewItem is a read-only model row for admin real-time price preview.
type RunwayModelPreviewItem struct {
	Model                   string             `json:"model"`
	DisplayName             string             `json:"display_name"`
	Provider                string             `json:"provider"`
	DefaultResolution       string             `json:"default_resolution"`
	DefaultDuration         int                `json:"default_duration"`
	Resolutions             []string           `json:"resolutions"`
	CreditsPerSecond        map[string]float64 `json:"credits_per_second"`
	PricesPerSecondUSD      map[string]float64 `json:"prices_per_second_usd"`
	PricingSources          map[string]string  `json:"pricing_sources"` // "auto_cost" | "fixed_credit" | "model_override"
	DefaultDurationCostUSD  float64            `json:"default_duration_cost_usd"`
	DefaultDurationCredits  int                `json:"default_duration_credits"`
	DefaultDurationOwnCost  float64            `json:"default_duration_own_cost_usd"`
	DefaultMarginPercent    float64            `json:"default_margin_percent"`
	HasOverride             bool               `json:"has_override"`
}

// RunwayGlobalPricingSummary is returned by GET/PUT /api/v1/admin/runway/pricing-config.
type RunwayGlobalPricingSummary struct {
	CostConfig               RunwayGlobalCostConfig   `json:"cost_config"`
	GlobalRule               RunwayPricingRule        `json:"global_rule"`
	BaseCostPer100CreditsUSD float64                  `json:"base_cost_per_100_credits_usd"`
	EffectiveUSDPer100Credits float64                 `json:"effective_usd_per_100_credits"`
	EstimatedMarginPercent   float64                  `json:"estimated_margin_percent"`
	IsBelowCost              bool                     `json:"is_below_cost"`
	SampleModels             []RunwayModelPreviewItem `json:"sample_models"`
}

// RunwayGroupPricingDetail is returned by GET/PUT /api/v1/admin/groups/:id/runway-pricing.
type RunwayGroupPricingDetail struct {
	Snapshot         RunwayGroupPricingSnapshot `json:"snapshot"`
	GlobalRule       RunwayPricingRule          `json:"global_rule"`
	Overrides        map[string]map[string]float64 `json:"overrides,omitempty"`
	Models           []RunwayModelPreviewItem   `json:"models"`
}

// RunwayChargeResolution is the single source of truth for quoting and charging one Runway video request.
type RunwayChargeResolution struct {
	Model                     string
	DisplayName               string
	Provider                  string
	Resolution                string
	DurationSeconds           int
	PricingSource             string // "model_override" | "auto_cost" | "fixed_credit"
	CreditsPerSecond          float64
	TotalCredits              int
	EffectiveUSDPer100Credits float64
	BasePricePerSecondUSD     float64
	EffectivePricePerSecondUSD float64
	TotalCost                 float64
	ActualCost                float64
	Multiplier                float64
	Formula                   string
}

// DefaultRunwayGlobalPricingRule returns the out-of-the-box global auto-cost rule.
func DefaultRunwayGlobalPricingRule() RunwayPricingRule {
	return RunwayPricingRule{
		Mode:               RunwayPricingModeAutoCost,
		MarkupMultiplier:   DefaultRunwayAutoMarkupMultiplier,
		CostAggregation:    RunwayCostAggregationMax,
		RoundingStepUSD100: DefaultRunwayRoundingStepUSD100,
	}
}

// DefaultRunwayGroupPricingRule returns the default group rule (inherit global).
func DefaultRunwayGroupPricingRule() RunwayPricingRule {
	return RunwayPricingRule{
		Mode: RunwayPricingModeInherit,
	}
}

// ValidateAndNormalizeRunwayPricingRule validates and normalizes a global or per-group rule.
func ValidateAndNormalizeRunwayPricingRule(in RunwayPricingRule, allowInherit bool) (RunwayPricingRule, error) {
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		if allowInherit {
			mode = RunwayPricingModeInherit
		} else {
			mode = RunwayPricingModeAutoCost
		}
	}
	switch mode {
	case RunwayPricingModeInherit:
		if !allowInherit {
			return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", "global pricing rule mode must be auto_cost or fixed_credit")
		}
		return RunwayPricingRule{Mode: RunwayPricingModeInherit}, nil
	case RunwayPricingModeAutoCost:
		markup := in.MarkupMultiplier
		if markup == 0 {
			markup = DefaultRunwayAutoMarkupMultiplier
		}
		if math.IsNaN(markup) || math.IsInf(markup, 0) || markup < minRunwayAutoMarkupMultiplier || markup > maxRunwayAutoMarkupMultiplier {
			return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", fmt.Sprintf("markup_multiplier must be between %.2f and %.2f", minRunwayAutoMarkupMultiplier, maxRunwayAutoMarkupMultiplier))
		}
		agg := strings.ToLower(strings.TrimSpace(in.CostAggregation))
		if agg == "" {
			agg = RunwayCostAggregationMax
		}
		if agg != RunwayCostAggregationMax && agg != RunwayCostAggregationAvg {
			return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", "cost_aggregation must be max or avg")
		}
		step := in.RoundingStepUSD100
		if math.IsNaN(step) || math.IsInf(step, 0) || step < 0 || step > maxRunwayRoundingStepUSD100 {
			return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", fmt.Sprintf("rounding_step_usd_100 must be between 0 and %.2f", maxRunwayRoundingStepUSD100))
		}
		minUSD := in.MinUSDPer100Credits
		maxUSD := in.MaxUSDPer100Credits
		if math.IsNaN(minUSD) || math.IsInf(minUSD, 0) || minUSD < 0 || minUSD > maxRunwayUSDPer100Credits {
			return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", "min_usd_per_100_credits is out of range")
		}
		if math.IsNaN(maxUSD) || math.IsInf(maxUSD, 0) || maxUSD < 0 || maxUSD > maxRunwayUSDPer100Credits {
			return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", "max_usd_per_100_credits is out of range")
		}
		if minUSD > 0 && maxUSD > 0 && maxUSD < minUSD {
			return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", "max_usd_per_100_credits must be >= min_usd_per_100_credits")
		}
		return RunwayPricingRule{
			Mode:                RunwayPricingModeAutoCost,
			MarkupMultiplier:    roundRunway4(markup),
			CostAggregation:     agg,
			RoundingStepUSD100:  roundRunway4(step),
			MinUSDPer100Credits: roundRunway4(minUSD),
			MaxUSDPer100Credits: roundRunway4(maxUSD),
		}, nil
	case RunwayPricingModeFixedCredit:
		fixed := in.FixedUSDPer100Credits
		if math.IsNaN(fixed) || math.IsInf(fixed, 0) || fixed < 0 || fixed > maxRunwayUSDPer100Credits {
			return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", fmt.Sprintf("fixed_usd_per_100_credits must be between 0 and %.2f", maxRunwayUSDPer100Credits))
		}
		return RunwayPricingRule{
			Mode:                  RunwayPricingModeFixedCredit,
			FixedUSDPer100Credits: roundRunway4(fixed),
		}, nil
	default:
		return RunwayPricingRule{}, infraerrors.BadRequest("INVALID_RUNWAY_PRICING_RULE", "mode must be inherit, auto_cost, or fixed_credit")
	}
}

func roundRunway4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func roundUpByStep(val, step float64) float64 {
	if val <= 0 {
		return 0
	}
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return QuantizeUsageBillingAmount(val)
	}
	units := math.Ceil((val / step) - runwayPricingRoundingFloatEps)
	if units < 0 {
		units = 0
	}
	return roundRunway4(units * step)
}

func computeRunwayMarginPercent(sellPer100, costPer100 float64) (float64, bool) {
	below := sellPer100 < costPer100-runwayAutoPricingChargeTolerance
	if sellPer100 <= 0 {
		if costPer100 <= 0 {
			return 0, false
		}
		return -100, true
	}
	margin := ((sellPer100 - costPer100) / sellPer100) * 100
	return math.Round(margin*10) / 10, below
}

func computeRunwaySellingPer100(rule RunwayPricingRule, baseCostPer100 float64) (raw float64, effective float64) {
	if rule.Mode == RunwayPricingModeFixedCredit {
		v := roundRunway4(math.Max(0, rule.FixedUSDPer100Credits))
		return v, v
	}
	markup := rule.MarkupMultiplier
	if markup < minRunwayAutoMarkupMultiplier {
		markup = DefaultRunwayAutoMarkupMultiplier
	}
	raw = roundRunway4(math.Max(0, baseCostPer100) * markup)
	effective = roundUpByStep(raw, rule.RoundingStepUSD100)
	if rule.MinUSDPer100Credits > 0 && effective < rule.MinUSDPer100Credits {
		effective = roundRunway4(rule.MinUSDPer100Credits)
	}
	if rule.MaxUSDPer100Credits > 0 && effective > rule.MaxUSDPer100Credits {
		effective = roundRunway4(rule.MaxUSDPer100Credits)
	}
	return raw, effective
}

// CountRunwayOverrideModels counts how many canonical Runway price families have
// at least one explicit resolution override in video_model_prices.
func CountRunwayOverrideModels(prices map[string]map[string]float64) int {
	if len(prices) == 0 {
		return 0
	}
	norm := NormalizeVideoModelPrices(prices)
	count := 0
	for family, tiers := range norm {
		if len(tiers) == 0 {
			continue
		}
		if _, isRunway := LookupRunwayModelByPriceFamily(family); isRunway {
			count++
		}
	}
	return count
}

// ExtractRunwayOverrides returns only the Runway entries from a normalized video_model_prices map.
func ExtractRunwayOverrides(prices map[string]map[string]float64) map[string]map[string]float64 {
	if len(prices) == 0 {
		return nil
	}
	norm := NormalizeVideoModelPrices(prices)
	out := make(map[string]map[string]float64)
	for family, tiers := range norm {
		if len(tiers) == 0 {
			continue
		}
		if _, isRunway := LookupRunwayModelByPriceFamily(family); !isRunway {
			continue
		}
		cloned := make(map[string]float64, len(tiers))
		for res, val := range tiers {
			cloned[res] = val
		}
		out[family] = cloned
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// StripRunwayOverrides removes all Runway model entries from video_model_prices while preserving
// non-Runway entries (such as Grok video models on composite groups).
func StripRunwayOverrides(prices map[string]map[string]float64) map[string]map[string]float64 {
	if len(prices) == 0 {
		return map[string]map[string]float64{}
	}
	norm := NormalizeVideoModelPrices(prices)
	out := make(map[string]map[string]float64)
	for family, tiers := range norm {
		if len(tiers) == 0 {
			continue
		}
		if _, isRunway := LookupRunwayModelByPriceFamily(family); isRunway {
			continue
		}
		cloned := make(map[string]float64, len(tiers))
		for res, val := range tiers {
			cloned[res] = val
		}
		out[family] = cloned
	}
	return out
}

// DefaultRunwayGroupPricingSnapshot builds a fallback zero-dependency auto-cost snapshot
// using built-in defaults ($100/10,000 credits * 1.30x = $1.30/100 credits).
func DefaultRunwayGroupPricingSnapshot(group *Group) RunwayGroupPricingSnapshot {
	globalCost := defaultRunwayGlobalCostConfig()
	globalRule := DefaultRunwayGlobalPricingRule()
	snap := buildRunwayGroupSnapshot(group, DefaultRunwayGroupPricingRule(), globalRule, globalCost, nil, false)
	return snap
}

func buildRunwayGroupSnapshot(
	group *Group,
	configuredRule RunwayPricingRule,
	globalRule RunwayPricingRule,
	globalCost RunwayGlobalCostConfig,
	accounts []Account,
	includeAccounts bool,
) RunwayGroupPricingSnapshot {
	effectiveRule := configuredRule
	inherited := false
	if configuredRule.Mode == "" || configuredRule.Mode == RunwayPricingModeInherit {
		effectiveRule = globalRule
		inherited = true
	}
	if effectiveRule.Mode != RunwayPricingModeAutoCost && effectiveRule.Mode != RunwayPricingModeFixedCredit {
		effectiveRule = DefaultRunwayGlobalPricingRule()
	}

	globalPerCredit := globalCost.DefaultCostPerCreditUSD
	if globalPerCredit < 0 || math.IsNaN(globalPerCredit) || math.IsInf(globalPerCredit, 0) {
		globalPerCredit = defaultRunwayGlobalCostConfig().DefaultCostPerCreditUSD
	}

	var (
		samples           []RunwayCostAccountSample
		activeCosts       []float64
		totalRunwayCount  int
		activeCount       int
		hasCostAnomaly    bool
	)

	for i := range accounts {
		acc := &accounts[i]
		if acc.Platform != PlatformRunway {
			continue
		}
		totalRunwayCount++
		perCredit, costSource := ResolveRunwayCostPerCredit(acc, globalCost)
		per100 := roundRunway4(perCredit * 100)

		var creditsPtr *int
		creditsExhausted := false
		if rem, ok := runwayAccountCachedCredits(acc); ok {
			remCopy := rem
			creditsPtr = &remCopy
			if rem <= 0 {
				creditsExhausted = true
			}
		}

		included := true
		excludeReason := ""
		if acc.Status != StatusActive {
			included = false
			excludeReason = "inactive"
		} else if !acc.Schedulable {
			included = false
			excludeReason = "unschedulable"
		} else if creditsExhausted {
			included = false
			excludeReason = "credits_exhausted"
		}

		anomaly := false
		anomalyRatio := 0.0
		if costSource == "account" && globalPerCredit > 0 {
			ratio := perCredit / globalPerCredit
			if ratio > runwayCostAnomalyHighRatio || ratio < runwayCostAnomalyLowRatio {
				anomaly = true
				anomalyRatio = math.Round(ratio*100) / 100
				if included {
					hasCostAnomaly = true
				}
			}
		}

		if included {
			activeCount++
			activeCosts = append(activeCosts, perCredit)
		}
		if includeAccounts {
			samples = append(samples, RunwayCostAccountSample{
				AccountID:            acc.ID,
				AccountName:          acc.Name,
				Status:               acc.Status,
				Schedulable:          acc.Schedulable,
				CreditsRemaining:     creditsPtr,
				CostPerCreditUSD:     perCredit,
				CostPer100CreditsUSD: per100,
				CostSource:           costSource,
				IncludedInPool:       included,
				ExcludeReason:        excludeReason,
				CostAnomaly:          anomaly,
				CostAnomalyRatio:     anomalyRatio,
			})
		}
	}

	baseCostPerCredit := globalPerCredit
	costSource := "global_default"
	if len(activeCosts) > 0 {
		costSource = "group_accounts"
		if effectiveRule.CostAggregation == RunwayCostAggregationAvg {
			sum := 0.0
			for _, c := range activeCosts {
				sum += c
			}
			baseCostPerCredit = QuantizeUsageBillingAmount(sum / float64(len(activeCosts)))
		} else {
			maxCost := activeCosts[0]
			for _, c := range activeCosts[1:] {
				if c > maxCost {
					maxCost = c
				}
			}
			baseCostPerCredit = QuantizeUsageBillingAmount(maxCost)
		}
	}

	baseCostPer100 := roundRunway4(baseCostPerCredit * 100)
	rawPer100, effPer100 := computeRunwaySellingPer100(effectiveRule, baseCostPer100)
	marginPct, belowCost := computeRunwayMarginPercent(effPer100, baseCostPer100)

	var groupID int64
	var groupName string
	overrideCount := 0
	if group != nil {
		groupID = group.ID
		groupName = group.Name
		overrideCount = CountRunwayOverrideModels(group.VideoModelPrices)
	}

	return RunwayGroupPricingSnapshot{
		GroupID:                   groupID,
		GroupName:                 groupName,
		ConfiguredRule:            configuredRule,
		EffectiveRule:             effectiveRule,
		EffectiveMode:             effectiveRule.Mode,
		InheritedFromGlobal:       inherited,
		GlobalCostConfig:          globalCost,
		BaseCostPerCreditUSD:      baseCostPerCredit,
		BaseCostPer100CreditsUSD:  baseCostPer100,
		CostSource:                costSource,
		ActiveAccountCount:        activeCount,
		TotalRunwayAccountCount:   totalRunwayCount,
		HasCostAnomaly:            hasCostAnomaly,
		RawUSDPer100Credits:       rawPer100,
		EffectiveUSDPer100Credits: effPer100,
		EffectiveUSDPerCredit:     QuantizeUsageBillingAmount(effPer100 / 100.0),
		EstimatedMarginPercent:    marginPct,
		IsBelowCost:               belowCost,
		OverrideModelCount:        overrideCount,
		LegacyStaticGridDetected:  overrideCount > runwayLegacyStaticGridThreshold,
		Accounts:                  samples,
	}
}

// ResolveRunwayChargeWithSnapshot is the single source of truth for quoting and billing
// a Runway video request with zero multiplier (always 1.0x flat price).
//
// Resolution priority:
//  1. Explicit per-model×resolution override in group.VideoModelPrices (flat $/s × duration).
//  2. Group credit pricing snapshot (integer credits × effective_usd_per_100_credits / 100).
func ResolveRunwayChargeWithSnapshot(
	group *Group,
	req RunwayCreateRequest,
	snapshot *RunwayGroupPricingSnapshot,
) (RunwayChargeResolution, error) {
	var out RunwayChargeResolution
	if group == nil {
		return out, ErrRunwayPricing
	}
	spec, ok := LookupRunwayModelSpec(req.Model)
	if !ok {
		return out, ErrRunwayPricing
	}
	res, ok := NormalizeRunwayResolution(spec, req.Resolution)
	if !ok {
		return out, ErrRunwayPricing
	}
	if req.DurationSeconds <= 0 {
		return out, ErrRunwayPricing
	}
	credits := RunwayCreditsForResolution(spec.ID, req.DurationSeconds, res)
	if credits < 0 {
		return out, ErrRunwayPricing
	}
	cps := spec.CreditsPerSecond[res]

	// 1. Sparse model override takes priority (flat $/s, zero multiplier).
	if override := LookupVideoModelPrice(group.VideoModelPrices, spec.ID, res); override != nil {
		if *override < 0 || math.IsNaN(*override) || math.IsInf(*override, 0) {
			return out, ErrRunwayPricing
		}
		perSec := QuantizeUsageBillingAmount(*override)
		total := QuantizeUsageBillingAmount(perSec * float64(req.DurationSeconds))
		return RunwayChargeResolution{
			Model:                      spec.ID,
			DisplayName:                spec.DisplayName,
			Provider:                   spec.Provider,
			Resolution:                 res,
			DurationSeconds:            req.DurationSeconds,
			PricingSource:              "model_override",
			CreditsPerSecond:           cps,
			TotalCredits:               credits,
			BasePricePerSecondUSD:      perSec,
			EffectivePricePerSecondUSD: perSec,
			TotalCost:                  total,
			ActualCost:                 total,
			Multiplier:                 1,
			Formula:                    fmt.Sprintf("%ds * $%s/s = $%s", req.DurationSeconds, formatCompactUSD(perSec), formatCompactUSD(total)),
		}, nil
	}

	// 2. Credit-driven automatic cost / fixed credit pricing (zero multiplier, integer credits first).
	if snapshot == nil {
		return out, ErrRunwayPricing
	}
	effPer100 := snapshot.EffectiveUSDPer100Credits
	if effPer100 < 0 || math.IsNaN(effPer100) || math.IsInf(effPer100, 0) {
		return out, ErrRunwayPricing
	}
	total := QuantizeUsageBillingAmount(float64(credits) * effPer100 / 100.0)
	perSec := 0.0
	if cps > 0 {
		perSec = QuantizeUsageBillingAmount(cps * effPer100 / 100.0)
	} else if req.DurationSeconds > 0 {
		perSec = QuantizeUsageBillingAmount(total / float64(req.DurationSeconds))
	}
	source := snapshot.EffectiveMode
	if source == "" {
		source = RunwayPricingModeAutoCost
	}
	return RunwayChargeResolution{
		Model:                      spec.ID,
		DisplayName:                spec.DisplayName,
		Provider:                   spec.Provider,
		Resolution:                 res,
		DurationSeconds:            req.DurationSeconds,
		PricingSource:              source,
		CreditsPerSecond:           cps,
		TotalCredits:               credits,
		EffectiveUSDPer100Credits:  effPer100,
		BasePricePerSecondUSD:      perSec,
		EffectivePricePerSecondUSD: perSec,
		TotalCost:                  total,
		ActualCost:                 total,
		Multiplier:                 1,
		Formula:                    fmt.Sprintf("%d credits * $%s/100 credits = $%s", credits, formatCompactUSD(effPer100), formatCompactUSD(total)),
	}, nil
}

// ResolveRunwayModelPricingWithSnapshot resolves zero-multiplier per-second prices and pricing
// sources across all supported resolutions of spec for a group.
func ResolveRunwayModelPricingWithSnapshot(
	spec RunwayModelSpec,
	group *Group,
	snapshot *RunwayGroupPricingSnapshot,
) (perSec map[string]float64, sources map[string]string) {
	if group == nil {
		return nil, nil
	}
	for _, res := range spec.Resolutions {
		if override := LookupVideoModelPrice(group.VideoModelPrices, spec.ID, res); override != nil && *override >= 0 && !math.IsNaN(*override) && !math.IsInf(*override, 0) {
			if perSec == nil {
				perSec = make(map[string]float64, len(spec.Resolutions))
				sources = make(map[string]string, len(spec.Resolutions))
			}
			perSec[res] = QuantizeUsageBillingAmount(*override)
			sources[res] = "model_override"
			continue
		}
		if snapshot == nil {
			continue
		}
		cps, ok := spec.CreditsPerSecond[res]
		if !ok || cps <= 0 {
			continue
		}
		effPer100 := snapshot.EffectiveUSDPer100Credits
		if effPer100 < 0 || math.IsNaN(effPer100) || math.IsInf(effPer100, 0) {
			continue
		}
		if perSec == nil {
			perSec = make(map[string]float64, len(spec.Resolutions))
			sources = make(map[string]string, len(spec.Resolutions))
		}
		perSec[res] = QuantizeUsageBillingAmount(cps * effPer100 / 100.0)
		src := snapshot.EffectiveMode
		if src == "" {
			src = RunwayPricingModeAutoCost
		}
		sources[res] = src
	}
	return perSec, sources
}

// BuildRunwayModelPreviewList constructs the read-only admin preview across specs for a group snapshot.
func BuildRunwayModelPreviewList(group *Group, snapshot *RunwayGroupPricingSnapshot, specs []RunwayModelSpec) []RunwayModelPreviewItem {
	items := make([]RunwayModelPreviewItem, 0, len(specs))
	if snapshot == nil {
		return items
	}
	for _, spec := range specs {
		perSec, sources := ResolveRunwayModelPricingWithSnapshot(spec, group, snapshot)
		if len(perSec) == 0 {
			continue
		}
		hasOverride := false
		for _, src := range sources {
			if src == "model_override" {
				hasOverride = true
				break
			}
		}
		defDur := spec.DefaultDuration
		if defDur <= 0 {
			defDur = 5
		}
		defRes := spec.DefaultResolution
		if _, ok := perSec[defRes]; !ok && len(spec.Resolutions) > 0 {
			defRes = spec.Resolutions[0]
		}
		defCredits := RunwayCreditsForResolution(spec.ID, defDur, defRes)
		if defCredits < 0 {
			defCredits = 0
		}
		defCost := 0.0
		if charge, err := ResolveRunwayChargeWithSnapshot(group, RunwayCreateRequest{
			Model:           spec.ID,
			Resolution:      defRes,
			DurationSeconds: defDur,
		}, snapshot); err == nil {
			defCost = charge.ActualCost
		}
		ownCost := CalculateRunwayOwnCost(defCredits, snapshot.BaseCostPerCreditUSD)
		marginPct, _ := computeRunwayMarginPercent(defCost, ownCost)

		cpsCopy := make(map[string]float64, len(spec.CreditsPerSecond))
		for k, v := range spec.CreditsPerSecond {
			cpsCopy[k] = v
		}
		items = append(items, RunwayModelPreviewItem{
			Model:                  spec.ID,
			DisplayName:            spec.DisplayName,
			Provider:               spec.Provider,
			DefaultResolution:      defRes,
			DefaultDuration:        defDur,
			Resolutions:            append([]string(nil), spec.Resolutions...),
			CreditsPerSecond:       cpsCopy,
			PricesPerSecondUSD:     perSec,
			PricingSources:         sources,
			DefaultDurationCostUSD: defCost,
			DefaultDurationCredits: defCredits,
			DefaultDurationOwnCost: ownCost,
			DefaultMarginPercent:   marginPct,
			HasOverride:            hasOverride,
		})
	}
	return items
}

type cachedRunwayGroupSnapshot struct {
	snapshot RunwayGroupPricingSnapshot
	expiry   time.Time
}

// RunwayAutoPricingService manages zero-multiplier automatic cost-based pricing for
// Runway video groups with short-TTL caching and explicit invalidation hooks.
type RunwayAutoPricingService struct {
	settingService *SettingService
	accountRepo    AccountRepository
	groupRepo      GroupRepository
	cacheTTL       time.Duration

	mu              sync.RWMutex
	storeCached     *RunwayAutoPricingStore
	storeExpiry     time.Time
	groupSnapshots  map[int64]cachedRunwayGroupSnapshot
	onInvalidateFns []func()
	sf              singleflight.Group
}

// NewRunwayAutoPricingService creates a RunwayAutoPricingService.
func NewRunwayAutoPricingService(
	settingService *SettingService,
	accountRepo AccountRepository,
	groupRepo GroupRepository,
) *RunwayAutoPricingService {
	return &RunwayAutoPricingService{
		settingService: settingService,
		accountRepo:    accountRepo,
		groupRepo:      groupRepo,
		cacheTTL:       runwayAutoPricingCacheTTL,
		groupSnapshots: make(map[int64]cachedRunwayGroupSnapshot),
	}
}

// ProvideRunwayAutoPricingService wires RunwayAutoPricingService for dependency injection.
func ProvideRunwayAutoPricingService(
	settingService *SettingService,
	accountRepo AccountRepository,
	groupRepo GroupRepository,
) *RunwayAutoPricingService {
	return NewRunwayAutoPricingService(settingService, accountRepo, groupRepo)
}

// RegisterInvalidateCallback registers a callback invoked whenever pricing config or cost changes.
func (s *RunwayAutoPricingService) RegisterInvalidateCallback(fn func()) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	s.onInvalidateFns = append(s.onInvalidateFns, fn)
	s.mu.Unlock()
}

// InvalidateAll clears all cached rules and group snapshots and notifies subscribers.
func (s *RunwayAutoPricingService) InvalidateAll() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.storeCached = nil
	s.storeExpiry = time.Time{}
	s.groupSnapshots = make(map[int64]cachedRunwayGroupSnapshot)
	callbacks := append([]func(){}, s.onInvalidateFns...)
	s.mu.Unlock()
	for _, fn := range callbacks {
		fn()
	}
}

// InvalidateGroup clears the cached snapshot for a single group and notifies subscribers.
func (s *RunwayAutoPricingService) InvalidateGroup(groupID int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.groupSnapshots, groupID)
	callbacks := append([]func(){}, s.onInvalidateFns...)
	s.mu.Unlock()
	for _, fn := range callbacks {
		fn()
	}
}

func (s *RunwayAutoPricingService) ttl() time.Duration {
	if s == nil || s.cacheTTL <= 0 {
		return runwayAutoPricingCacheTTL
	}
	return s.cacheTTL
}

func cloneRunwayStore(in *RunwayAutoPricingStore) RunwayAutoPricingStore {
	if in == nil {
		return RunwayAutoPricingStore{Global: DefaultRunwayGlobalPricingRule()}
	}
	out := RunwayAutoPricingStore{
		Global: in.Global,
	}
	if len(in.Groups) > 0 {
		out.Groups = make(map[int64]RunwayPricingRule, len(in.Groups))
		for k, v := range in.Groups {
			out.Groups[k] = v
		}
	}
	return out
}

// LoadStore reads and caches the persisted global + per-group Runway pricing rules.
func (s *RunwayAutoPricingService) LoadStore(ctx context.Context) RunwayAutoPricingStore {
	def := RunwayAutoPricingStore{Global: DefaultRunwayGlobalPricingRule()}
	if s == nil || s.settingService == nil || s.settingService.settingRepo == nil {
		return def
	}
	now := time.Now()
	s.mu.RLock()
	if s.storeCached != nil && now.Before(s.storeExpiry) {
		cloned := cloneRunwayStore(s.storeCached)
		s.mu.RUnlock()
		return cloned
	}
	s.mu.RUnlock()

	val, _, _ := s.sf.Do("runway_pricing_store", func() (any, error) {
		dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayForwardingDBTimeout)
		defer cancel()
		values, err := s.settingService.settingRepo.GetMultiple(dbCtx, []string{SettingKeyRunwayAutoPricingConfig})
		store := def
		if err == nil {
			if raw := strings.TrimSpace(values[SettingKeyRunwayAutoPricingConfig]); raw != "" {
				var parsed RunwayAutoPricingStore
				if jsonErr := json.Unmarshal([]byte(raw), &parsed); jsonErr == nil {
					if normGlobal, valErr := ValidateAndNormalizeRunwayPricingRule(parsed.Global, false); valErr == nil {
						store.Global = normGlobal
					}
					if len(parsed.Groups) > 0 {
						store.Groups = make(map[int64]RunwayPricingRule, len(parsed.Groups))
						for gid, rawRule := range parsed.Groups {
							if gid <= 0 {
								continue
							}
							if normRule, valErr := ValidateAndNormalizeRunwayPricingRule(rawRule, true); valErr == nil && normRule.Mode != RunwayPricingModeInherit {
								store.Groups[gid] = normRule
							}
						}
					}
				}
			}
		}
		s.mu.Lock()
		copied := cloneRunwayStore(&store)
		s.storeCached = &copied
		s.storeExpiry = time.Now().Add(s.ttl())
		s.mu.Unlock()
		return store, nil
	})
	if res, ok := val.(RunwayAutoPricingStore); ok {
		return res
	}
	return def
}

func (s *RunwayAutoPricingService) persistStore(ctx context.Context, store RunwayAutoPricingStore) error {
	if s == nil || s.settingService == nil || s.settingService.settingRepo == nil {
		return infraerrors.ServiceUnavailable("SETTING_SERVICE_UNAVAILABLE", "setting service unavailable")
	}
	payload, err := json.Marshal(store)
	if err != nil {
		return err
	}
	if err := s.settingService.settingRepo.SetMultiple(ctx, map[string]string{
		SettingKeyRunwayAutoPricingConfig: string(payload),
	}); err != nil {
		return err
	}
	s.InvalidateAll()
	return nil
}

// GetGlobalPricingSummary returns the global default cost basis, auto-pricing rule, and sample models.
func (s *RunwayAutoPricingService) GetGlobalPricingSummary(ctx context.Context) RunwayGlobalPricingSummary {
	globalCost := defaultRunwayGlobalCostConfig()
	if s != nil && s.settingService != nil {
		globalCost = s.settingService.GetRunwayGlobalCostConfig(ctx)
	}
	store := s.LoadStore(ctx)
	virtualGroup := &Group{ID: 0, Platform: PlatformRunway}
	snap := buildRunwayGroupSnapshot(virtualGroup, store.Global, store.Global, globalCost, nil, false)
	sampleIDs := []string{
		RunwayModelSeedance25,
		RunwayModelKling4,
		RunwayModelHappyWan,
		RunwayModelVeo31,
		RunwayModelGen45,
	}
	sampleSpecs := make([]RunwayModelSpec, 0, len(sampleIDs))
	for _, id := range sampleIDs {
		if spec, ok := LookupRunwayModelSpec(id); ok {
			sampleSpecs = append(sampleSpecs, spec)
		}
	}
	return RunwayGlobalPricingSummary{
		CostConfig:                globalCost,
		GlobalRule:                store.Global,
		BaseCostPer100CreditsUSD:  snap.BaseCostPer100CreditsUSD,
		EffectiveUSDPer100Credits: snap.EffectiveUSDPer100Credits,
		EstimatedMarginPercent:    snap.EstimatedMarginPercent,
		IsBelowCost:               snap.IsBelowCost,
		SampleModels:              BuildRunwayModelPreviewList(virtualGroup, &snap, sampleSpecs),
	}
}

// UpdateGlobalPricingRule validates and saves the global Runway auto-pricing rule (and optionally updates cost config).
func (s *RunwayAutoPricingService) UpdateGlobalPricingRule(
	ctx context.Context,
	rule RunwayPricingRule,
	accountCostUSD *float64,
	totalCredits *int,
) (RunwayGlobalPricingSummary, error) {
	if s == nil || s.settingService == nil {
		return RunwayGlobalPricingSummary{}, infraerrors.ServiceUnavailable("SETTING_SERVICE_UNAVAILABLE", "setting service unavailable")
	}
	normRule, err := ValidateAndNormalizeRunwayPricingRule(rule, false)
	if err != nil {
		return RunwayGlobalPricingSummary{}, err
	}
	if accountCostUSD != nil || totalCredits != nil {
		cur := s.settingService.GetRunwayGlobalCostConfig(ctx)
		cost := cur.DefaultAccountCostUSD
		credits := cur.DefaultTotalCredits
		if accountCostUSD != nil {
			cost = *accountCostUSD
		}
		if totalCredits != nil {
			credits = *totalCredits
		}
		if _, err := s.settingService.UpdateRunwayGlobalCostConfig(ctx, cost, credits); err != nil {
			return RunwayGlobalPricingSummary{}, err
		}
	}
	store := s.LoadStore(ctx)
	store.Global = normRule
	if err := s.persistStore(ctx, store); err != nil {
		return RunwayGlobalPricingSummary{}, err
	}
	return s.GetGlobalPricingSummary(ctx), nil
}

// ResolveGroupPricing resolves the cached zero-multiplier pricing snapshot for a group.
func (s *RunwayAutoPricingService) ResolveGroupPricing(ctx context.Context, group *Group) RunwayGroupPricingSnapshot {
	if s == nil {
		return DefaultRunwayGroupPricingSnapshot(group)
	}
	if group == nil {
		return s.resolveGroupPricingUncached(ctx, nil, false)
	}
	now := time.Now()
	s.mu.RLock()
	if cached, ok := s.groupSnapshots[group.ID]; ok && now.Before(cached.expiry) {
		snap := cached.snapshot
		s.mu.RUnlock()
		// Keep group-specific metadata fresh (overrides count/name may differ on caller copy).
		snap.GroupName = group.Name
		snap.OverrideModelCount = CountRunwayOverrideModels(group.VideoModelPrices)
		snap.LegacyStaticGridDetected = snap.OverrideModelCount > runwayLegacyStaticGridThreshold
		return snap
	}
	s.mu.RUnlock()

	key := fmt.Sprintf("runway_group_snap:%d", group.ID)
	val, _, _ := s.sf.Do(key, func() (any, error) {
		snap := s.resolveGroupPricingUncached(ctx, group, false)
		s.mu.Lock()
		s.groupSnapshots[group.ID] = cachedRunwayGroupSnapshot{
			snapshot: snap,
			expiry:   time.Now().Add(s.ttl()),
		}
		s.mu.Unlock()
		return snap, nil
	})
	if res, ok := val.(RunwayGroupPricingSnapshot); ok {
		res.GroupName = group.Name
		res.OverrideModelCount = CountRunwayOverrideModels(group.VideoModelPrices)
		res.LegacyStaticGridDetected = res.OverrideModelCount > runwayLegacyStaticGridThreshold
		return res
	}
	return DefaultRunwayGroupPricingSnapshot(group)
}

func (s *RunwayAutoPricingService) resolveGroupPricingUncached(
	ctx context.Context,
	group *Group,
	includeAccounts bool,
) RunwayGroupPricingSnapshot {
	globalCost := defaultRunwayGlobalCostConfig()
	if s != nil && s.settingService != nil {
		globalCost = s.settingService.GetRunwayGlobalCostConfig(ctx)
	}
	store := s.LoadStore(ctx)
	configuredRule := DefaultRunwayGroupPricingRule()
	if group != nil && group.ID > 0 {
		if r, exists := store.Groups[group.ID]; exists {
			configuredRule = r
		}
	}
	var accounts []Account
	if s != nil && s.accountRepo != nil && group != nil && group.ID > 0 {
		dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayForwardingDBTimeout)
		defer cancel()
		if listed, err := s.accountRepo.ListByGroup(dbCtx, group.ID); err == nil {
			accounts = listed
		}
	}
	return buildRunwayGroupSnapshot(group, configuredRule, store.Global, globalCost, accounts, includeAccounts)
}

// GetGroupPricingDetail returns full admin pricing diagnostics + read-only 41-model preview.
func (s *RunwayAutoPricingService) GetGroupPricingDetail(ctx context.Context, group *Group) RunwayGroupPricingDetail {
	store := s.LoadStore(ctx)
	snap := s.resolveGroupPricingUncached(ctx, group, true)
	// Sort account samples cleanly: included active first, then by ID.
	sort.SliceStable(snap.Accounts, func(i, j int) bool {
		if snap.Accounts[i].IncludedInPool != snap.Accounts[j].IncludedInPool {
			return snap.Accounts[i].IncludedInPool
		}
		return snap.Accounts[i].AccountID < snap.Accounts[j].AccountID
	})
	specs := AllRunwayModelSpecs()
	if group != nil && group.ModelAllowlistEnabled() {
		filtered := make([]RunwayModelSpec, 0, len(specs))
		for _, spec := range specs {
			if group.ModelAllowlist.Allows(spec.ID) {
				filtered = append(filtered, spec)
			}
		}
		specs = filtered
	}
	return RunwayGroupPricingDetail{
		Snapshot:   snap,
		GlobalRule: store.Global,
		Overrides:  ExtractRunwayOverrides(group.VideoModelPrices),
		Models:     BuildRunwayModelPreviewList(group, &snap, specs),
	}
}

// SaveGroupPricingRule saves a per-group Runway auto-pricing rule (inherit removes override).
func (s *RunwayAutoPricingService) SaveGroupPricingRule(
	ctx context.Context,
	groupID int64,
	rule RunwayPricingRule,
) error {
	if groupID <= 0 {
		return infraerrors.BadRequest("INVALID_GROUP_ID", "invalid group_id")
	}
	normRule, err := ValidateAndNormalizeRunwayPricingRule(rule, true)
	if err != nil {
		return err
	}
	store := s.LoadStore(ctx)
	if store.Groups == nil {
		store.Groups = make(map[int64]RunwayPricingRule)
	}
	if normRule.Mode == RunwayPricingModeInherit {
		delete(store.Groups, groupID)
	} else {
		store.Groups[groupID] = normRule
	}
	return s.persistStore(ctx, store)
}

// ListGroupPricingSummaries resolves live summaries for all active Runway / Composite groups.
func (s *RunwayAutoPricingService) ListGroupPricingSummaries(ctx context.Context, groups []Group) map[int64]RunwayGroupPricingSnapshot {
	out := make(map[int64]RunwayGroupPricingSnapshot)
	for i := range groups {
		g := &groups[i]
		if g.Platform != PlatformRunway && g.Platform != PlatformComposite {
			continue
		}
		out[g.ID] = s.ResolveGroupPricing(ctx, g)
	}
	return out
}
