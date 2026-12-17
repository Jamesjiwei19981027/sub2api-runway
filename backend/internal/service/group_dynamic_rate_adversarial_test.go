package service

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

// ============================================================================
// Adversarial Round 1: Malicious / Spoofed / Extreme Upstream Payloads & Fuzz
// ============================================================================

func TestAdversarialR1_NewAPIProbe_HostilePayloadsAndOutlierRecovery(t *testing.T) {
	cases := []struct {
		name         string
		tokenStatus  int
		tokenBody    string
		dashStatus   int
		dashBody     string
		expectStatus string
	}{
		{
			name:         "negative total_used rejected",
			tokenStatus:  http.StatusOK,
			tokenBody:    `{"code":true,"data":{"total_used":-50000}}`,
			dashStatus:   http.StatusNotFound,
			dashBody:     `{}`,
			expectStatus: UpstreamBillingProbeStatusUnsupported,
		},
		{
			name:         "code false rejected",
			tokenStatus:  http.StatusOK,
			tokenBody:    `{"code":false,"data":{"total_used":50000}}`,
			dashStatus:   http.StatusNotFound,
			dashBody:     `{}`,
			expectStatus: UpstreamBillingProbeStatusUnsupported,
		},
		{
			name:         "cloudflare html challenge falls back safely to unsupported",
			tokenStatus:  http.StatusForbidden,
			tokenBody:    `<html><body>Just a moment...</body></html>`,
			dashStatus:   http.StatusForbidden,
			dashBody:     `<html><body>Blocked</body></html>`,
			expectStatus: UpstreamBillingProbeStatusUnsupported,
		},
		{
			name:         "oversized body rejected safely",
			tokenStatus:  http.StatusOK,
			tokenBody:    `{"code":true,"data":{"name":"` + strings.Repeat("A", upstreamBillingProbeMaxBodyBytes+2048) + `","total_used":100}}`,
			dashStatus:   http.StatusNotFound,
			dashBody:     `{}`,
			expectStatus: UpstreamBillingProbeStatusUnsupported,
		},
	}

	for idx, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &upstreamBillingProbeAccountRepo{}
			initRate := 0.08
			acc := &Account{
				ID:             int64(800 + idx),
				Name:           tc.name,
				Platform:       PlatformOpenAI,
				Type:           AccountTypeAPIKey,
				Status:         StatusActive,
				RateMultiplier: &initRate,
				Credentials:    map[string]any{"api_key": "sk-adv", "base_url": "https://hostile.example.com/v1"},
				Extra: map[string]any{
					UpstreamBillingProbeEnabledExtraKey:    true,
					UpstreamBillingRateSyncEnabledExtraKey: true,
				},
			}
			require.NoError(t, repo.Create(context.Background(), acc))

			httpStub := &routedProbeHTTPStub{
				handler: func(req *http.Request) (*http.Response, error) {
					switch req.URL.Path {
					case "/v1/sub2api/billing":
						return jsonHTTPResp(http.StatusNotFound, `{"error":"no"}`), nil
					case "/api/usage/token":
						return jsonHTTPResp(tc.tokenStatus, tc.tokenBody), nil
					case "/v1/dashboard/billing/usage":
						return jsonHTTPResp(tc.dashStatus, tc.dashBody), nil
					default:
						return jsonHTTPResp(http.StatusNotFound, `{}`), nil
					}
				},
			}
			testSvc := NewAccountTestService(repo, nil, nil, nil, nil, httpStub, &config.Config{}, nil)
			svc := NewUpstreamBillingProbeService(repo, testSvc, nil)
			svc.SetUsageLogRepo(&newAPIProbeUsageStatsStub{})

			snap, err := svc.ProbeAccount(context.Background(), acc.ID)
			require.NoError(t, err)
			require.Equal(t, tc.expectStatus, snap.Status)

			stored, _ := repo.GetByID(context.Background(), acc.ID)
			require.InDelta(t, initRate, stored.BillingRateMultiplier(), 1e-9)
		})
	}

	// Outlier (>100x from shared external key) MUST NOT corrupt rate AND MUST advance anchor so next window recovers!
	t.Run("shared key outlier rejected and anchor recovers next cycle", func(t *testing.T) {
		repo := &upstreamBillingProbeAccountRepo{}
		initRate := 0.052
		acc := &Account{
			ID:             850,
			Name:           "shared-key-outlier",
			Platform:       PlatformOpenAI,
			Type:           AccountTypeAPIKey,
			Status:         StatusActive,
			RateMultiplier: &initRate,
			Credentials:    map[string]any{"api_key": "sk-outlier", "base_url": "https://relay.example.com/v1"},
			Extra: map[string]any{
				UpstreamBillingProbeEnabledExtraKey:    true,
				UpstreamBillingRateSyncEnabledExtraKey: true,
			},
		}
		require.NoError(t, repo.Create(context.Background(), acc))

		usedQuota := 100000.0
		httpStub := &routedProbeHTTPStub{
			handler: func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/api/usage/token" {
					return jsonHTTPResp(http.StatusOK, fmt.Sprintf(`{"code":true,"data":{"total_used":%.0f}}`, usedQuota)), nil
				}
				return jsonHTTPResp(http.StatusNotFound, `{}`), nil
			},
		}
		usageStub := &newAPIProbeUsageStatsStub{}
		testSvc := NewAccountTestService(repo, nil, nil, nil, nil, httpStub, &config.Config{}, nil)
		svc := NewUpstreamBillingProbeService(repo, testSvc, nil)
		svc.SetUsageLogRepo(usageStub)
		now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
		svc.now = func() time.Time { return now }

		// 1. Anchor at $0.20
		_, err := svc.ProbeAccount(context.Background(), acc.ID)
		require.NoError(t, err)

		// 2. External script burns $500 while Sub2API only sent $0.10 -> rawRate = 5000x (> 100x cap)!
		now = now.Add(5 * time.Minute)
		usedQuota += 500.0 * newAPIQuotaUnitsPerUSD
		usageStub.stats = &usagestats.UsageStats{TotalRequests: 2, TotalCost: 0.10}
		snapOutlier, err := svc.ProbeAccount(context.Background(), acc.ID)
		require.NoError(t, err)
		require.Nil(t, snapOutlier.SyncedRateMultiplier)
		require.Equal(t, true, snapOutlier.Data["newapi_last_outlier_rejected"])
		stored, _ := repo.GetByID(context.Background(), acc.ID)
		require.InDelta(t, 0.052, stored.BillingRateMultiplier(), 1e-9)

		// 3. Next cycle: dedicated traffic resumes ($1.00 local, $0.13 upstream) -> MUST recover cleanly!
		now = now.Add(5 * time.Minute)
		usedQuota += 0.13 * newAPIQuotaUnitsPerUSD
		usageStub.stats = &usagestats.UsageStats{TotalRequests: 4, TotalCost: 1.00}
		snapRecover, err := svc.ProbeAccount(context.Background(), acc.ID)
		require.NoError(t, err)
		require.NotNil(t, snapRecover.SyncedRateMultiplier)
		require.InDelta(t, 0.13, *snapRecover.SyncedRateMultiplier, 1e-6)
		stored, _ = repo.GetByID(context.Background(), acc.ID)
		require.InDelta(t, 0.13, stored.BillingRateMultiplier(), 1e-6)

		// 4. Counter reset (upstream drops usedQuota to 0) -> resets anchor cleanly without zeroing rate!
		now = now.Add(5 * time.Minute)
		usedQuota = 0
		snapReset, err := svc.ProbeAccount(context.Background(), acc.ID)
		require.NoError(t, err)
		require.Nil(t, snapReset.SyncedRateMultiplier)
		stored, _ = repo.GetByID(context.Background(), acc.ID)
		require.InDelta(t, 0.13, stored.BillingRateMultiplier(), 1e-6)
	})
}

