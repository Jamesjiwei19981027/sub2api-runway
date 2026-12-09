package admin

import (
	"bytes"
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

type stubSyncAdminService struct {
	service.AdminService
	accounts []service.Account
	updates  []struct {
		id    int64
		input *service.UpdateAccountInput
	}
}

func (s *stubSyncAdminService) ListAccountsForSchedulerScoreFilter(_ context.Context, platform, _, _, _ string, _ int64, _ string) ([]service.Account, error) {
	out := make([]service.Account, 0, len(s.accounts))
	for _, acc := range s.accounts {
		if platform != "" && acc.Platform != platform {
			continue
		}
		out = append(out, acc)
	}
	return out, nil
}

func (s *stubSyncAdminService) GetAllGroupsIncludingInactive(_ context.Context) ([]service.Group, error) {
	return nil, nil
}

func (s *stubSyncAdminService) UpdateAccount(_ context.Context, id int64, input *service.UpdateAccountInput) (*service.Account, error) {
	s.updates = append(s.updates, struct {
		id    int64
		input *service.UpdateAccountInput
	}{id: id, input: input})
	for i := range s.accounts {
		if s.accounts[i].ID == id {
			if s.accounts[i].Extra == nil {
				s.accounts[i].Extra = make(map[string]any)
			}
			// 忠实模拟真实 admin_account.go 语义：Extra 里的受管同步键会被剥离，
			// 仅 input.ProbeEnabled / input.RateSyncEnabled 生效。
			if input.Extra != nil {
				for k, v := range input.Extra {
					if k == service.UpstreamBillingProbeEnabledExtraKey || k == service.UpstreamBillingRateSyncEnabledExtraKey {
						continue
					}
					s.accounts[i].Extra[k] = v
				}
			}
			if input.ProbeEnabled != nil {
				s.accounts[i].Extra[service.UpstreamBillingProbeEnabledExtraKey] = *input.ProbeEnabled
			}
			if input.RateSyncEnabled != nil {
				s.accounts[i].Extra[service.UpstreamBillingRateSyncEnabledExtraKey] = *input.RateSyncEnabled
			}
			if input.RateMultiplier != nil {
				if enabled, _ := s.accounts[i].Extra[service.UpstreamBillingRateSyncEnabledExtraKey].(bool); enabled {
					return nil, service.ErrUpstreamBillingRateSyncConflict
				}
				r := *input.RateMultiplier
				s.accounts[i].RateMultiplier = &r
			}
			cp := s.accounts[i]
			return &cp, nil
		}
	}
	return nil, service.ErrAccountNotFound
}

func TestAccountHandler_PoolOverviewDetectsMismatchAndSyncUpstreamRates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rate100 := 1.0
	now := time.Now().UTC()
	fresh := now.Add(time.Hour)

	adminSvc := &stubSyncAdminService{
		accounts: []service.Account{
			{
				ID:             101,
				Name:           "gpt-promax",
				Platform:       service.PlatformOpenAI,
				Type:           service.AccountTypeAPIKey,
				Status:         service.StatusActive,
				Schedulable:    true,
				RateMultiplier: &rate100,
				Extra: map[string]any{
					"openai_long_context_billing_enabled":          false,
					service.UpstreamBillingProbeEnabledExtraKey:    true,
					service.UpstreamBillingRateSyncEnabledExtraKey: false,
					service.UpstreamBillingProbeExtraKey: map[string]any{
						"status":          "ok",
						"received_at":     now.Format(time.RFC3339),
						"fresh_until":     fresh.Format(time.RFC3339),
						"last_attempt_at": now.Format(time.RFC3339),
						"next_probe_at":   fresh.Format(time.RFC3339),
						"data": map[string]any{
							"resolved_rate_multiplier": 0.08,
							"peak_rate_enabled":        false,
						},
					},
				},
			},
		},
	}

	usageSvc := service.NewAccountUsageService(nil, &stubPoolUsageLogRepo{
		stats: []usagestats.AccountPoolStat{
			{AccountID: 101, Requests: 17, TotalTokens: 100000, Cost: 3.39, ActualCost: 0.5097, AccountCost: 3.2267},
		},
	}, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	h := &AccountHandler{
		adminService:        adminSvc,
		accountUsageService: usageSvc,
	}

	// 1. 验证 GetPoolOverview 能检测出 rate_mismatch=true 且 probe_resolved_rate=0.08
	router := gin.New()
	router.GET("/api/v1/admin/dashboard/account-pool", h.GetPoolOverview)
	router.POST("/api/v1/admin/accounts/sync-upstream-rates", h.SyncUpstreamRates)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/dashboard/account-pool", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	var overviewResp struct {
		Data accountPoolOverviewResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &overviewResp))
	require.Equal(t, 1, overviewResp.Data.Summary.RateMismatchAccounts)
	require.Len(t, overviewResp.Data.Items, 1)
	require.True(t, overviewResp.Data.Items[0].RateMismatch)
	require.NotNil(t, overviewResp.Data.Items[0].ProbeResolvedRate)
	require.InDelta(t, 0.08, *overviewResp.Data.Items[0].ProbeResolvedRate, 1e-6)
	require.NotNil(t, overviewResp.Data.Items[0].OpenAILongContextBillingEnabled)
	require.False(t, *overviewResp.Data.Items[0].OpenAILongContextBillingEnabled)

	// 2. 验证 SyncUpstreamRates 分两步写回倍率 0.08 + 打开自动同步 + 可选打开 OpenAI 长上下文
	body := bytes.NewBufferString(`{"enable_auto_sync":true,"enable_openai_long_context":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/sync-upstream-rates", body)
	req.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req)
	require.Equal(t, http.StatusOK, rec2.Code)

	var syncResp struct {
		Data SyncUpstreamRatesResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec2.Body.Bytes(), &syncResp))
	require.Equal(t, 1, syncResp.Data.SyncedCount)
	require.Len(t, syncResp.Data.Items, 1)
	require.InDelta(t, 1.0, syncResp.Data.Items[0].OldRateMultiplier, 1e-6)
	require.InDelta(t, 0.08, syncResp.Data.Items[0].NewRateMultiplier, 1e-6)
	require.True(t, syncResp.Data.Items[0].AutoSyncEnabled)
	require.NotNil(t, syncResp.Data.Items[0].LongContextEnabled)
	require.True(t, *syncResp.Data.Items[0].LongContextEnabled)
	// 两步写回：第一步通过专用字段关 sync 再改倍率，第二步通过专用字段开 probe + sync 且不传 RateMultiplier
	require.Len(t, adminSvc.updates, 2)
	require.NotNil(t, adminSvc.updates[0].input.RateMultiplier)
	require.NotNil(t, adminSvc.updates[0].input.RateSyncEnabled)
	require.False(t, *adminSvc.updates[0].input.RateSyncEnabled)
	require.Nil(t, adminSvc.updates[1].input.RateMultiplier)
	require.NotNil(t, adminSvc.updates[1].input.ProbeEnabled)
	require.True(t, *adminSvc.updates[1].input.ProbeEnabled)
	require.NotNil(t, adminSvc.updates[1].input.RateSyncEnabled)
	require.True(t, *adminSvc.updates[1].input.RateSyncEnabled)

	// 3. 验证幂等性：再次同步应全部 unchanged 且不触发额外 UpdateAccount
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/sync-upstream-rates", bytes.NewBufferString(`{"enable_auto_sync":true,"enable_openai_long_context":true}`))
	req3.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec3, req3)
	require.Equal(t, http.StatusOK, rec3.Code)
	var syncResp2 struct {
		Data SyncUpstreamRatesResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec3.Body.Bytes(), &syncResp2))
	require.Equal(t, 0, syncResp2.Data.SyncedCount)
	require.Equal(t, 1, syncResp2.Data.UnchangedCount)
	require.Len(t, adminSvc.updates, 2)
}
