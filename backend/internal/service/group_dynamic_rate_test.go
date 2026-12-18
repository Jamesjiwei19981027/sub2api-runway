package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type dynamicRateSettingRepoStub struct {
	SettingRepository
	mu     sync.Mutex
	values map[string]string
}

func (r *dynamicRateSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func (r *dynamicRateSettingRepoStub) Set(_ context.Context, key, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.values == nil {
		r.values = make(map[string]string)
	}
	r.values[key] = value
	return nil
}

type dynamicRateGroupRepoStub struct {
	GroupRepository
	mu      sync.Mutex
	groups  map[int64]*Group
	updates int
}

func (r *dynamicRateGroupRepoStub) GetByID(_ context.Context, id int64) (*Group, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	g := r.groups[id]
	if g == nil {
		return nil, ErrGroupNotFound
	}
	cp := *g
	return &cp, nil
}

func (r *dynamicRateGroupRepoStub) Update(_ context.Context, group *Group) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *group
	r.groups[group.ID] = &cp
	r.updates++
	return nil
}

type dynamicRateAccountRepoStub struct {
	AccountRepository
	mu           sync.Mutex
	byGroup      map[int64][]*Account
	extraUpdates map[int64][]map[string]any
}

func (r *dynamicRateAccountRepoStub) ListByGroup(_ context.Context, groupID int64) ([]Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	src := r.byGroup[groupID]
	out := make([]Account, 0, len(src))
	for _, acc := range src {
		cp := *acc
		cp.Credentials = mergeMap(nil, acc.Credentials)
		cp.Extra = mergeMap(nil, acc.Extra)
		out = append(out, cp)
	}
	return out, nil
}

func (r *dynamicRateAccountRepoStub) UpdateExtra(_ context.Context, id int64, updates map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.extraUpdates == nil {
		r.extraUpdates = make(map[int64][]map[string]any)
	}
	r.extraUpdates[id] = append(r.extraUpdates[id], updates)
	for _, list := range r.byGroup {
		for _, acc := range list {
			if acc.ID == id {
				if acc.Extra == nil {
					acc.Extra = make(map[string]any)
				}
				for k, v := range updates {
					acc.Extra[k] = v
				}
			}
		}
	}
	return nil
}

type dynamicRateAuthInvalidatorStub struct {
	APIKeyAuthCacheInvalidator
	mu       sync.Mutex
	groupIDs []int64
}

func (i *dynamicRateAuthInvalidatorStub) InvalidateAuthCacheByGroupID(_ context.Context, groupID int64) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.groupIDs = append(i.groupIDs, groupID)
}

type dynamicRateUserGroupRatesRepoStub struct {
	UserGroupRateRepository
	mu    sync.Mutex
	rates map[int64]float64
}

func (r *dynamicRateUserGroupRatesRepoStub) GetByUserID(_ context.Context, _ int64) (map[int64]float64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[int64]float64, len(r.rates))
	for k, v := range r.rates {
		out[k] = v
	}
	return out, nil
}

func (r *dynamicRateUserGroupRatesRepoStub) GetByUserAndGroup(_ context.Context, _, groupID int64) (*float64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.rates[groupID]
	if !ok {
		return nil, nil
	}
	cp := v
	return &cp, nil
}

func TestComputeGroupDynamicRateTarget_ExactMathAndBounds(t *testing.T) {
	cfg, err := NormalizeAndValidateGroupDynamicRateConfig(GroupDynamicRateConfig{
		Enabled:             true,
		UpstreamAggregation: "max",
		MarkupMultiplier:    1.5,
		VIPMinMarkup:        1.15,
		MinRate:             0.10,
		MaxRate:             0.35,
		Step:                0.01,
		MinChangePercent:    3,
		CooldownMinutes:     5,
		ConfirmCycles:       1,
	})
	require.NoError(t, err)

	// Normal upstream 0.052 -> target 0.078 -> min 0.10; VIP floor 0.0598 -> 0.06
	target, vip := ComputeGroupDynamicRateTarget(cfg, 0.052)
	require.InDelta(t, 0.10, target, 1e-9)
	require.InDelta(t, 0.06, vip, 1e-9)

	// Upstream surges to 0.130 -> target 0.195 -> 0.20; VIP floor 0.1495 -> 0.15
	target, vip = ComputeGroupDynamicRateTarget(cfg, 0.130)
	require.InDelta(t, 0.20, target, 1e-9)
	require.InDelta(t, 0.15, vip, 1e-9)

	// Exact step multiple should NOT over-ceil (0.10 * 1.5 = 0.15, NOT 0.16)
	target, vip = ComputeGroupDynamicRateTarget(cfg, 0.10)
	require.InDelta(t, 0.15, target, 1e-9)
	require.InDelta(t, 0.12, vip, 1e-9) // 0.115 -> 0.12

	// Wild upstream spike 0.50 -> capped at MaxRate 0.35, VIP floor also capped at 0.35
	target, vip = ComputeGroupDynamicRateTarget(cfg, 0.50)
	require.InDelta(t, 0.35, target, 1e-9)
	require.InDelta(t, 0.35, vip, 1e-9)
}

