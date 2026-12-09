package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubPoolAdminService struct {
	service.AdminService
	accounts []service.Account
	groups   []service.Group
}

func (s *stubPoolAdminService) ListAccountsForSchedulerScoreFilter(_ context.Context, platform, _, status, _ string, _ int64, _ string) ([]service.Account, error) {
	out := make([]service.Account, 0, len(s.accounts))
	for _, acc := range s.accounts {
		if platform != "" && acc.Platform != platform {
			continue
		}
		if status != "" && acc.Status != status {
			continue
		}
		out = append(out, acc)
	}
	return out, nil
}

func (s *stubPoolAdminService) GetAllGroupsIncludingInactive(_ context.Context) ([]service.Group, error) {
	return s.groups, nil
}

type stubPoolUsageLogRepo struct {
	service.UsageLogRepository
	stats []usagestats.AccountPoolStat
}

func (r *stubPoolUsageLogRepo) GetAccountStatsWithFilters(_ context.Context, _, _ time.Time) ([]usagestats.AccountPoolStat, error) {
	return r.stats, nil
}

func TestAccountHandler_GetPoolOverview(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rate085 := 0.85
	rate100 := 1.0
	now := time.Now().UTC()
	freshUntil := now.Add(time.Hour)

	adminSvc := &stubPoolAdminService{
		groups: []service.Group{
			{ID: 10, Name: "Runway Pro", Platform: service.PlatformRunway, RateMultiplier: 1.0},
			{ID: 20, Name: "OpenAI Relay", Platform: service.PlatformOpenAI, RateMultiplier: 1.2},
		},
		accounts: []service.Account{
			{
				ID:             1,
				Name:           "runway-pool-01",
				Platform:       service.PlatformRunway,
				Type:           service.AccountTypeSession,
				Status:         service.StatusActive,
				Schedulable:    true,
				RateMultiplier: &rate100,
				GroupIDs:       []int64{10},
				Credentials:    map[string]any{"access_token": "secret-jwt-must-not-leak"},
				Extra: map[string]any{
					"runway_metadata": map[string]any{
						"plan_name":      "Unlimited",
						"credit_balance": 8850,
					},
				},
			},
			{
				ID:             2,
				Name:           "openai-relay-upstream",
				Platform:       service.PlatformOpenAI,
				Type:           service.AccountTypeAPIKey,
				Status:         service.StatusActive,
				Schedulable:    true,
				RateMultiplier: &rate085,
				GroupIDs:       []int64{20},
				Credentials:    map[string]any{"api_key": "sk-secret-must-not-leak"},
				Extra: map[string]any{
					service.UpstreamBillingProbeEnabledExtraKey:    true,
					service.UpstreamBillingRateSyncEnabledExtraKey: true,
					service.UpstreamBillingProbeExtraKey: map[string]any{
						"status":          "ok",
						"received_at":     now.Format(time.RFC3339),
						"fresh_until":     freshUntil.Format(time.RFC3339),
						"last_attempt_at": now.Format(time.RFC3339),
						"next_probe_at":   freshUntil.Format(time.RFC3339),
						"data": map[string]any{
							"billing_scope":            "token",
							"group_rate_multiplier":    0.85,
							"resolved_rate_multiplier": 0.85,
							"peak_rate_enabled":        false,
						},
					},
				},
			},
		},
	}

	usageSvc := service.NewAccountUsageService(nil, &stubPoolUsageLogRepo{
		stats: []usagestats.AccountPoolStat{
			{AccountID: 1, Requests: 12, TotalTokens: 3600, Cost: 45.0, ActualCost: 45.0, AccountCost: 45.0},
			{AccountID: 2, Requests: 80, TotalTokens: 120000, Cost: 100.0, ActualCost: 120.0, AccountCost: 85.0},
		},
	}, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	h := &AccountHandler{
		adminService:        adminSvc,
		accountUsageService: usageSvc,
	}

	router := gin.New()
	router.GET("/api/v1/admin/dashboard/account-pool", h.GetPoolOverview)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/account-pool?start_date=2026-12-01&end_date=2026-12-09", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	// Credentials must never appear in the dashboard response.
	require.NotContains(t, w.Body.String(), "secret-jwt-must-not-leak")
	require.NotContains(t, w.Body.String(), "sk-secret-must-not-leak")

	var envelope struct {
		Code int                         `json:"code"`
		Data accountPoolOverviewResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
	require.Equal(t, 0, envelope.Code)
	require.Equal(t, 2, envelope.Data.Summary.TotalAccounts)
	require.Equal(t, 2, envelope.Data.Summary.ActiveAccounts)
	require.Equal(t, 1, envelope.Data.Summary.APIKeyAccounts)
	require.Equal(t, 1, envelope.Data.Summary.ProbedAPIKeyAccounts)
	require.Equal(t, int64(92), envelope.Data.Summary.TotalRequests)

	// Sorted by actual_cost DESC: account 2 ($120) before account 1 ($45).
	require.Len(t, envelope.Data.Items, 2)
	require.Equal(t, int64(2), envelope.Data.Items[0].AccountID)
	require.InDelta(t, 0.85, envelope.Data.Items[0].RateMultiplier, 1e-6)
	require.True(t, envelope.Data.Items[0].UpstreamBillingProbeEnabled)
	require.True(t, envelope.Data.Items[0].UpstreamBillingRateSyncEnabled)
	require.NotNil(t, envelope.Data.Items[0].UpstreamBillingProbe)
	require.Equal(t, "ok", envelope.Data.Items[0].UpstreamBillingProbe.Status)
	require.Len(t, envelope.Data.Items[0].Groups, 1)
	require.Equal(t, "OpenAI Relay", envelope.Data.Items[0].Groups[0].Name)

	require.Equal(t, int64(1), envelope.Data.Items[1].AccountID)
	require.NotNil(t, envelope.Data.Items[1].RunwayMetadata)
	require.Equal(t, "Unlimited", envelope.Data.Items[1].RunwayMetadata["plan_name"])
}
