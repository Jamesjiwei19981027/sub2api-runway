package service

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type runwayAutoPricingSettingStub struct {
	SettingRepository
	mu   sync.Mutex
	data map[string]string
}

func (s *runwayAutoPricingSettingStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := s.data[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (s *runwayAutoPricingSettingStub) SetMultiple(_ context.Context, settings map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data == nil {
		s.data = make(map[string]string)
	}
	for k, v := range settings {
		s.data[k] = v
	}
	return nil
}

type runwayAutoPricingAccountStub struct {
	AccountRepository
	byGroup map[int64][]Account
}

func (r *runwayAutoPricingAccountStub) ListByGroup(_ context.Context, groupID int64) ([]Account, error) {
	src := r.byGroup[groupID]
	out := make([]Account, len(src))
	copy(out, src)
	return out, nil
}

func TestRunwayAutoPricing_ZeroConfigDefaultAndZeroMultiplier(t *testing.T) {
	settingRepo := &runwayAutoPricingSettingStub{}
	settingSvc := &SettingService{settingRepo: settingRepo}
	autoSvc := NewRunwayAutoPricingService(settingSvc, &runwayAutoPricingAccountStub{}, nil)

	// Brand-new group with NO static video_model_prices, arbitrary text rate 2.5x, legacy video multiplier 0.4x.
	group := &Group{
		ID:                   101,
		Name:                 "Zero Config Video",
		Platform:             PlatformRunway,
		Status:               StatusActive,
		RateMultiplier:       2.5,
		VideoRateIndependent: true,
		VideoRateMultiplier:  0.4,
	}
	snap := autoSvc.ResolveGroupPricing(context.Background(), group)
	require.True(t, snap.InheritedFromGlobal)
	require.Equal(t, RunwayPricingModeAutoCost, snap.EffectiveMode)
	require.Equal(t, "global_default", snap.CostSource)
	// Default global cost: $100 / 10,000 credits = $1.00 / 100 credits; markup 1.30x => $1.30 / 100 credits.
	require.InDelta(t, 1.00, snap.BaseCostPer100CreditsUSD, 1e-9)
	require.InDelta(t, 1.30, snap.EffectiveUSDPer100Credits, 1e-9)
	require.False(t, snap.IsBelowCost)
	require.InDelta(t, 23.1, snap.EstimatedMarginPercent, 0.2)

	// Seedance 2.5 720p 5s => 150 credits * $1.30/100 = $1.95, strictly 1.0x multiplier!
	videoSvc := &RunwayVideoService{}
	videoSvc.SetAutoPricingService(autoSvc)
	key := &APIKey{ID: 1, UserID: 2, GroupID: &group.ID, Group: group}

	quote, err := videoSvc.QuoteVideoRequest(context.Background(), key, RunwayCreateRequest{
		Model:           RunwayModelSeedance25,
		Resolution:      "720p",
		DurationSeconds: 5,
		Ratio:           "16:9",
	})
	require.NoError(t, err)
	require.Equal(t, RunwayPricingModeAutoCost, quote.PricingSource)
	require.InDelta(t, 1.30, quote.USDPer100Credits, 1e-9)
	require.InDelta(t, 1.0, quote.EffectiveMultiplier, 1e-9)
	require.InDelta(t, 1.95, quote.EstimatedActualCostUSD, 1e-9)
	require.Equal(t, 150, quote.UpstreamCredits)

	// Fractional credits/s (Kling 4.0 720p = 15.8 credits/s * 3s = 47.4 -> 47 credits) uses exact integer credits!
	klingQuote, err := videoSvc.QuoteVideoRequest(context.Background(), key, RunwayCreateRequest{
		Model:           RunwayModelKling4,
		Resolution:      "720p",
		DurationSeconds: 3,
		Ratio:           "16:9",
	})
	require.NoError(t, err)
	require.Equal(t, 47, klingQuote.UpstreamCredits)
	require.InDelta(t, 0.611, klingQuote.EstimatedActualCostUSD, 1e-9)

	// ListVideoPricingForKey exposes ALL 41 Runway models even with empty video_model_prices.
	catalog, err := videoSvc.ListVideoPricingForKey(context.Background(), key)
	require.NoError(t, err)
	require.Len(t, catalog.Models, len(AllRunwayModelSpecs()))
	require.InDelta(t, 1.0, catalog.EffectiveVideoMultiplier, 1e-9)
	require.InDelta(t, 1.30, catalog.USDPer100Credits, 1e-9)
}

func TestRunwayAutoPricing_PoolFiltersDeadAccountsAndDetectsCostAnomalyAndCapsPoison(t *testing.T) {
	settingRepo := &runwayAutoPricingSettingStub{}
	settingSvc := &SettingService{settingRepo: settingRepo}
	accountRepo := &runwayAutoPricingAccountStub{
		byGroup: map[int64][]Account{
			202: {
				// Active healthy account: $80 / 10,000 credits = $0.80 / 100 credits
				{
					ID:          1,
					Name:        "healthy-cheap",
					Platform:    PlatformRunway,
					Status:      StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 80.0, "total_credits": 10000},
						RunwayMetadataExtraKey:  map[string]any{"credits_remaining": 4500},
					},
				},
				// Exhausted expensive account (credits_remaining = 0): MUST be excluded!
				{
					ID:          2,
					Name:        "exhausted-expensive",
					Platform:    PlatformRunway,
					Status:      StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 300.0, "total_credits": 10000},
						RunwayMetadataExtraKey:  map[string]any{"credits_remaining": 0},
					},
				},
				// Disabled expensive account: MUST be excluded!
				{
					ID:          3,
					Name:        "disabled-expensive",
					Platform:    PlatformRunway,
					Status:      StatusDisabled,
					Schedulable: false,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 500.0, "total_credits": 10000},
					},
				},
				// Active normal account: $95 / 10,000 credits = $0.95 / 100 credits (no cached credits yet -> still included)
				{
					ID:          4,
					Name:        "healthy-normal",
					Platform:    PlatformRunway,
					Status:      StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 95.0, "total_credits": 10000},
					},
				},
			},
		},
	}

	autoSvc := NewRunwayAutoPricingService(settingSvc, accountRepo, nil)
	group := &Group{ID: 202, Name: "Runway Pool", Platform: PlatformRunway, Status: StatusActive}

	detail := autoSvc.GetGroupPricingDetail(context.Background(), group)
	require.Equal(t, "group_accounts", detail.Snapshot.CostSource)
	require.Equal(t, 2, detail.Snapshot.ActiveAccountCount)
	require.Equal(t, 4, detail.Snapshot.TotalRunwayAccountCount)
	// Max active cost = $0.95 / 100 credits -> * 1.30 = $1.235 -> roundUp($0.05) = $1.25 / 100 credits!
	require.InDelta(t, 0.95, detail.Snapshot.BaseCostPer100CreditsUSD, 1e-9)
	require.InDelta(t, 1.235, detail.Snapshot.RawUSDPer100Credits, 1e-9)
	require.InDelta(t, 1.25, detail.Snapshot.EffectiveUSDPer100Credits, 1e-9)
	require.False(t, detail.Snapshot.HasCostAnomaly)

	// Switch to avg aggregation + max cap guardrail ($1.10 cap), then inject a typo poison account ($800 / 10,000)!
	require.NoError(t, autoSvc.SaveGroupPricingRule(context.Background(), 202, RunwayPricingRule{
		Mode:                RunwayPricingModeAutoCost,
		MarkupMultiplier:    1.30,
		CostAggregation:     RunwayCostAggregationMax,
		RoundingStepUSD100:  0.05,
		MinUSDPer100Credits: 1.00,
		MaxUSDPer100Credits: 2.00,
	}))
	accountRepo.byGroup[202] = append(accountRepo.byGroup[202], Account{
		ID:          5,
		Name:        "typo-poison",
		Platform:    PlatformRunway,
		Status:      StatusActive,
		Schedulable: true,
		Extra: map[string]any{
			RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 800.0, "total_credits": 10000},
		},
	})
	autoSvc.InvalidateAll()

	poisoned := autoSvc.GetGroupPricingDetail(context.Background(), group)
	require.True(t, poisoned.Snapshot.HasCostAnomaly)
	// Cap guardrail keeps public selling price bounded at $2.00 instead of jumping to $10.40!
	require.InDelta(t, 2.00, poisoned.Snapshot.EffectiveUSDPer100Credits, 1e-9)
}

