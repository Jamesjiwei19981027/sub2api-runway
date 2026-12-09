package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunwayCostBasisNormalizeAndResolve(t *testing.T) {
	globalCfg := RunwayGlobalCostConfig{
		DefaultAccountCostUSD:   100,
		DefaultTotalCredits:     10000,
		DefaultCostPerCreditUSD: 0.01,
	}

	// 1. Account without override falls back to global default ($0.01/credit).
	rate, source := ResolveRunwayCostPerCredit(&Account{Platform: PlatformRunway}, globalCfg)
	require.Equal(t, "global_default", source)
	require.InDelta(t, 0.01, rate, 1e-9)
	require.InDelta(t, 1.5, CalculateRunwayOwnCost(150, rate), 1e-9)

	// 2. Account with custom acquisition cost ($95 for 10,000 credits -> $0.0095/credit).
	extra, err := NormalizeRunwayCostBasisExtra(PlatformRunway, map[string]any{
		RunwayCostBasisExtraKey: map[string]any{
			"account_cost_usd": 95,
			"total_credits":    10000,
		},
	})
	require.NoError(t, err)
	rate, source = ResolveRunwayCostPerCredit(&Account{Platform: PlatformRunway, Extra: extra}, globalCfg)
	require.Equal(t, "account", source)
	require.InDelta(t, 0.0095, rate, 1e-9)
	require.InDelta(t, 1.425, CalculateRunwayOwnCost(150, rate), 1e-9)

	// 3. Zero-cost promotional account ($0 for 10,000 credits) is respected as $0 own cost.
	zeroExtra, err := NormalizeRunwayCostBasisExtra(PlatformRunway, map[string]any{
		RunwayCostBasisExtraKey: map[string]any{
			"account_cost_usd": 0,
			"total_credits":    10000,
		},
	})
	require.NoError(t, err)
	rate, source = ResolveRunwayCostPerCredit(&Account{Platform: PlatformRunway, Extra: zeroExtra}, globalCfg)
	require.Equal(t, "account", source)
	require.Equal(t, 0.0, rate)
	require.Equal(t, 0.0, CalculateRunwayOwnCost(150, rate))

	// 4. Clearing by passing nil removes override cleanly.
	cleared, err := NormalizeRunwayCostBasisExtra(PlatformRunway, map[string]any{
		RunwayCostBasisExtraKey: nil,
	})
	require.NoError(t, err)
	require.Nil(t, ParseRunwayCostBasisFromExtra(cleared))

	// 5. Invalid inputs return validation errors.
	_, err = NormalizeRunwayCostBasisExtra(PlatformRunway, map[string]any{
		RunwayCostBasisExtraKey: map[string]any{
			"account_cost_usd": -10,
			"total_credits":    10000,
		},
	})
	require.Error(t, err)
	_, err = NormalizeRunwayCostBasisExtra(PlatformRunway, map[string]any{
		RunwayCostBasisExtraKey: map[string]any{
			"account_cost_usd": 100,
			"total_credits":    0,
		},
	})
	require.Error(t, err)
}