func TestGroupDynamicRate_ZeroManualIntervention_SurgeAndRecede_WithVIPFloorAndZeroStaleCache(t *testing.T) {
	settingRepo := &dynamicRateSettingRepoStub{}
	groupRepo := &dynamicRateGroupRepoStub{
		groups: map[int64]*Group{
			10: {
				ID:               10,
				Name:             "Plus 公共池",
				Platform:         PlatformOpenAI,
				Status:           StatusActive,
				SubscriptionType: SubscriptionTypeStandard,
				RateMultiplier:   0.10,
			},
		},
	}
	rate1 := 0.052
	acc1 := &Account{
		ID:             201,
		Name:           "cg_144",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &rate1,
		Credentials:    map[string]any{"base_url": "https://token.stellaisle.com/v1", "api_key": "sk-1"},
	}
	accOfficial := &Account{
		ID:             202,
		Name:           "official-key",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    false,
		RateMultiplier: &rate1,
		Credentials:    map[string]any{"base_url": "https://api.openai.com/v1", "api_key": "sk-2"},
	}
	accountRepo := &dynamicRateAccountRepoStub{
		byGroup: map[int64][]*Account{10: {acc1, accOfficial}},
	}
	invalidator := &dynamicRateAuthInvalidatorStub{}

	svc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, invalidator, nil)
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	// Wire VIP floor provider into BOTH billing resolver AND user-facing APIKeyService!
	vipRatesRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{10: 0.08}}
	vipResolver := newUserGroupRateResolver(vipRatesRepo, nil, 10*time.Minute, nil, "service.test")
	vipResolver.SetVIPFloorProvider(svc)

	normalRatesRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{}}
	normalResolver := newUserGroupRateResolver(normalRatesRepo, nil, 10*time.Minute, nil, "service.test")
	normalResolver.SetVIPFloorProvider(svc)

	apiKeySvc := &APIKeyService{userGroupRateRepo: vipRatesRepo}
	apiKeySvc.SetDynamicVIPFloorProvider(svc)

	// Enable dynamic rate with AutoEnableAccountProbes=true.
	detail, err := svc.SaveGroupConfig(context.Background(), 10, GroupDynamicRateConfig{
		Enabled:                 true,
		UpstreamAggregation:     "max",
		MarkupMultiplier:        1.5,
		VIPMinMarkup:            1.15,
		MinRate:                 0.10,
		MaxRate:                 0.35,
		Step:                    0.01,
		MinChangePercent:        3,
		CooldownMinutes:         5,
		ConfirmCycles:           1,
		AutoEnableAccountProbes: true,
	}, true)
	require.NoError(t, err)
	require.InDelta(t, 0.10, detail.GroupRateMultiplier, 1e-9)
	require.InDelta(t, 0.06, detail.State.VIPFloorRate, 1e-9)

	// Verify AutoEnableAccountProbes turned on probe+sync for relay account 201, NOT official account 202!
	require.NotEmpty(t, accountRepo.extraUpdates[201])
	require.Empty(t, accountRepo.extraUpdates[202])

	// Warm caches at baseline: normal user gets 0.10, VIP keeps 0.08 (> floor 0.06).
	require.InDelta(t, 0.10, normalResolver.Resolve(context.Background(), 1, 10, 0.10), 1e-9)
	require.InDelta(t, 0.08, vipResolver.Resolve(context.Background(), 2, 10, 0.10), 1e-9)
	userRates, err := apiKeySvc.GetUserGroupRates(context.Background(), 2)
	require.NoError(t, err)
	require.InDelta(t, 0.08, userRates[10], 1e-9)

	// === UPSTREAM SURGES 0.052 -> 0.130 (ZERO manual intervention!) ===
	now = now.Add(10 * time.Minute)
	newUpstreamRate := 0.130
	acc1.RateMultiplier = &newUpstreamRate

	// Simulate automatic callback from UpstreamBillingProbeService right after syncing acc1.
	svc.EvaluateForAccount(context.Background(), acc1.ID)

	gAfterSurge, err := groupRepo.GetByID(context.Background(), 10)
	require.NoError(t, err)
	// Static display rate box stays untouched at 0.10; live billing rate floats up to 0.20!
	require.InDelta(t, 0.10, gAfterSurge.RateMultiplier, 1e-9)
	require.InDelta(t, 0.20, svc.EffectiveRateForGroup(10, gAfterSurge.RateMultiplier), 1e-9)
	require.Empty(t, invalidator.groupIDs)
	require.InDelta(t, 0.15, svc.VIPFloorForGroup(10), 1e-9)

	// Immediate effect with ZERO stale cache for BOTH regular user and VIP user (passing static 0.10)!
	require.InDelta(t, 0.20, normalResolver.Resolve(context.Background(), 1, 10, gAfterSurge.RateMultiplier), 1e-9)
	require.InDelta(t, 0.15, vipResolver.Resolve(context.Background(), 2, 10, gAfterSurge.RateMultiplier), 1e-9)
	// User-facing VIP rate API keeps showing the user's configured static custom rate (0.08), hiding dynamic adjustments.
	userRates, err = apiKeySvc.GetUserGroupRates(context.Background(), 2)
	require.NoError(t, err)
	require.InDelta(t, 0.08, userRates[10], 1e-9)

	// Public user dynamic-rate endpoint stays empty (admin-only visibility).
	pub, err := svc.GetPublicDynamicRates(context.Background())
	require.NoError(t, err)
	require.Empty(t, pub)

	// Admin detail clearly separates static display rate (0.10) vs live billing rate (0.20).
	detailAfterSurge, err := svc.GetGroupDetail(context.Background(), 10)
	require.NoError(t, err)
	require.InDelta(t, 0.10, detailAfterSurge.GroupRateMultiplier, 1e-9)
	require.InDelta(t, 0.20, detailAfterSurge.State.CurrentRate, 1e-9)

	// === UPSTREAM RECEDES 0.130 -> 0.052 (automatic recovery back to display floor 0.10!) ===
	now = now.Add(10 * time.Minute)
	recoveredRate := 0.052
	acc1.RateMultiplier = &recoveredRate
	svc.EvaluateForAccount(context.Background(), acc1.ID)

	gAfterRecover, err := groupRepo.GetByID(context.Background(), 10)
	require.NoError(t, err)
	require.InDelta(t, 0.10, gAfterRecover.RateMultiplier, 1e-9)
	require.InDelta(t, 0.10, svc.EffectiveRateForGroup(10, gAfterRecover.RateMultiplier), 1e-9)
	require.InDelta(t, 0.06, svc.VIPFloorForGroup(10), 1e-9)
	require.InDelta(t, 0.10, normalResolver.Resolve(context.Background(), 1, 10, gAfterRecover.RateMultiplier), 1e-9)
	require.InDelta(t, 0.08, vipResolver.Resolve(context.Background(), 2, 10, gAfterRecover.RateMultiplier), 1e-9)
}