func TestRunwayAutoPricing_SparseOverrideAndFixedZeroInternalTestGroup(t *testing.T) {
	settingRepo := &runwayAutoPricingSettingStub{}
	settingSvc := &SettingService{settingRepo: settingRepo}
	autoSvc := NewRunwayAutoPricingService(settingSvc, &runwayAutoPricingAccountStub{}, nil)

	// Promo override on HappyWan 720p only; everything else auto-cost.
	group := &Group{
		ID:       303,
		Name:     "Promo Group",
		Platform: PlatformRunway,
		Status:   StatusActive,
		VideoModelPrices: NormalizeVideoModelPrices(map[string]map[string]float64{
			VideoPriceFamilyRunwayHappyWan: {"720p": 0.15},
		}),
	}
	videoSvc := &RunwayVideoService{}
	videoSvc.SetAutoPricingService(autoSvc)
	key := &APIKey{ID: 1, UserID: 2, GroupID: &group.ID, Group: group}

	// HappyWan 720p hits promo override ($0.15/s * 5s = $0.75)
	promoQuote, err := videoSvc.QuoteVideoRequest(context.Background(), key, RunwayCreateRequest{
		Model: RunwayModelHappyWan, Resolution: "720p", DurationSeconds: 5, Ratio: "16:9",
	})
	require.NoError(t, err)
	require.Equal(t, "model_override", promoQuote.PricingSource)
	require.InDelta(t, 0.75, promoQuote.EstimatedActualCostUSD, 1e-9)

	// HappyWan 1080p (not overridden) automatically falls back to auto_cost!
	autoQuote, err := videoSvc.QuoteVideoRequest(context.Background(), key, RunwayCreateRequest{
		Model: RunwayModelHappyWan, Resolution: "1080p", DurationSeconds: 5, Ratio: "16:9",
	})
	require.NoError(t, err)
	require.Equal(t, RunwayPricingModeAutoCost, autoQuote.PricingSource)
	require.Greater(t, autoQuote.EstimatedActualCostUSD, 0.0)

	// Fixed $0.00/100 credits supports free internal testing group cleanly without multipliers.
	require.NoError(t, autoSvc.SaveGroupPricingRule(context.Background(), 303, RunwayPricingRule{
		Mode:                  RunwayPricingModeFixedCredit,
		FixedUSDPer100Credits: 0,
	}))
	group.VideoModelPrices = StripRunwayOverrides(group.VideoModelPrices)
	freeQuote, err := videoSvc.QuoteVideoRequest(context.Background(), key, RunwayCreateRequest{
		Model: RunwayModelSeedance25, Resolution: "720p", DurationSeconds: 5, Ratio: "16:9",
	})
	require.NoError(t, err)
	require.Equal(t, RunwayPricingModeFixedCredit, freeQuote.PricingSource)
	require.InDelta(t, 0.0, freeQuote.EstimatedActualCostUSD, 1e-9)
}