func TestAdversarialR1_ConfigValidationFuzzAndExtremeNumbers(t *testing.T) {
	badConfigs := []GroupDynamicRateConfig{
		{Enabled: true, UpstreamAggregation: "median", MarkupMultiplier: 1.5, MinRate: 0.1, MaxRate: 0.5},
		{Enabled: true, MarkupMultiplier: math.NaN(), MinRate: 0.1, MaxRate: 0.5},
		{Enabled: true, MarkupMultiplier: math.Inf(1), MinRate: 0.1, MaxRate: 0.5},
		{Enabled: true, MarkupMultiplier: 0.9, MinRate: 0.1, MaxRate: 0.5},  // < 1.0 would guarantee loss
		{Enabled: true, MarkupMultiplier: 15.0, MinRate: 0.1, MaxRate: 0.5}, // > 10.0
		{Enabled: true, MarkupMultiplier: 1.5, VIPMinMarkup: 0.8, MinRate: 0.1, MaxRate: 0.5},
		{Enabled: true, MarkupMultiplier: 1.5, VIPMinMarkup: math.NaN(), MinRate: 0.1, MaxRate: 0.5},
		{Enabled: true, MarkupMultiplier: 1.5, MinRate: 0, MaxRate: 0.5},
		{Enabled: true, MarkupMultiplier: 1.5, MinRate: 0.6, MaxRate: 0.5},   // min > max
		{Enabled: true, MarkupMultiplier: 1.5, MinRate: 0.1, MaxRate: 150.0}, // > 100
		{Enabled: true, MarkupMultiplier: 1.5, MinRate: 0.1, MaxRate: 0.5, Step: -0.01},
		{Enabled: true, MarkupMultiplier: 1.5, MinRate: 0.1, MaxRate: 0.5, Step: 5.0},
		{Enabled: true, MarkupMultiplier: 1.5, MinRate: 0.1, MaxRate: 0.5, MinChangePercent: -1},
		{Enabled: true, MarkupMultiplier: 1.5, MinRate: 0.1, MaxRate: 0.5, CooldownMinutes: -5},
		{Enabled: true, MarkupMultiplier: 1.5, MinRate: 0.1, MaxRate: 0.5, ConfirmCycles: 99},
	}
	for i, cfg := range badConfigs {
		_, err := NormalizeAndValidateGroupDynamicRateConfig(cfg)
		require.Error(t, err, "bad config #%d should fail validation", i)
	}

	// Target calculation must never return NaN/Inf/negative on degenerate upstream inputs.
	validCfg, err := NormalizeAndValidateGroupDynamicRateConfig(GroupDynamicRateConfig{
		Enabled: true, MarkupMultiplier: 1.5, VIPMinMarkup: 1.15, MinRate: 0.1, MaxRate: 0.35, Step: 0.01,
	})
	require.NoError(t, err)
	for _, badRef := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		target, vip := ComputeGroupDynamicRateTarget(validCfg, badRef)
		require.Equal(t, 0.0, target)
		require.Equal(t, 0.0, vip)
	}
}