func TestGroupDynamicRate_Sub2APIPeakHoursTriggerAutoAdjustment(t *testing.T) {
	settingRepo := &dynamicRateSettingRepoStub{}
	groupRepo := &dynamicRateGroupRepoStub{
		groups: map[int64]*Group{
			20: {
				ID:               20,
				Name:             "Sub2API Upstream Pool",
				Platform:         PlatformOpenAI,
				Status:           StatusActive,
				SubscriptionType: SubscriptionTypeStandard,
				RateMultiplier:   0.10,
			},
		},
	}
	baseRate := 0.06
	acc := &Account{
		ID:             301,
		Name:           "sub2api-upstream",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &baseRate,
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
			UpstreamBillingProbeExtraKey: &UpstreamBillingProbeSnapshot{
				Status: UpstreamBillingProbeStatusOK,
				Data: map[string]any{
					"billing_scope":            "token",
					"resolved_rate_multiplier": 0.06,
					"peak_rate_enabled":        true,
					"peak_start":               "18:00",
					"peak_end":                 "23:00",
					"peak_rate_multiplier":     2.0,
					"timezone":                 "Asia/Shanghai",
				},
			},
		},
	}
	accountRepo := &dynamicRateAccountRepoStub{byGroup: map[int64][]*Account{20: {acc}}}
	svc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, nil, nil)

	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	now := time.Date(2026, 12, 17, 14, 0, 0, 0, shanghai) // off-peak: 0.06 * 1.5 = 0.09 -> min 0.10
	svc.now = func() time.Time { return now }

	_, err = svc.SaveGroupConfig(context.Background(), 20, GroupDynamicRateConfig{
		Enabled:             true,
		UpstreamAggregation: "max",
		MarkupMultiplier:    1.5,
		VIPMinMarkup:        1.15,
		MinRate:             0.10,
		MaxRate:             0.35,
		Step:                0.01,
		MinChangePercent:    3,
		CooldownMinutes:     5,
		ConfirmCycles:       1,
	}, true)
	require.NoError(t, err)
	require.InDelta(t, 0.10, groupRepo.groups[20].RateMultiplier, 1e-9)

	// Clock enters upstream peak hours (19:00 Asia/Shanghai) -> effective upstream = 0.12 -> 0.12 * 1.5 = 0.18!
	// Static display rate stays 0.10 while live billing rate floats up to 0.18!
	now = time.Date(2026, 12, 17, 19, 0, 0, 0, shanghai)
	require.NoError(t, svc.EvaluateAll(context.Background(), "auto"))
	require.InDelta(t, 0.10, groupRepo.groups[20].RateMultiplier, 1e-9)
	require.InDelta(t, 0.18, svc.EffectiveRateForGroup(20, groupRepo.groups[20].RateMultiplier), 1e-9)
	require.InDelta(t, 0.14, svc.VIPFloorForGroup(20), 1e-9)
}

