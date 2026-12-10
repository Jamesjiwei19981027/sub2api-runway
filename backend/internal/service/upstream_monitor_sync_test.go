//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type upstreamMonitorSettingRepoStub struct {
	mu   sync.RWMutex
	data map[string]string
}

func newUpstreamMonitorSettingRepoStub() *upstreamMonitorSettingRepoStub {
	return &upstreamMonitorSettingRepoStub{data: make(map[string]string)}
}

func (s *upstreamMonitorSettingRepoStub) Get(_ context.Context, key string) (*Setting, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	if !ok {
		return nil, ErrSettingNotFound
	}
	return &Setting{Key: key, Value: v}, nil
}

func (s *upstreamMonitorSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func (s *upstreamMonitorSettingRepoStub) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
	return nil
}

func (s *upstreamMonitorSettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := s.data[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (s *upstreamMonitorSettingRepoStub) SetMultiple(_ context.Context, values map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range values {
		s.data[k] = v
	}
	return nil
}

func (s *upstreamMonitorSettingRepoStub) GetAll(_ context.Context) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.data))
	for k, v := range s.data {
		out[k] = v
	}
	return out, nil
}

func (s *upstreamMonitorSettingRepoStub) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

func TestUpstreamMonitorNextAlignedSyncTime(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)

	require.Equal(t, []int{10, 40}, AlignedSyncMinuteSlots(30, 10))
	require.Equal(t, []int{10}, AlignedSyncMinuteSlots(60, 10))
	require.Equal(t, []int{10, 25, 40, 55}, AlignedSyncMinuteSlots(15, 10))

	// 02:05 -> 02:10 (exact 10 minutes after upstream :00 Pelican run)
	t1 := time.Date(2026, 12, 11, 2, 5, 0, 0, loc)
	require.Equal(t, time.Date(2026, 12, 11, 2, 10, 0, 0, loc), NextAlignedSyncTime(t1, 30, 10, loc))

	// 02:10:01 -> 02:40
	t2 := time.Date(2026, 12, 11, 2, 10, 1, 0, loc)
	require.Equal(t, time.Date(2026, 12, 11, 2, 40, 0, 0, loc), NextAlignedSyncTime(t2, 30, 10, loc))

	// 02:45 -> 03:10
	t3 := time.Date(2026, 12, 11, 2, 45, 0, 0, loc)
	require.Equal(t, time.Date(2026, 12, 11, 3, 10, 0, 0, loc), NextAlignedSyncTime(t3, 30, 10, loc))

	// Hourly mode: 02:11 -> 03:10
	require.Equal(t, time.Date(2026, 12, 11, 3, 10, 0, 0, loc), NextAlignedSyncTime(t2, 60, 10, loc))
}