// ============================================================================
// Adversarial Round 2: Flapping, Cooldown/Confirm, VIP Boundaries & 50-Way Race
// ============================================================================

func TestAdversarialR2_FlappingProtection_Cooldown_ConfirmCycles_VIPTightening_AndEventCap(t *testing.T) {
	settingRepo := &dynamicRateSettingRepoStub{}
	groupRepo := &dynamicRateGroupRepoStub{
		groups: map[int64]*Group{
			60: {
				ID:               60,
				Name:             "Flapping Guard Group",
				Platform:         PlatformOpenAI,
				Status:           StatusActive,
				SubscriptionType: SubscriptionTypeStandard,
				RateMultiplier:   0.10,
			},
		},
	}
	upRate := 0.052
	acc := &Account{
		ID:             601,
		Name:           "flapper",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &upRate,
	}
	accountRepo := &dynamicRateAccountRepoStub{byGroup: map[int64][]*Account{60: {acc}}}
	svc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, nil, nil)
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	// Configure ConfirmCycles=2, CooldownMinutes=10
	_, err := svc.SaveGroupConfig(context.Background(), 60, GroupDynamicRateConfig{
		Enabled:             true,
		UpstreamAggregation: "max",
		MarkupMultiplier:    1.5,
		VIPMinMarkup:        1.15,
		MinRate:             0.10,
		MaxRate:             0.50,
		Step:                0.01,
		MinChangePercent:    3,
		CooldownMinutes:     10,
		ConfirmCycles:       2,
	}, true)
	require.NoError(t, err)
	require.InDelta(t, 0.10, groupRepo.groups[60].RateMultiplier, 1e-9)

	// Cycle 1: upstream spikes to 0.130 -> confirm count = 1 (< 2) -> group stays 0.10,
	// and VIPFloorForGroup tightens immediately up to group's public 0.10 (never exceeding regular users!)
	now = now.Add(15 * time.Minute)
	spike := 0.130
	acc.RateMultiplier = &spike
	require.NoError(t, svc.EvaluateAll(context.Background(), "auto"))
	require.InDelta(t, 0.10, groupRepo.groups[60].RateMultiplier, 1e-9)
	require.InDelta(t, 0.10, svc.VIPFloorForGroup(60), 1e-9)

	// Billing resolver applies VIP floor 0.10, while user-facing APIKeyService keeps showing VIP's configured 0.05!
	vipRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{60: 0.05}}
	vipResolver := newUserGroupRateResolver(vipRepo, nil, time.Minute, nil, "service.test")
	vipResolver.SetVIPFloorProvider(svc)
	require.InDelta(t, 0.10, vipResolver.Resolve(context.Background(), 7, 60, 0.10), 1e-9)
	apiKeySvc := &APIKeyService{userGroupRateRepo: vipRepo}
	userRatesPending, err := apiKeySvc.GetUserGroupRates(context.Background(), 7)
	require.NoError(t, err)
	require.InDelta(t, 0.05, userRatesPending[60], 1e-9)

	// High-custom-rate user (0.30 > group 0.10) is NEVER downgraded!
	highRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{60: 0.30}}
	highResolver := newUserGroupRateResolver(highRepo, nil, time.Minute, nil, "service.test")
	highResolver.SetVIPFloorProvider(svc)
	require.InDelta(t, 0.30, highResolver.Resolve(context.Background(), 8, 60, 0.10), 1e-9)

	// Explicitly 0x (free internal/test user) MUST remain 0x in both billing and APIKeyService!
	freeRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{60: 0.0}}
	freeResolver := newUserGroupRateResolver(freeRepo, nil, time.Minute, nil, "service.test")
	freeResolver.SetVIPFloorProvider(svc)
	require.Equal(t, 0.0, freeResolver.Resolve(context.Background(), 9, 60, 0.20))
	freeKeySvc := &APIKeyService{userGroupRateRepo: freeRepo}
	freeKeySvc.SetDynamicVIPFloorProvider(svc)
	freeRates, err := freeKeySvc.GetUserGroupRates(context.Background(), 9)
	require.NoError(t, err)
	require.Equal(t, 0.0, freeRates[60])

	// Cycle 2: upstream stays 0.130 -> confirm count = 2 -> live billing rate updates to 0.20 (static display stays 0.10), VIP floor = 0.15!
	now = now.Add(1 * time.Minute)
	require.NoError(t, svc.EvaluateAll(context.Background(), "auto"))
	require.InDelta(t, 0.10, groupRepo.groups[60].RateMultiplier, 1e-9)
	require.InDelta(t, 0.20, svc.EffectiveRateForGroup(60, groupRepo.groups[60].RateMultiplier), 1e-9)
	require.InDelta(t, 0.15, svc.VIPFloorForGroup(60), 1e-9)
	require.InDelta(t, 0.15, vipResolver.Resolve(context.Background(), 7, 60, 0.10), 1e-9)

	// Immediately 2 minutes later (within 10-min cooldown), upstream drops back to 0.052 -> blocked by cooldown!
	now = now.Add(2 * time.Minute)
	drop := 0.052
	acc.RateMultiplier = &drop
	require.NoError(t, svc.EvaluateAll(context.Background(), "auto"))
	require.InDelta(t, 0.10, groupRepo.groups[60].RateMultiplier, 1e-9)
	require.InDelta(t, 0.20, svc.EffectiveRateForGroup(60, groupRepo.groups[60].RateMultiplier), 1e-9)

	// Event ring-buffer cap test: 35 manual syncs oscillating rates -> RecentEvents strictly <= 20!
	for i := 0; i < 35; i++ {
		now = now.Add(time.Minute)
		r := 0.10 + float64(i%2)*0.10
		acc.RateMultiplier = &r
		_, err := svc.SyncGroupNow(context.Background(), 60)
		require.NoError(t, err)
	}
	detail, err := svc.GetGroupDetail(context.Background(), 60)
	require.NoError(t, err)
	require.LessOrEqual(t, len(detail.State.RecentEvents), groupDynamicRateMaxRecentEvents)
}