func TestGroupDynamicRate_SkipsUncalibratedNewAPIPlaceholderUntilMeasured(t *testing.T) {
	settingRepo := &dynamicRateSettingRepoStub{}
	groupRepo := &dynamicRateGroupRepoStub{
		groups: map[int64]*Group{
			30: {
				ID:               30,
				Name:             "New NewAPI Group",
				Platform:         PlatformOpenAI,
				Status:           StatusActive,
				SubscriptionType: SubscriptionTypeStandard,
				RateMultiplier:   0.10,
			},
		},
	}
	// RateMultiplier is nil (never configured -> defaults to 1.0) AND probe is awaiting initial $0.05 traffic.
	uncalibratedAcc := &Account{
		ID:             401,
		Name:           "brand-new-newapi",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: nil,
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
			UpstreamBillingProbeExtraKey: &UpstreamBillingProbeSnapshot{
				Status: UpstreamBillingProbeStatusOK,
				Data: map[string]any{
					"probe_source":             UpstreamBillingProbeSourceNewAPI,
					"newapi_awaiting_traffic":  true,
					"resolved_rate_multiplier": 1.0,
				},
			},
		},
	}
	accountRepo := &dynamicRateAccountRepoStub{byGroup: map[int64][]*Account{30: {uncalibratedAcc}}}
	svc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, nil, nil)

	detail, err := svc.SaveGroupConfig(context.Background(), 30, GroupDynamicRateConfig{
		Enabled:             true,
		UpstreamAggregation: "max",
		MarkupMultiplier:    1.5,
		VIPMinMarkup:        1.15,
		MinRate:             0.10,
		MaxRate:             0.35,
		Step:                0.01,
		ConfirmCycles:       1,
	}, true)
	require.NoError(t, err)
	// Must NOT spike to 0.35 from default placeholder 1.0!
	require.InDelta(t, 0.10, groupRepo.groups[30].RateMultiplier, 1e-9)
	require.Equal(t, 0, detail.PreviewAccountCount)
	require.True(t, detail.UpstreamAccountSample[0].AwaitingCalibration)

	// Once NewAPI finishes measuring real 0.130 and syncs RateMultiplier, group immediately updates to 0.20!
	measured := 0.130
	uncalibratedAcc.RateMultiplier = &measured
	uncalibratedAcc.Extra[UpstreamBillingProbeExtraKey] = &UpstreamBillingProbeSnapshot{
		Status: UpstreamBillingProbeStatusOK,
		Data: map[string]any{
			"probe_source":             UpstreamBillingProbeSourceNewAPI,
			"newapi_awaiting_traffic":  false,
			"resolved_rate_multiplier": 0.130,
		},
	}
	svc.EvaluateForAccount(context.Background(), uncalibratedAcc.ID)
	require.InDelta(t, 0.10, groupRepo.groups[30].RateMultiplier, 1e-9)
	require.InDelta(t, 0.20, svc.EffectiveRateForGroup(30, groupRepo.groups[30].RateMultiplier), 1e-9)
	require.InDelta(t, 0.15, svc.VIPFloorForGroup(30), 1e-9)

	// Case B: Create form sends default 1.0 (non-nil, never synced) while awaiting traffic -> MUST also skip placeholder!
	defaultOne := 1.0
	defaultOneAcc := &Account{
		ID:             402,
		Name:           "create-form-default-1",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &defaultOne,
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
			UpstreamBillingProbeExtraKey: &UpstreamBillingProbeSnapshot{
				Status: UpstreamBillingProbeStatusOK,
				Data: map[string]any{
					"probe_source":             UpstreamBillingProbeSourceNewAPI,
					"newapi_awaiting_traffic":  true,
					"resolved_rate_multiplier": 1.0,
				},
			},
		},
	}
	// Case C: Admin explicitly entered custom initial rate 0.08 while awaiting traffic -> MUST honor 0.08 immediately!
	customInit := 0.08
	customInitAcc := &Account{
		ID:             403,
		Name:           "admin-custom-0.08",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &customInit,
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
			UpstreamBillingProbeExtraKey: &UpstreamBillingProbeSnapshot{
				Status: UpstreamBillingProbeStatusOK,
				Data: map[string]any{
					"probe_source":             UpstreamBillingProbeSourceNewAPI,
					"newapi_awaiting_traffic":  true,
					"resolved_rate_multiplier": 0.08,
				},
			},
		},
	}
	accountRepo.byGroup[30] = []*Account{defaultOneAcc, customInitAcc}
	detail2, err := svc.SyncGroupNow(context.Background(), 30)
	require.NoError(t, err)
	// defaultOneAcc is skipped (AwaitingCalibration=true), customInitAcc (0.08) is honored: 0.08 * 1.5 = 0.12!
	require.Equal(t, 1, detail2.PreviewAccountCount)
	require.True(t, detail2.UpstreamAccountSample[0].AwaitingCalibration)
	require.False(t, detail2.UpstreamAccountSample[1].AwaitingCalibration)
	require.InDelta(t, 0.10, detail2.GroupRateMultiplier, 1e-9)
	require.InDelta(t, 0.12, detail2.State.CurrentRate, 1e-9)
	require.InDelta(t, 0.12, svc.EffectiveRateForGroup(30, detail2.GroupRateMultiplier), 1e-9)

	// Case D: Legacy corrupted zero-traffic snapshot (newapi_awaiting_traffic=false, resolved=1.0,
	// missing newapi_last_window_requests) on an untouched default 1.0 account MUST still be skipped!
	legacyCorruptedAcc := &Account{
		ID:             404,
		Name:           "legacy-corrupted-zero-traffic",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &defaultOne,
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
			UpstreamBillingProbeExtraKey: &UpstreamBillingProbeSnapshot{
				Status: UpstreamBillingProbeStatusOK,
				Data: map[string]any{
					"object":                   "newapi.usage_delta",
					"probe_source":             UpstreamBillingProbeSourceNewAPI,
					"newapi_awaiting_traffic":  false,
					"resolved_rate_multiplier": 1.0,
				},
			},
		},
	}
	accountRepo.byGroup[30] = []*Account{legacyCorruptedAcc, customInitAcc}
	detail3, err := svc.SyncGroupNow(context.Background(), 30)
	require.NoError(t, err)
	require.Equal(t, 1, detail3.PreviewAccountCount)
	require.True(t, detail3.UpstreamAccountSample[0].AwaitingCalibration)
	require.InDelta(t, 0.12, detail3.State.CurrentRate, 1e-9)
}

