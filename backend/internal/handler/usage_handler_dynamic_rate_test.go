package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type usageDynSettingRepoStub struct {
	service.SettingRepository
	values map[string]string
}

func (r *usageDynSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := r.values[key]; ok {
		return v, nil
	}
	return "", service.ErrSettingNotFound
}

func (r *usageDynSettingRepoStub) Set(_ context.Context, key, value string) error {
	if r.values == nil {
		r.values = map[string]string{}
	}
	r.values[key] = value
	return nil
}

func TestUsageHandlerRedactsRateMultiplierForDynamicGroupsOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	settings := &usageDynSettingRepoStub{
		values: map[string]string{
			service.SettingKeyGroupDynamicRateConfigs: `{
				"7": {
					"group_id": 7,
					"config": {"enabled": true, "min_rate": 0.10, "max_rate": 1.0, "markup_multiplier": 1.5, "step": 0.01, "confirm_cycles": 1},
					"state": {"current_rate": 0.12}
				},
				"8": {
					"group_id": 8,
					"config": {"enabled": false, "min_rate": 0.10, "max_rate": 1.0, "markup_multiplier": 1.5, "step": 0.01, "confirm_cycles": 1},
					"state": {"current_rate": 0.10, "recent_events": [{"old_rate": 0.10, "new_rate": 0.15}]}
				}
			}`,
		},
	}
	dynSvc := service.NewGroupDynamicRateService(settings, nil, nil, nil, nil)
	h := &UsageHandler{}
	h.SetGroupDynamicRateService(dynSvc)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/usage", nil)

	g7, g8, g9 := int64(7), int64(8), int64(9)

	// 1. Active dynamic-rate group -> rate_multiplier redacted to 0, costs preserved
	recActive := &service.UsageLog{ID: 1, GroupID: &g7, TotalCost: 1.0, ActualCost: 0.12, RateMultiplier: 0.12}
	dtoActive := h.redactUserUsageLog(c, recActive)
	require.Equal(t, 0.0, dtoActive.RateMultiplier)
	require.Equal(t, 1.0, dtoActive.TotalCost)
	require.Equal(t, 0.12, dtoActive.ActualCost)

	// 2. Previously dynamic-rate group (now disabled but has adjustment history) -> still redacted
	recHistorical := &service.UsageLog{ID: 2, GroupID: &g8, TotalCost: 1.0, ActualCost: 0.15, RateMultiplier: 0.15}
	dtoHistorical := h.redactUserUsageLog(c, recHistorical)
	require.Equal(t, 0.0, dtoHistorical.RateMultiplier)
	require.Equal(t, 0.15, dtoHistorical.ActualCost)

	// 3. Pure static group (never enabled dynamic rate) -> rate_multiplier preserved
	recStatic := &service.UsageLog{ID: 3, GroupID: &g9, TotalCost: 1.0, ActualCost: 0.50, RateMultiplier: 0.50}
	dtoStatic := h.redactUserUsageLog(c, recStatic)
	require.Equal(t, 0.50, dtoStatic.RateMultiplier)
	require.Equal(t, 0.50, dtoStatic.ActualCost)
}