func TestAdversarialR2_HighConcurrencyStress_NoPanicOrRace(t *testing.T) {
	settingRepo := &dynamicRateSettingRepoStub{}
	groupRepo := &dynamicRateGroupRepoStub{
		groups: map[int64]*Group{
			70: {
				ID:               70,
				Name:             "Concurrent Stress Group",
				Platform:         PlatformOpenAI,
				Status:           StatusActive,
				SubscriptionType: SubscriptionTypeStandard,
				RateMultiplier:   0.10,
			},
		},
	}
	upRate := 0.12
	acc := &Account{
		ID:             701,
		Name:           "concurrent-acc",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &upRate,
	}
	accountRepo := &dynamicRateAccountRepoStub{byGroup: map[int64][]*Account{70: {acc}}}
	svc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, nil, nil)
	_, err := svc.SaveGroupConfig(context.Background(), 70, GroupDynamicRateConfig{
		Enabled: true, MarkupMultiplier: 1.5, VIPMinMarkup: 1.15, MinRate: 0.10, MaxRate: 0.50, Step: 0.01, ConfirmCycles: 1,
	}, true)
	require.NoError(t, err)

	vipRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{70: 0.08}}
	resolver := newUserGroupRateResolver(vipRepo, nil, time.Minute, nil, "service.test")
	resolver.SetVIPFloorProvider(svc)

	var wg sync.WaitGroup
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			ctx := context.Background()
			for i := 0; i < 10; i++ {
				switch (worker + i) % 5 {
				case 0:
					_ = svc.VIPFloorForGroup(70)
				case 1:
					_, _ = svc.GetPublicDynamicRates(ctx)
				case 2:
					_ = resolver.Resolve(ctx, int64(worker+1), 70, 0.18)
				case 3:
					RecordOpenAICachedTokensObservation(acc, 4096+(i%2), time.Now())
				case 4:
					svc.EvaluateForAccount(ctx, acc.ID)
				}
			}
		}(g)
	}
	wg.Wait()
}