func TestRunwayAutoPricing_RoundUpStepPrecision(t *testing.T) {
	// Floating point edge cases: 1.30 / 0.05 must stay 1.30, not jump to 1.35!
	require.InDelta(t, 1.30, roundUpByStep(1.30, 0.05), 1e-9)
	require.InDelta(t, 1.30, roundUpByStep(1.00*1.30, 0.05), 1e-9)
	require.InDelta(t, 1.35, roundUpByStep(1.301, 0.05), 1e-9)
	require.InDelta(t, 1.25, roundUpByStep(1.235, 0.05), 1e-9)
	require.InDelta(t, 1.235, roundUpByStep(1.235, 0), 1e-9)
}

func TestStripRunwayOverridesPreservesGrokVideoPrices(t *testing.T) {
	mixed := map[string]map[string]float64{
		VideoPriceFamilyRunwaySeedance25:   {"720p": 0.40},
		VideoPriceFamilyRunwayHappyWan:     {"720p": 0.25},
		VideoPriceFamilyGrokImagineVideo:   {"720p": 0.12},
		VideoPriceFamilyGrokImagineVideo15: {"1080p": 0.22},
	}
	stripped := StripRunwayOverrides(mixed)
	require.Len(t, stripped, 2)
	require.InDelta(t, 0.12, stripped[VideoPriceFamilyGrokImagineVideo]["720p"], 1e-9)
	require.InDelta(t, 0.22, stripped[VideoPriceFamilyGrokImagineVideo15]["1080p"], 1e-9)
}

type runwayPlazaStubChannelRepo struct {
	ChannelRepository
}

func (r *runwayPlazaStubChannelRepo) ListAll(_ context.Context) ([]Channel, error) {
	return nil, nil
}

type runwayPlazaStubGroupRepo struct {
	GroupRepository
	groups []Group
}

func (r *runwayPlazaStubGroupRepo) ListActive(_ context.Context) ([]Group, error) {
	out := make([]Group, len(r.groups))
	copy(out, r.groups)
	return out, nil
}