func TestUpstreamMonitorSyncFullLifecycleAndAutoRelogin(t *testing.T) {
	var loginCalls atomic.Int32
	const validToken = "fresh-jwt-token-1234567890"
	const expiredToken = "expired-jwt-token-0000"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			loginCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"access_token":"` + validToken + `"}}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+validToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"UNAUTHORIZED","message":"token expired"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/channel-monitor-v4/matrix":
			_, _ = w.Write([]byte(`{
				"code": 0,
				"message": "success",
				"data": {
					"coverage": {
						"requested_start": "2026-12-09T00:00:00Z",
						"requested_end": "2026-12-11T00:00:00Z",
						"data_through": "2026-12-10T23:55:00Z",
						"bucket_seconds": 3600
					},
					"items": [
						{
							"monitor_id": 10,
							"group_id": 105,
							"monitor_name": "claude",
							"group_name": "claude",
							"platform": "anthropic",
							"models": ["claude-opus-5-5"],
							"primary_model": "claude-opus-5-5",
							"metrics": {"has_requests": true, "success_rate": 0.9708},
							"buckets": [
								{"bucket_start": "2026-12-10T23:00:00Z", "metrics": {"has_requests": true, "success_rate": 0.98, "cache_rate": 0.92, "error_rate": 0.02, "ttft": {"p50_ms": 4200}}, "health": {"ttft": "healthy", "cache": "healthy", "error_rate": "healthy"}}
							]
						},
						{
							"monitor_id": 1,
							"group_id": 2,
							"monitor_name": "gpt",
							"group_name": "企业级稳定！散户专用0.2整体倍率，6.1sol、6.2sol是0.3倍率",
							"platform": "openai",
							"models": ["gpt-6.1-sol"],
							"primary_model": "gpt-6.1-sol",
							"metrics": {"has_requests": true, "success_rate": 0.9965},
							"buckets": [
								{"bucket_start": "2026-12-10T23:00:00Z", "metrics": {"has_requests": true, "success_rate": 0.996, "cache_rate": 0.95, "error_rate": 0.004, "ttft": {"p50_ms": 5000}}, "health": {"ttft": "healthy", "cache": "healthy", "error_rate": "healthy"}}
							],
							"artworks": [
								{"id": "art-1", "monitor_id": 1, "group_id": 2, "platform": "openai", "model": "gpt-6.1-sol", "scheduled_at": "2026-12-10T23:00:00Z", "started_at": "2026-12-10T23:00:03Z", "duration_ms": 78900, "status": "passed", "svg_content": "<svg xmlns=\"http://www.w3.org/2000/svg\" onload=\"alert(1)\"><script>alert(2)</script><circle cx=\"50\" cy=\"50\" r=\"20\"/></svg>"}
							]
						}
					]
				}
			}`))
		case "/api/v1/account-pool/access":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"visible":true}}`))
		case "/api/v1/channel-monitor-v4/claude-pool":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"updated":1796930181,"sync_failed":false,"columns":{"name":true,"platform":true,"status":true,"usage":true},"accounts":[{"plan":"Pro","status":"正常","scheduled":true,"priority":50,"five":45,"five_end":1796939679,"seven":19,"seven_end":1797371679}]}}`))
		case "/api/v1/account-pool/groups/105":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"configured":false,"accounts":[]}}`))
		case "/api/v1/account-pool/groups/2":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"configured":true,"server_time":"2026-12-10T23:55:00Z","columns":{"name":true,"platform":true,"status":true,"usage":true,"iq":true,"source":true},"accounts":[{"masked_email":"dan*******@gmail.com","name":"dan*******@gmail.com","platform":"openai","plan":"pro","status":"normal","iq_answer":21,"source":"synced","windows":[{"window":"7d","used_percent":60,"reset_at":"2026-12-15T02:37:36Z"}]}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	repo := newUpstreamMonitorSettingRepoStub()
	settingSvc := NewSettingService(repo, nil)
	dataDir := t.TempDir()
	svc := NewUpstreamMonitorSyncService(settingSvc, nil, dataDir)
	svc.SetHTTPClientForTest(srv.Client())

	// 1) Save config with expired token + email/password -> secrets redacted in view.
	view, err := svc.UpdateConfig(context.Background(), UpstreamMonitorSyncConfigInput{
		Enabled:                 true,
		UpstreamBaseURL:         srv.URL,
		BearerToken:             expiredToken,
		UpstreamEmail:           "ops@example.test",
		UpstreamPassword:        "secret-pass",
		SyncIntervalMinutes:     30,
		SyncOffsetMinutes:       10,
		Timezone:                "Asia/Shanghai",
		ShowAccountPool:         true,
		HideUpstreamPricingText: true,
	})
	require.NoError(t, err)
	require.True(t, view.HasBearerToken)
	require.True(t, view.HasPassword)
	require.NotEqual(t, expiredToken, view.BearerTokenPreview)

	// 2) SyncNow hits 401 -> auto re-login -> succeeds and caches everything.
	status, err := svc.SyncNow(context.Background())
	require.NoError(t, err)
	require.Equal(t, int32(1), loginCalls.Load())
	require.Equal(t, 2, status.GroupCount)
	require.Equal(t, 1, status.ArtworkCount)
	require.Equal(t, 1, status.ClaudePoolCount)
	require.Equal(t, 1, status.GroupPoolCounts[2])
	require.Empty(t, status.LastError)

	// 3) Viewer matrix sanitizes upstream pricing ad text & dangerous SVG scripts.
	matrix, err := svc.GetViewerMatrix(context.Background(), ChannelMonitorV2Filter{}, false)
	require.NoError(t, err)
	require.Equal(t, "upstream_cache", matrix.SyncMeta.Source)
	require.Len(t, matrix.Items, 2)
	require.Equal(t, "claude", matrix.Items[0].MonitorName)
	require.True(t, matrix.Items[0].HasClaudePool)
	require.Equal(t, "gpt", matrix.Items[1].MonitorName)
	require.NotContains(t, matrix.Items[1].GroupName, "倍率")
	require.Equal(t, "OpenAI 企业级高可用号池", matrix.Items[1].GroupName)
	require.True(t, matrix.Items[1].HasGroupPool)
	require.Len(t, matrix.Items[1].Artworks, 1)
	svg := matrix.Items[1].Artworks[0].SVGContent
	require.NotContains(t, strings.ToLower(svg), "<script")
	require.NotContains(t, strings.ToLower(svg), "onload=")
	require.Contains(t, svg, "<circle")

	// 4) Account pools served directly from cache.
	require.True(t, svc.GetAccountPoolVisible(context.Background()))
	require.Len(t, svc.GetClaudePool(context.Background()).Accounts, 1)
	gp := svc.GetGroupPool(context.Background(), 2)
	require.True(t, gp.Configured)
	require.Len(t, gp.Accounts, 1)
	require.Equal(t, "dan*******@gmail.com", gp.Accounts[0].MaskedEmail)

	// 5) Updating config with empty secrets preserves stored secrets + applies GroupOverrides.
	view2, err := svc.UpdateConfig(context.Background(), UpstreamMonitorSyncConfigInput{
		Enabled:                 true,
		UpstreamBaseURL:         srv.URL,
		UpstreamEmail:           "ops@example.test",
		SyncIntervalMinutes:     30,
		SyncOffsetMinutes:       10,
		Timezone:                "Asia/Shanghai",
		ShowAccountPool:         true,
		HideUpstreamPricingText: true,
		GroupOverrides: map[string]UpstreamMonitorGroupOverride{
			"gpt": {DisplayName: "GPT 主力通道", Description: "自营高稳 GPT 号池"},
		},
	})
	require.NoError(t, err)
	require.True(t, view2.HasBearerToken)
	require.True(t, view2.HasPassword)

	matrix2, err := svc.GetViewerMatrix(context.Background(), ChannelMonitorV2Filter{}, false)
	require.NoError(t, err)
	require.Equal(t, "GPT 主力通道", matrix2.Items[1].MonitorName)
	require.Equal(t, "自营高稳 GPT 号池", matrix2.Items[1].GroupName)

	// 6) Disk persistence: new service instance loads cache immediately without hitting upstream.
	svcReloaded := NewUpstreamMonitorSyncService(settingSvc, nil, dataDir)
	matrixReloaded, err := svcReloaded.GetViewerMatrix(context.Background(), ChannelMonitorV2Filter{}, false)
	require.NoError(t, err)
	require.Equal(t, "upstream_cache", matrixReloaded.SyncMeta.Source)
	require.Len(t, matrixReloaded.Items, 2)
	rawBytes, err := json.Marshal(matrixReloaded)
	require.NoError(t, err)
	require.Contains(t, string(rawBytes), "GPT 主力通道")
}