// ============================================================================
// Adversarial Round 3: Full Zero-Manual-Intervention Chain (NewAPI -> Account -> Group -> Billing & Video)
// ============================================================================

func TestAdversarialR3_FullAutonomousChain_UpstreamChangeAutoPropagatesToGroupBillingAndVideo(t *testing.T) {
	// Shared account store backing BOTH UpstreamBillingProbeService AND GroupDynamicRateService!
	probeAccountRepo := &upstreamBillingProbeAccountRepo{}
	initRate := 0.052
	acc := &Account{
		ID:             901,
		Name:           "juxing-auto",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &initRate,
		Credentials: map[string]any{
			"api_key":  "sk-auto-live",
			"base_url": "https://token.stellaisle.com/v1",
		},
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
		},
	}
	require.NoError(t, probeAccountRepo.Create(context.Background(), acc))

	// Adapter exposing probeAccountRepo's live mutated account to GroupDynamicRateService.ListByGroup
	liveGroupAccounts := &liveAccountGroupRepoAdapter{inner: probeAccountRepo, groupID: 90, accountID: acc.ID}
	groupRepo := &dynamicRateGroupRepoStub{
		groups: map[int64]*Group{
			90: {
				ID:               90,
				Name:             "Autonomous Pool",
				Platform:         PlatformOpenAI,
				Status:           StatusActive,
				SubscriptionType: SubscriptionTypeStandard,
				RateMultiplier:   0.10,
				VideoModelPrices: NormalizeVideoModelPrices(map[string]map[string]float64{
					"happywan": {"720p": 0.20},
				}),
			},
		},
	}
	invalidator := &dynamicRateAuthInvalidatorStub{}
	settingRepo := &dynamicRateSettingRepoStub{}

	usedQuota := 1000000.0 // $2.00 initial
	httpStub := &routedProbeHTTPStub{
		handler: func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == "/api/usage/token" {
				return jsonHTTPResp(http.StatusOK, fmt.Sprintf(`{"code":true,"data":{"total_used":%.0f,"user_quota":{"total_available":50000000}}}`, usedQuota)), nil
			}
			return jsonHTTPResp(http.StatusNotFound, `{}`), nil
		},
	}
	usageStub := &newAPIProbeUsageStatsStub{}
	testSvc := NewAccountTestService(probeAccountRepo, nil, nil, nil, nil, httpStub, &config.Config{}, nil)
	probeSvc := NewUpstreamBillingProbeService(probeAccountRepo, testSvc, nil)
	probeSvc.SetUsageLogRepo(usageStub)

	now := time.Date(2026, 12, 17, 18, 0, 0, 0, time.UTC)
	probeSvc.now = func() time.Time { return now }

	vipRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{90: 0.08}}
	openAIGW := &OpenAIGatewayService{
		userGroupRateResolver: newUserGroupRateResolver(vipRepo, nil, 10*time.Minute, nil, "service.test"),
	}
	normalRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{}}
	normalGW := &OpenAIGatewayService{
		userGroupRateResolver: newUserGroupRateResolver(normalRepo, nil, 10*time.Minute, nil, "service.test"),
	}
	apiKeySvc := &APIKeyService{userGroupRateRepo: vipRepo}

	dynSvc := NewGroupDynamicRateService(settingRepo, groupRepo, liveGroupAccounts, invalidator, probeSvc)
	dynSvc.now = func() time.Time { return now }
	openAIGW.SetDynamicVIPFloorProvider(dynSvc)
	normalGW.SetDynamicVIPFloorProvider(dynSvc)
	apiKeySvc.SetDynamicVIPFloorProvider(dynSvc)
	probeSvc.SetOnAccountRateUpdated(func(ctx context.Context, accountID int64) {
		dynSvc.EvaluateForAccount(ctx, accountID)
	})
	videoSvc := &RunwayVideoService{gateway: openAIGW}

	// Admin configures dynamic rate ONCE. No further manual intervention from this point onward!
	_, err := dynSvc.SaveGroupConfig(context.Background(), 90, GroupDynamicRateConfig{
		Enabled:                 true,
		UpstreamAggregation:     "max",
		MarkupMultiplier:        1.5,
		VIPMinMarkup:            1.15,
		MinRate:                 0.10,
		MaxRate:                 0.40,
		Step:                    0.01,
		MinChangePercent:        3,
		CooldownMinutes:         0,
		ConfirmCycles:           1,
		AutoEnableAccountProbes: true,
	}, true)
	require.NoError(t, err)
	require.InDelta(t, 0.10, groupRepo.groups[90].RateMultiplier, 1e-9)

	// Step A: First scheduled probe anchors NewAPI spend.
	_, err = probeSvc.ProbeAccount(context.Background(), acc.ID)
	require.NoError(t, err)
	require.InDelta(t, 0.10, groupRepo.groups[90].RateMultiplier, 1e-9)

	// Step B: Upstream silently hikes rate from 0.052 -> 0.150!
	// Next scheduled probe runs -> ZERO human touch!
	now = now.Add(5 * time.Minute)
	usedQuota += 0.150 * newAPIQuotaUnitsPerUSD
	usageStub.stats = &usagestats.UsageStats{TotalRequests: 6, TotalCost: 1.00}
	_, err = probeSvc.ProbeAccount(context.Background(), acc.ID)
	require.NoError(t, err)

	// Assert EVERYTHING updated automatically without touching static display rate:
	// 1. Account rate_multiplier: 0.052 -> 0.150
	storedAcc, _ := probeAccountRepo.GetByID(context.Background(), acc.ID)
	require.InDelta(t, 0.150, storedAcc.BillingRateMultiplier(), 1e-6)
	// 2. Group static display rate stays 0.10, while live dynamic billing rate floats up to ceil(0.150 * 1.5, 0.01) = 0.23!
	liveGroup, _ := groupRepo.GetByID(context.Background(), 90)
	require.InDelta(t, 0.10, liveGroup.RateMultiplier, 1e-6)
	require.InDelta(t, 0.23, dynSvc.EffectiveRateForGroup(90, liveGroup.RateMultiplier), 1e-6)
	// 3. Regular user billing gets 0.23 immediately; VIP user billing gets floor 0.18 while user-facing API keeps static 0.08!
	require.InDelta(t, 0.23, normalGW.ResolveUserGroupRateMultiplier(context.Background(), 2, 90, liveGroup.RateMultiplier), 1e-6)
	require.InDelta(t, 0.18, dynSvc.VIPFloorForGroup(90), 1e-6)
	require.InDelta(t, 0.18, openAIGW.ResolveUserGroupRateMultiplier(context.Background(), 1, 90, liveGroup.RateMultiplier), 1e-6)
	userRates, err := apiKeySvc.GetUserGroupRates(context.Background(), 1)
	require.NoError(t, err)
	require.InDelta(t, 0.08, userRates[90], 1e-6)
	// 5. Video zero-charge quote is strictly flat 1.0x (isolated from text dynamic rate & VIP multipliers)!
	key := &APIKey{UserID: 1, GroupID: &liveGroup.ID, Group: liveGroup}
	quote, err := videoSvc.QuoteVideoRequest(context.Background(), key, RunwayCreateRequest{
		Model: "happywan", Resolution: "720p", DurationSeconds: 5, Ratio: "16:9",
	})
	require.NoError(t, err)
	require.True(t, quote.DryRun)
	require.False(t, quote.Billable)
	require.InDelta(t, 1.0, quote.EffectiveMultiplier, 1e-6)
	require.InDelta(t, 1.0, quote.EstimatedActualCostUSD, 1e-6)

	// Step C: Upstream drops rate back to 0.052 -> next probe auto-recovers billing back to static floor 0.10!
	now = now.Add(5 * time.Minute)
	usedQuota += 0.052 * newAPIQuotaUnitsPerUSD
	usageStub.stats = &usagestats.UsageStats{TotalRequests: 6, TotalCost: 1.00}
	_, err = probeSvc.ProbeAccount(context.Background(), acc.ID)
	require.NoError(t, err)

	liveGroupRecovered, _ := groupRepo.GetByID(context.Background(), 90)
	require.InDelta(t, 0.10, liveGroupRecovered.RateMultiplier, 1e-6)
	require.InDelta(t, 0.10, dynSvc.EffectiveRateForGroup(90, liveGroupRecovered.RateMultiplier), 1e-6)
	require.InDelta(t, 0.10, normalGW.ResolveUserGroupRateMultiplier(context.Background(), 2, 90, liveGroupRecovered.RateMultiplier), 1e-6)
	require.InDelta(t, 0.08, openAIGW.ResolveUserGroupRateMultiplier(context.Background(), 1, 90, liveGroupRecovered.RateMultiplier), 1e-6)
}

type liveAccountGroupRepoAdapter struct {
	AccountRepository
	inner     *upstreamBillingProbeAccountRepo
	groupID   int64
	accountID int64
}

func (a *liveAccountGroupRepoAdapter) ListByGroup(ctx context.Context, groupID int64) ([]Account, error) {
	if groupID != a.groupID {
		return nil, nil
	}
	acc, err := a.inner.GetByID(ctx, a.accountID)
	if err != nil {
		return nil, err
	}
	return []Account{*acc}, nil
}

func (a *liveAccountGroupRepoAdapter) UpdateExtra(ctx context.Context, id int64, updates map[string]any) error {
	return a.inner.UpdateExtra(ctx, id, updates)
}