func TestGroupDynamicRate_DecoupledDisplayFloor_AndManualDisplayRateEdit(t *testing.T) {
	settingRepo := &dynamicRateSettingRepoStub{}
	groupRepo := &dynamicRateGroupRepoStub{
		groups: map[int64]*Group{
			55: {
				ID:               55,
				Name:             "Pro Static Display 0.15",
				Platform:         PlatformOpenAI,
				Status:           StatusActive,
				SubscriptionType: SubscriptionTypeStandard,
				RateMultiplier:   0.15,
			},
		},
	}
	cheapUpstream := 0.078
	acc := &Account{
		ID:             551,
		Name:           "pro-cheap",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &cheapUpstream,
	}
	accountRepo := &dynamicRateAccountRepoStub{byGroup: map[int64][]*Account{55: {acc}}}
	svc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, nil, nil)

	// 1. Cheap upstream (0.078 * 1.5 = 0.117 -> 0.12 < display 0.15):
	//    Even though config min_rate=0.10, billing MUST floor at static displayRate 0.15!
	detail, err := svc.SaveGroupConfig(context.Background(), 55, GroupDynamicRateConfig{
		Enabled:             true,
		UpstreamAggregation: "max",
		MarkupMultiplier:    1.5,
		VIPMinMarkup:        1.15,
		MinRate:             0.10,
		MaxRate:             0.50,
		Step:                0.01,
		ConfirmCycles:       1,
		CooldownMinutes:     0,
	}, true)
	require.NoError(t, err)
	require.InDelta(t, 0.15, detail.GroupRateMultiplier, 1e-9)
	require.InDelta(t, 0.15, detail.State.CurrentRate, 1e-9)
	require.InDelta(t, 0.15, detail.PreviewTargetRate, 1e-9)
	require.InDelta(t, 0.09, detail.State.VIPFloorRate, 1e-9)
	require.InDelta(t, 0.15, svc.EffectiveRateForGroup(55, 0.15), 1e-9)

	// 2. Upstream spikes to 0.160 (0.16 * 1.5 = 0.24 > display 0.15):
	//    Display stays 0.15; live billing floats up to 0.24; VIP floor = ceil(0.16*1.15, 0.01) = 0.19!
	spike := 0.160
	acc.RateMultiplier = &spike
	svc.EvaluateForAccount(context.Background(), acc.ID)
	require.InDelta(t, 0.15, groupRepo.groups[55].RateMultiplier, 1e-9)
	require.InDelta(t, 0.24, svc.EffectiveRateForGroup(55, 0.15), 1e-9)
	require.InDelta(t, 0.19, svc.VIPFloorForGroup(55), 1e-9)

	// 3. Upstream cools down back to 0.078 -> billing drops back to display floor 0.15 (never below 0.15).
	acc.RateMultiplier = &cheapUpstream
	svc.EvaluateForAccount(context.Background(), acc.ID)
	require.InDelta(t, 0.15, groupRepo.groups[55].RateMultiplier, 1e-9)
	require.InDelta(t, 0.15, svc.EffectiveRateForGroup(55, 0.15), 1e-9)

	// 4. Admin manually raises display box 0.15 -> 0.30 -> billing immediately honors new floor 0.30.
	groupRepo.groups[55].RateMultiplier = 0.30
	svc.OnGroupDisplayRateUpdated(context.Background(), 55)
	require.InDelta(t, 0.30, svc.EffectiveRateForGroup(55, 0.30), 1e-9)
	detailRaised, err := svc.GetGroupDetail(context.Background(), 55)
	require.NoError(t, err)
	require.InDelta(t, 0.30, detailRaised.State.CurrentRate, 1e-9)

	// 5. Admin disables dynamic follow -> billing returns strictly to static display rate.
	_, err = svc.SaveGroupConfig(context.Background(), 55, GroupDynamicRateConfig{
		Enabled:             false,
		UpstreamAggregation: "max",
		MarkupMultiplier:    1.5,
		VIPMinMarkup:        1.15,
		MinRate:             0.10,
		MaxRate:             0.50,
		Step:                0.01,
	}, false)
	require.NoError(t, err)
	require.InDelta(t, 0.30, svc.EffectiveRateForGroup(55, 0.30), 1e-9)
	require.Equal(t, 0.0, svc.VIPFloorForGroup(55))
}

