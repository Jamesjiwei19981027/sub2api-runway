package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type handlerDynamicSettingRepo struct {
	service.SettingRepository
	values map[string]string
}

func (r *handlerDynamicSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	v, ok := r.values[key]
	if !ok {
		return "", service.ErrSettingNotFound
	}
	return v, nil
}

func (r *handlerDynamicSettingRepo) Set(_ context.Context, key, value string) error {
	if r.values == nil {
		r.values = make(map[string]string)
	}
	r.values[key] = value
	return nil
}

type handlerDynamicGroupRepo struct {
	service.GroupRepository
	groups map[int64]*service.Group
}

func (r *handlerDynamicGroupRepo) GetByID(_ context.Context, id int64) (*service.Group, error) {
	g := r.groups[id]
	if g == nil {
		return nil, service.ErrGroupNotFound
	}
	cp := *g
	return &cp, nil
}

func (r *handlerDynamicGroupRepo) Update(_ context.Context, group *service.Group) error {
	cp := *group
	r.groups[group.ID] = &cp
	return nil
}

type handlerDynamicAccountRepo struct {
	service.AccountRepository
	byGroup map[int64][]service.Account
}

func (r *handlerDynamicAccountRepo) ListByGroup(_ context.Context, groupID int64) ([]service.Account, error) {
	return append([]service.Account(nil), r.byGroup[groupID]...), nil
}

func (r *handlerDynamicAccountRepo) UpdateExtra(_ context.Context, _ int64, _ map[string]any) error {
	return nil
}

func TestGroupHandler_DynamicRateEndpoints_EndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rate := 0.13
	groupRepo := &handlerDynamicGroupRepo{
		groups: map[int64]*service.Group{
			42: {
				ID:               42,
				Name:             "Plus Dynamic Pool",
				Platform:         service.PlatformOpenAI,
				Status:           service.StatusActive,
				SubscriptionType: service.SubscriptionTypeStandard,
				RateMultiplier:   0.10,
			},
			43: {
				ID:               43,
				Name:             "Sub Pool",
				Platform:         service.PlatformOpenAI,
				Status:           service.StatusActive,
				SubscriptionType: service.SubscriptionTypeSubscription,
				RateMultiplier:   1.0,
			},
		},
	}
	accountRepo := &handlerDynamicAccountRepo{
		byGroup: map[int64][]service.Account{
			42: {{
				ID:             1,
				Name:           "upstream-a",
				Platform:       service.PlatformOpenAI,
				Type:           service.AccountTypeAPIKey,
				Status:         service.StatusActive,
				Schedulable:    true,
				RateMultiplier: &rate,
				Credentials:    map[string]any{"base_url": "https://token.stellaisle.com/v1", "api_key": "sk-1"},
			}},
		},
	}
	dynSvc := service.NewGroupDynamicRateService(&handlerDynamicSettingRepo{}, groupRepo, accountRepo, nil, nil)

	h := NewGroupHandler(nil, nil, nil)
	h.SetGroupDynamicRateService(dynSvc)

	r := gin.New()
	r.GET("/api/v1/admin/groups/dynamic-rates", h.ListDynamicRates)
	r.GET("/api/v1/admin/groups/:id/dynamic-rate", h.GetDynamicRate)
	r.PUT("/api/v1/admin/groups/:id/dynamic-rate", h.UpdateDynamicRate)
	r.POST("/api/v1/admin/groups/:id/dynamic-rate/sync", h.SyncDynamicRateNow)

	// 1. PUT valid config with apply_now=true -> keeps static display rate 0.10 untouched while lifting live billing rate to 0.20 (VIP floor 0.15)
	body := `{"enabled":true,"upstream_aggregation":"max","markup_multiplier":1.5,"vip_min_markup":1.15,"min_rate":0.10,"max_rate":0.35,"step":0.01,"min_change_percent":3,"cooldown_minutes":5,"confirm_cycles":1,"auto_enable_account_probes":true,"apply_now":true}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/groups/42/dynamic-rate", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Code int                            `json:"code"`
		Data service.GroupDynamicRateDetail `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.InDelta(t, 0.10, resp.Data.GroupRateMultiplier, 1e-9)
	require.InDelta(t, 0.20, resp.Data.State.CurrentRate, 1e-9)
	require.InDelta(t, 0.15, resp.Data.State.VIPFloorRate, 1e-9)

	// 2. Reject subscription group
	reqSub := httptest.NewRequest(http.MethodPut, "/api/v1/admin/groups/43/dynamic-rate", bytes.NewBufferString(body))
	reqSub.Header.Set("Content-Type", "application/json")
	wSub := httptest.NewRecorder()
	r.ServeHTTP(wSub, reqSub)
	require.Equal(t, http.StatusBadRequest, wSub.Code)

	// 3. Reject invalid max_rate < min_rate
	badBody := `{"enabled":true,"markup_multiplier":1.5,"min_rate":0.50,"max_rate":0.10}`
	reqBad := httptest.NewRequest(http.MethodPut, "/api/v1/admin/groups/42/dynamic-rate", bytes.NewBufferString(badBody))
	reqBad.Header.Set("Content-Type", "application/json")
	wBad := httptest.NewRecorder()
	r.ServeHTTP(wBad, reqBad)
	require.Equal(t, http.StatusBadRequest, wBad.Code)

	// 4. Reject invalid group ID
	reqID := httptest.NewRequest(http.MethodGet, "/api/v1/admin/groups/abc/dynamic-rate", nil)
	wID := httptest.NewRecorder()
	r.ServeHTTP(wID, reqID)
	require.Equal(t, http.StatusBadRequest, wID.Code)

	// 5. GET /dynamic-rates returns entry map
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/admin/groups/dynamic-rates", nil)
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, reqList)
	require.Equal(t, http.StatusOK, wList.Code)
	require.Contains(t, wList.Body.String(), `"42"`)
}