func TestRunwayAutoPricing_EndToEndPlazaInvalidationAndConcurrentSafety(t *testing.T) {
	settingRepo := &runwayAutoPricingSettingStub{}
	settingSvc := &SettingService{settingRepo: settingRepo}
	accountRepo := &runwayAutoPricingAccountStub{
		byGroup: map[int64][]Account{
			404: {
				{
					ID:          1,
					Name:        "rw-live-1",
					Platform:    PlatformRunway,
					Status:      StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 100.0, "total_credits": 10000},
					},
				},
			},
		},
	}
	autoSvc := NewRunwayAutoPricingService(settingSvc, accountRepo, nil)
	groups := []Group{
		{
			ID:               404,
			Name:             "Zero-Table Public Video",
			Platform:         PlatformRunway,
			Status:           StatusActive,
			SubscriptionType: SubscriptionTypeStandard,
			RateMultiplier:   2.5, // Legacy text multiplier must NOT affect Runway Plaza or public pricing!
		},
		{
			ID:               405,
			Name:             "Exclusive Internal Free",
			Platform:         PlatformRunway,
			Status:           StatusActive,
			SubscriptionType: SubscriptionTypeStandard,
			IsExclusive:      true,
		},
	}
	require.NoError(t, autoSvc.SaveGroupPricingRule(context.Background(), 405, RunwayPricingRule{
		Mode:                  RunwayPricingModeFixedCredit,
		FixedUSDPer100Credits: 0,
	}))

	plazaSvc := NewModelPlazaService(&runwayPlazaStubChannelRepo{}, &runwayPlazaStubGroupRepo{groups: groups}, nil, nil, nil)
	plazaSvc.SetRunwayAutoPricingService(autoSvc)

	// 1. Zero-config Runway group appears in Model Plaza with flat 1x pricing ($1.30/100 credits -> Seedance 2.5 720p = 30 * 0.013 = $0.39/s).
	plazaGroups, err := plazaSvc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, plazaGroups, 2)
	var pubPlaza *PlazaGroup
	for i := range plazaGroups {
		if plazaGroups[i].ID == 404 {
			pubPlaza = &plazaGroups[i]
		}
	}
	require.NotNil(t, pubPlaza)
	require.InDelta(t, 1.0, pubPlaza.RateMultiplier, 1e-9)
	require.True(t, pubPlaza.VideoRateIndependent)
	require.InDelta(t, 1.0, pubPlaza.VideoRateMultiplier, 1e-9)
	require.Len(t, pubPlaza.Models, len(AllRunwayModelSpecs()))

	// 2. Public video pricing reflects $0.39/s and NEVER leaks exclusive group's $0.00/s!
	pubPricing := plazaSvc.ListPublicVideoPricing(context.Background())
	require.InDelta(t, 0.39, pubPricing[RunwayModelSeedance25]["720p"], 1e-9)

	// 3. Updating global markup from 1.30x -> 1.50x immediately invalidates Plaza public cache (0 delay)!
	_, err = autoSvc.UpdateGlobalPricingRule(context.Background(), RunwayPricingRule{
		Mode:               RunwayPricingModeAutoCost,
		MarkupMultiplier:   1.50,
		CostAggregation:    RunwayCostAggregationMax,
		RoundingStepUSD100: 0.05,
	}, nil, nil)
	require.NoError(t, err)
	pubPricingAfter := plazaSvc.ListPublicVideoPricing(context.Background())
	// 30 credits/s * $1.50/100 = $0.45/s
	require.InDelta(t, 0.45, pubPricingAfter[RunwayModelSeedance25]["720p"], 1e-9)

	// 4. Concurrent reads + invalidations stay race-free.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%4 == 0 {
				autoSvc.InvalidateGroup(404)
			}
			snap := autoSvc.ResolveGroupPricing(context.Background(), &groups[0])
			require.InDelta(t, 1.50, snap.EffectiveUSDPer100Credits, 1e-9)
		}(i)
	}
	wg.Wait()
}

