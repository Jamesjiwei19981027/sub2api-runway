//go:build unit

package service

import (
	"math"
	"testing"
	"time"
)

func TestEffectiveAccountBillingRateMultiplier_AppliesUpstreamPeakWhenSyncEnabled(t *testing.T) {
	rate := 0.06
	acc := &Account{
		ID:             1,
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		RateMultiplier: &rate,
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
			UpstreamBillingProbeExtraKey: map[string]any{
				"status": UpstreamBillingProbeStatusOK,
				"data": map[string]any{
					"resolved_rate_multiplier": 0.06,
					"peak_rate_enabled":        true,
					"peak_start":               "18:00",
					"peak_end":                 "23:00",
					"peak_rate_multiplier":     1.5,
					"timezone":                 "Asia/Shanghai",
				},
			},
		},
	}

	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load timezone: %v", err)
	}

	// 高峰时段（20:30）：应叠加 1.5x -> 0.06 * 1.5 = 0.09
	peakAt := time.Date(2026, 12, 9, 20, 30, 0, 0, loc)
	if got := EffectiveAccountBillingRateMultiplier(acc, peakAt); math.Abs(got-0.09) > 1e-6 {
		t.Fatalf("expected 0.09 during upstream peak, got %v", got)
	}

	// 平峰时段（10:00）：保持 0.06
	offPeakAt := time.Date(2026, 12, 9, 10, 0, 0, 0, loc)
	if got := EffectiveAccountBillingRateMultiplier(acc, offPeakAt); math.Abs(got-0.06) > 1e-6 {
		t.Fatalf("expected 0.06 during off-peak, got %v", got)
	}

	// 关闭自动同步时，完全尊重手工倍率，不擅自乘高峰因子
	acc.Extra[UpstreamBillingRateSyncEnabledExtraKey] = false
	if got := EffectiveAccountBillingRateMultiplier(acc, peakAt); math.Abs(got-0.06) > 1e-6 {
		t.Fatalf("expected manual rate 0.06 when sync disabled, got %v", got)
	}
}

func TestResolveUpstreamProbeResolvedRate(t *testing.T) {
	snap := &UpstreamBillingProbeSnapshot{
		Status: UpstreamBillingProbeStatusOK,
		Data: map[string]any{
			"resolved_rate_multiplier": 0.08,
		},
	}
	rate, ok := ResolveUpstreamProbeResolvedRate(snap)
	if !ok || math.Abs(rate-0.08) > 1e-6 {
		t.Fatalf("expected 0.08, got %v ok=%v", rate, ok)
	}

	failed := &UpstreamBillingProbeSnapshot{Status: UpstreamBillingProbeStatusFailed}
	if _, ok := ResolveUpstreamProbeResolvedRate(failed); ok {
		t.Fatalf("expected failed snapshot to return ok=false")
	}
}
