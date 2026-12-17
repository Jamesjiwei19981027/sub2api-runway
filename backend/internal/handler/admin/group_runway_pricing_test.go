package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type runwayPricingAdminSettingRepo struct {
	service.SettingRepository
	mu   sync.Mutex
	data map[string]string
}

func (r *runwayPricingAdminSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := r.data[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (r *runwayPricingAdminSettingRepo) SetMultiple(_ context.Context, settings map[string]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.data == nil {
		r.data = make(map[string]string)
	}
	for k, v := range settings {
		r.data[k] = v
	}
	return nil
}

type runwayPricingAdminAccountRepo struct {
	service.AccountRepository
	byGroup map[int64][]service.Account
}

func (r *runwayPricingAdminAccountRepo) ListByGroup(_ context.Context, groupID int64) ([]service.Account, error) {
	return append([]service.Account(nil), r.byGroup[groupID]...), nil
}

type runwayPricingAdminServiceStub struct {
	service.AdminService
	groups map[int64]*service.Group
}

func (s *runwayPricingAdminServiceStub) GetAllGroups(_ context.Context) ([]service.Group, error) {
	out := make([]service.Group, 0, len(s.groups))
	for _, g := range s.groups {
		out = append(out, *g)
	}
	return out, nil
}

func (s *runwayPricingAdminServiceStub) GetGroup(_ context.Context, id int64) (*service.Group, error) {
	g, ok := s.groups[id]
	if !ok {
		return nil, service.ErrGroupNotFound
	}
	clone := *g
	return &clone, nil
}

func (s *runwayPricingAdminServiceStub) UpdateGroup(_ context.Context, id int64, input *service.UpdateGroupInput) (*service.Group, error) {
	g, ok := s.groups[id]
	if !ok {
		return nil, service.ErrGroupNotFound
	}
	if input.VideoModelPrices != nil {
		g.VideoModelPrices = service.NormalizeVideoModelPrices(input.VideoModelPrices)
	}
	if input.VideoRateIndependent != nil {
		g.VideoRateIndependent = *input.VideoRateIndependent
	}
	if input.VideoRateMultiplier != nil {
		g.VideoRateMultiplier = *input.VideoRateMultiplier
	}
	clone := *g
	return &clone, nil
}

func TestAdminRunwayPricingHandlers_GlobalGroupAndClearLegacyOverrides(t *testing.T) {
	gin.SetMode(gin.TestMode)

	settingRepo := &runwayPricingAdminSettingRepo{}
	settingSvc := service.NewSettingService(settingRepo, nil)
	accountRepo := &runwayPricingAdminAccountRepo{
		byGroup: map[int64][]service.Account{
			11: {
				{
					ID:          101,
					Name:        "runway-pool-1",
					Platform:    service.PlatformRunway,
					Status:      service.StatusActive,
					Schedulable: true,
					Extra: map[string]any{
						service.RunwayCostBasisExtraKey: map[string]any{"account_cost_usd": 80.0, "total_credits": 10000},
					},
				},
			},
		},
	}
	autoSvc := service.NewRunwayAutoPricingService(settingSvc, accountRepo, nil)

	adminSvc := &runwayPricingAdminServiceStub{
		groups: map[int64]*service.Group{
			11: {
				ID:                   11,
				Name:                 "Video Legacy",
				Platform:             service.PlatformRunway,
				Status:               service.StatusActive,
				VideoRateIndependent: true,
				VideoRateMultiplier:  1.25,
				VideoModelPrices: service.NormalizeVideoModelPrices(map[string]map[string]float64{
					service.VideoPriceFamilyRunwaySeedance25: {"720p": 0.50},
					service.VideoPriceFamilyRunwayKling4:     {"720p": 0.40},
					service.VideoPriceFamilyRunwayHappyWan:   {"720p": 0.30},
					service.VideoPriceFamilyRunwayVeo31:      {"720p": 0.60},
					service.VideoPriceFamilyGrokImagineVideo: {"720p": 0.12},
				}),
			},
		},
	}

	settingH := NewSettingHandler(settingSvc, nil, nil, nil, nil, nil, nil)
	settingH.SetRunwayAutoPricingService(autoSvc)
	groupH := NewGroupHandler(adminSvc, nil, nil)
	groupH.SetRunwayAutoPricingService(autoSvc)

	// 1. PUT global pricing-config updates default cost + markup to 1.40x.
	wGlobal := httptest.NewRecorder()
	cGlobal, _ := gin.CreateTestContext(wGlobal)
	cGlobal.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/runway/pricing-config", strings.NewReader(`{
		"mode": "auto_cost",
		"markup_multiplier": 1.40,
		"cost_aggregation": "max",
		"rounding_step_usd_100": 0.05,
		"default_account_cost_usd": 90,
		"default_total_credits": 10000
	}`))
	cGlobal.Request.Header.Set("Content-Type", "application/json")
	settingH.UpdateRunwayPricingConfig(cGlobal)
	require.Equal(t, http.StatusOK, wGlobal.Code, wGlobal.Body.String())
	// $0.90 * 1.40 = $1.26 -> roundUp($0.05) = $1.30 / 100 credits
	require.InDelta(t, 1.30, gjson.GetBytes(wGlobal.Body.Bytes(), "data.effective_usd_per_100_credits").Float(), 1e-9)

	// 2. GET group detail detects legacy static grid (4 Runway overrides) and uses account pool $0.80/100 credits * 1.40 = $1.12 -> $1.15.
	wGet := httptest.NewRecorder()
	cGet, _ := gin.CreateTestContext(wGet)
	cGet.Params = gin.Params{{Key: "id", Value: "11"}}
	cGet.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/groups/11/runway-pricing", nil)
	groupH.GetRunwayPricing(cGet)
	require.Equal(t, http.StatusOK, wGet.Code, wGet.Body.String())
	require.True(t, gjson.GetBytes(wGet.Body.Bytes(), "data.snapshot.legacy_static_grid_detected").Bool())
	require.Equal(t, int64(4), gjson.GetBytes(wGet.Body.Bytes(), "data.snapshot.override_model_count").Int())
	require.InDelta(t, 1.15, gjson.GetBytes(wGet.Body.Bytes(), "data.snapshot.effective_usd_per_100_credits").Float(), 1e-9)

	// 3. PUT group runway-pricing with clear_model_overrides=true strips all 4 Runway static entries while keeping Grok!
	wPut := httptest.NewRecorder()
	cPut, _ := gin.CreateTestContext(wPut)
	cPut.Params = gin.Params{{Key: "id", Value: "11"}}
	cPut.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/groups/11/runway-pricing", strings.NewReader(`{
		"mode": "inherit",
		"clear_model_overrides": true
	}`))
	cPut.Request.Header.Set("Content-Type", "application/json")
	groupH.UpdateRunwayPricing(cPut)
	require.Equal(t, http.StatusOK, wPut.Code, wPut.Body.String())
	require.False(t, gjson.GetBytes(wPut.Body.Bytes(), "data.snapshot.legacy_static_grid_detected").Bool())
	require.Equal(t, int64(0), gjson.GetBytes(wPut.Body.Bytes(), "data.snapshot.override_model_count").Int())
	// Grok entry preserved!
	require.InDelta(t, 0.12, adminSvc.groups[11].VideoModelPrices[service.VideoPriceFamilyGrokImagineVideo]["720p"], 1e-9)
	require.False(t, adminSvc.groups[11].VideoRateIndependent)

	// 4. GET group summaries returns batch map keyed by group ID.
	wSum := httptest.NewRecorder()
	cSum, _ := gin.CreateTestContext(wSum)
	cSum.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/groups/runway-pricing/summary", nil)
	groupH.ListRunwayPricingSummaries(cSum)
	require.Equal(t, http.StatusOK, wSum.Code, wSum.Body.String())
	require.InDelta(t, 1.15, gjson.GetBytes(wSum.Body.Bytes(), "data.11.effective_usd_per_100_credits").Float(), 1e-9)
}