func TestRunwayVideoQuoteAndBilling_ConsistentWithDynamicRateAndVIPFloor(t *testing.T) {
	settingRepo := &dynamicRateSettingRepoStub{}
	group := &Group{
		ID:               50,
		Name:             "Video & Token Shared Pool",
		Platform:         PlatformOpenAI,
		Status:           StatusActive,
		SubscriptionType: SubscriptionTypeStandard,
		RateMultiplier:   0.10,
		VideoModelPrices: NormalizeVideoModelPrices(map[string]map[string]float64{
			"happywan": {"720p": 0.20},
		}),
	}
	groupRepo := &dynamicRateGroupRepoStub{groups: map[int64]*Group{50: group}}
	upRate := 0.130
	acc := &Account{
		ID:             501,
		Name:           "upstream-501",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &upRate,
	}
	accountRepo := &dynamicRateAccountRepoStub{byGroup: map[int64][]*Account{50: {acc}}}
	dynSvc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, nil, nil)
	_, err := dynSvc.SaveGroupConfig(context.Background(), 50, GroupDynamicRateConfig{
		Enabled:             true,
		UpstreamAggregation: "max",
		MarkupMultiplier:    1.5,
		VIPMinMarkup:        1.15,
		MinRate:             0.10,
		MaxRate:             0.35,
		Step:                0.01,
		ConfirmCycles:       1,
	}, true)
	require.NoError(t, err)
	require.InDelta(t, 0.10, groupRepo.groups[50].RateMultiplier, 1e-9)
	require.InDelta(t, 0.20, dynSvc.EffectiveRateForGroup(50, groupRepo.groups[50].RateMultiplier), 1e-9)
	require.InDelta(t, 0.15, dynSvc.VIPFloorForGroup(50), 1e-9)

	// OpenAI gateway wired with VIP user (custom rate 0.08 -> floored to 0.15)
	vipRepo := &dynamicRateUserGroupRatesRepoStub{rates: map[int64]float64{50: 0.08}}
	gw := &OpenAIGatewayService{
		userGroupRateResolver: newUserGroupRateResolver(vipRepo, nil, time.Minute, nil, "service.test"),
	}
	gw.SetDynamicVIPFloorProvider(dynSvc)
	videoSvc := &RunwayVideoService{gateway: gw}

	liveGroup := groupRepo.groups[50]
	key := &APIKey{UserID: 99, GroupID: &liveGroup.ID, Group: liveGroup}

	// Runway video pricing is strictly zero-multiplier flat rate (no VIP/user/text rate stacking):
	// both quote and billing stay at flat 1.0x ($0.20/s * 5s = $1.00) regardless of text dynamic rate or VIP floor!
	quote, err := videoSvc.QuoteVideoRequest(context.Background(), key, RunwayCreateRequest{
		Model:           "happywan",
		Resolution:      "720p",
		DurationSeconds: 5,
		Ratio:           "16:9",
	})
	require.NoError(t, err)
	require.InDelta(t, 1.0, quote.EffectiveMultiplier, 1e-9)
	require.InDelta(t, 1.0, quote.EstimatedTotalCostUSD, 1e-9)
	require.InDelta(t, 1.0, quote.EstimatedActualCostUSD, 1e-9)

	snap, err := runwayPrice(gw, context.Background(), key, RunwayCreateRequest{
		Model:           "happywan",
		Resolution:      "720p",
		DurationSeconds: 5,
		Ratio:           "16:9",
	})
	require.NoError(t, err)
	require.InDelta(t, quote.EstimatedActualCostUSD, snap.ActualCost, 1e-9)

	// Even when legacy VideoRateIndependent/VideoRateMultiplier fields are toggled, Runway video stays flat 1.0x!
	liveGroup.VideoRateIndependent = true
	liveGroup.VideoRateMultiplier = 0.5
	quoteIndep, err := videoSvc.QuoteVideoRequest(context.Background(), key, RunwayCreateRequest{
		Model:           "happywan",
		Resolution:      "720p",
		DurationSeconds: 5,
		Ratio:           "16:9",
	})
	require.NoError(t, err)
	require.InDelta(t, 1.0, quoteIndep.EffectiveMultiplier, 1e-9)
	require.InDelta(t, 1.0, quoteIndep.EstimatedActualCostUSD, 1e-9)
}