func TestRunwayAutoPricing_Non10kMixedCreditPoolsAndDecimalFixedPrice(t *testing.T) {
	settingRepo := &runwayAutoPricingSettingStub{}
	settingSvc := &SettingService{settingRepo: settingRepo}
	accountRepo := &runwayAutoPricingAccountStub{
		byGroup: map[int64][]Account{
			505: {
				// Standard small account: 625 credits for $15 => $0.024 / credit => $2.40 / 100 credits ($240 / 10k)
				{
					ID:          1,
					Name:        "std-625",
					Platform:    PlatformRunway,
					Status:      StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 15.0, "total_credits": 625},
						RunwayMetadataExtraKey:  map[string]any{"credits_remaining": 400},
					},
				},
				// Pro medium account: 2,250 credits for $35 => $0.015556 / credit => $1.5556 / 100 credits ($155.56 / 10k)
				{
					ID:          2,
					Name:        "pro-2250",
					Platform:    PlatformRunway,
					Status:      StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 35.0, "total_credits": 2250},
						RunwayMetadataExtraKey:  map[string]any{"credits_remaining": 1800},
					},
				},
				// Enterprise large account: 50,000 credits for $400 => $0.008 / credit => $0.80 / 100 credits ($80 / 10k)
				{
					ID:          3,
					Name:        "ent-50000",
					Platform:    PlatformRunway,
					Status:      StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 400.0, "total_credits": 50000},
						RunwayMetadataExtraKey:  map[string]any{"credits_remaining": 42000},
					},
				},
				// Exhausted pricey account (0 credits): MUST be excluded from pool cost!
				{
					ID:          4,
					Name:        "exhausted-999",
					Platform:    PlatformRunway,
					Status:      StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 999.0, "total_credits": 1000},
						RunwayMetadataExtraKey:  map[string]any{"credits_remaining": 0},
					},
				},
			},
		},
	}

	autoSvc := NewRunwayAutoPricingService(settingSvc, accountRepo, nil)
	group := &Group{ID: 505, Name: "Mixed Size Pool", Platform: PlatformRunway, Status: StatusActive}

	// 1. Default max aggregation: max(2.40, 1.5556, 0.80) = 2.40/100 ($240/10k).
	// 2.40 * 1.30 = 3.12 -> step 0.05 => $3.15/100 ($315/10k).
	detailMax := autoSvc.GetGroupPricingDetail(context.Background(), group)
	require.Equal(t, 3, detailMax.Snapshot.ActiveAccountCount)
	require.Equal(t, 4, detailMax.Snapshot.TotalRunwayAccountCount)
	require.InDelta(t, 2.40, detailMax.Snapshot.BaseCostPer100CreditsUSD, 1e-4)
	require.InDelta(t, 3.15, detailMax.Snapshot.EffectiveUSDPer100Credits, 1e-4)
	require.False(t, detailMax.Snapshot.IsBelowCost)

	// 2. Switch to avg aggregation: avg(0.024, 0.015556, 0.008) = 0.015852 -> $1.5852/100 ($158.52/10k).
	// 1.5852 * 1.30 = 2.06076 -> step 0.05 => $2.10/100 ($210/10k).
	err := autoSvc.SaveGroupPricingRule(context.Background(), 505, RunwayPricingRule{
		Mode:               RunwayPricingModeAutoCost,
		MarkupMultiplier:   1.30,
		CostAggregation:    RunwayCostAggregationAvg,
		RoundingStepUSD100: 0.05,
	})
	require.NoError(t, err)
	snapAvg := autoSvc.ResolveGroupPricing(context.Background(), group)
	require.InDelta(t, 1.5852, snapAvg.BaseCostPer100CreditsUSD, 1e-4)
	require.InDelta(t, 2.10, snapAvg.EffectiveUSDPer100Credits, 1e-4)

	// 3. Switch to decimal fixed selling price: $488.50 / 10,000 credits => $4.885 / 100 credits.
	err = autoSvc.SaveGroupPricingRule(context.Background(), 505, RunwayPricingRule{
		Mode:                  RunwayPricingModeFixedCredit,
		FixedUSDPer100Credits: 4.885,
	})
	require.NoError(t, err)
	snapFixed := autoSvc.ResolveGroupPricing(context.Background(), group)
	require.Equal(t, RunwayPricingModeFixedCredit, snapFixed.EffectiveMode)
	require.InDelta(t, 4.885, snapFixed.EffectiveUSDPer100Credits, 1e-6)
	// Seedance 2.5 720p 5s = 150 credits * 4.885 / 100 = $7.3275 (zero multiplier, exact decimal).
	charge, err := ResolveRunwayChargeWithSnapshot(group, RunwayCreateRequest{
		Model:           RunwayModelSeedance25,
		Resolution:      "720p",
		DurationSeconds: 5,
	}, &snapFixed)
	require.NoError(t, err)
	require.InDelta(t, 7.3275, charge.TotalCost, 1e-6)
	require.InDelta(t, 1.0, charge.Multiplier, 1e-9)
}