func TestGroupDynamicRate_Round2Boundaries_ColdStart_DisplayRaiseEvent_AndNoAccountFloor(t *testing.T) {
	// 1. Persisted dynamic rate must be immediately enforced on cold start right after Start() returns.
	settingRepo := &dynamicRateSettingRepoStub{}
	groupRepo := &dynamicRateGroupRepoStub{
		groups: map[int64]*Group{
			77: {
				ID:               77,
				Name:             "Boundary Test Pool",
				Platform:         PlatformOpenAI,
				Status:           StatusActive,
				SubscriptionType: SubscriptionTypeStandard,
				RateMultiplier:   0.10,
			},
		},
	}
	upRate := 0.08
	acc := &Account{
		ID:             771,
		Name:           "up-771",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &upRate,
	}
	accountRepo := &dynamicRateAccountRepoStub{byGroup: map[int64][]*Account{77: {acc}}}

	writerSvc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, nil, nil)
	_, err := writerSvc.SaveGroupConfig(context.Background(), 77, GroupDynamicRateConfig{
		Enabled:             true,
		UpstreamAggregation: "max",
		MarkupMultiplier:    1.5,
		VIPMinMarkup:        1.15,
		MinRate:             0.10,
		MaxRate:             0.20,
		Step:                0.01,
		MinChangePercent:    20, // large debounce threshold
		CooldownMinutes:     60,
		ConfirmCycles:       3,
	}, true)
	require.NoError(t, err)
	require.InDelta(t, 0.12, writerSvc.EffectiveRateForGroup(77, 0.10), 1e-9)

	// Fresh cold instance sharing settingRepo (simulating server restart or peer node)
	coldSvc := NewGroupDynamicRateService(settingRepo, groupRepo, accountRepo, nil, nil)
	coldSvc.Start()
	defer coldSvc.Stop()
	// Zero cold-start gap: immediately returns 0.12 and VIP floor 0.10 without waiting for ticker
	require.InDelta(t, 0.12, coldSvc.EffectiveRateForGroup(77, 0.10), 1e-9)
	require.InDelta(t, 0.10, coldSvc.VIPFloorForGroup(77), 1e-9)

	// 2. Admin raises display box above current dynamic rate (0.10 -> 0.25, even > MaxRate=0.20 and within cooldown/debounce):
	//    OnGroupDisplayRateUpdated on another instance reloads store, raises CurrentRate to 0.25, AND records an audit event 0.12 -> 0.25!
	groupRepo.mu.Lock()
	groupRepo.groups[77].RateMultiplier = 0.25
	groupRepo.mu.Unlock()
	coldSvc.OnGroupDisplayRateUpdated(context.Background(), 77)
	require.InDelta(t, 0.25, coldSvc.EffectiveRateForGroup(77, 0.25), 1e-9)
	detail, err := coldSvc.GetGroupDetail(context.Background(), 77)
	require.NoError(t, err)
	require.InDelta(t, 0.25, detail.State.CurrentRate, 1e-9)
	require.NotEmpty(t, detail.State.RecentEvents)
	require.Equal(t, "group_update", detail.State.RecentEvents[0].Trigger)
	require.InDelta(t, 0.12, detail.State.RecentEvents[0].OldRate, 1e-9)
	require.InDelta(t, 0.25, detail.State.RecentEvents[0].NewRate, 1e-9)

	// 3. Even when no active upstream accounts exist, raising display box further (0.25 -> 0.32) still raises CurrentRate to 0.32!
	accountRepo.mu.Lock()
	accountRepo.byGroup[77] = nil
	accountRepo.mu.Unlock()
	groupRepo.mu.Lock()
	groupRepo.groups[77].RateMultiplier = 0.32
	groupRepo.mu.Unlock()
	coldSvc.OnGroupDisplayRateUpdated(context.Background(), 77)
	require.InDelta(t, 0.32, coldSvc.EffectiveRateForGroup(77, 0.32), 1e-9)
	detailNoAcc, err := coldSvc.GetGroupDetail(context.Background(), 77)
	require.NoError(t, err)
	require.InDelta(t, 0.32, detailNoAcc.State.CurrentRate, 1e-9)
}
