//go:build unit

package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type v4HandlerSettingRepoStub struct {
	mu   sync.RWMutex
	data map[string]string
}

func (s *v4HandlerSettingRepoStub) Get(_ context.Context, key string) (*service.Setting, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	if !ok {
		return nil, service.ErrSettingNotFound
	}
	return &service.Setting{Key: key, Value: v}, nil
}
func (s *v4HandlerSettingRepoStub) GetValue(ctx context.Context, key string) (string, error) {
	item, err := s.Get(ctx, key)
	if err != nil {
		return "", err
	}
	return item.Value, nil
}
func (s *v4HandlerSettingRepoStub) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
	return nil
}
func (s *v4HandlerSettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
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
func (s *v4HandlerSettingRepoStub) SetMultiple(_ context.Context, values map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range values {
		s.data[k] = v
	}
	return nil
}
func (s *v4HandlerSettingRepoStub) GetAll(_ context.Context) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.data))
	for k, v := range s.data {
		out[k] = v
	}
	return out, nil
}
func (s *v4HandlerSettingRepoStub) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

func TestChannelMonitorV4AndAdminSyncHTTPHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const upstreamToken = "test-upstream-token-abcdef123456"
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+upstreamToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"UNAUTHORIZED"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/channel-monitor-v4/matrix":
			_, _ = w.Write([]byte(`{
				"code": 0, "message": "success",
				"data": {
					"coverage": {"requested_start": "2026-12-09T00:00:00Z", "requested_end": "2026-12-11T00:00:00Z", "data_through": "2026-12-10T23:52:00Z", "bucket_seconds": 3600},
					"items": [{
						"monitor_id": 1, "group_id": 2, "monitor_name": "gpt",
						"group_name": "散户专用0.2整体倍率", "platform": "openai",
						"models": ["gpt-6.1-sol"], "primary_model": "gpt-6.1-sol",
						"metrics": {"has_requests": true, "success_rate": 0.9965},
						"buckets": [],
						"artworks": [{"id": "1", "model": "gpt-6.1-sol", "scheduled_at": "2026-12-10T23:00:00Z", "duration_ms": 75000, "status": "passed", "svg_content": "<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>"}]
					}]
				}
			}`))
		case "/api/v1/account-pool/access":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"visible":true}}`))
		case "/api/v1/account-pool/groups/2":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"configured":true,"server_time":"2026-12-10T23:52:00Z","columns":{"name":true,"platform":true,"status":true,"usage":true,"iq":true,"source":true},"accounts":[{"masked_email":"abc*****@gmail.com","platform":"openai","plan":"pro","status":"normal","iq_answer":29,"source":"synced"}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()

	settingRepo := &v4HandlerSettingRepoStub{data: map[string]string{}}
	settingSvc := service.NewSettingService(settingRepo, nil)
	syncSvc := service.NewUpstreamMonitorSyncService(settingSvc, nil, t.TempDir())
	syncSvc.SetHTTPClientForTest(upstreamSrv.Client())

	v2Handler := NewChannelMonitorV2Handler(nil, nil)
	v2Handler.SetUpstreamMonitorSync(syncSvc)
	adminSyncHandler := adminhandler.NewUpstreamMonitorSyncHandler(syncSvc)

	r := gin.New()
	r.PUT("/api/v1/admin/upstream-monitor-sync/config", adminSyncHandler.UpdateConfig)
	r.GET("/api/v1/admin/upstream-monitor-sync/config", adminSyncHandler.GetConfig)
	r.POST("/api/v1/admin/upstream-monitor-sync/sync", adminSyncHandler.TriggerSync)
	r.GET("/api/v1/admin/upstream-monitor-sync/status", adminSyncHandler.GetStatus)
	r.GET("/api/v1/channel-monitor-v4/matrix", v2Handler.V4Matrix)
	r.GET("/api/v1/channel-monitor-v4/claude-pool", v2Handler.V4ClaudePool)
	r.GET("/api/v1/account-pool/access", v2Handler.V4AccountPoolAccess)
	r.GET("/api/v1/account-pool/groups/:group_id", v2Handler.V4GroupAccountPool)

	// 1) Admin configures upstream sync
	cfgPayload := `{"enabled":true,"upstream_base_url":"` + upstreamSrv.URL + `","bearer_token":"` + upstreamToken + `","sync_interval_minutes":30,"sync_offset_minutes":10,"timezone":"Asia/Shanghai","show_account_pool":true,"hide_upstream_pricing_text":true}`
	recPut := httptest.NewRecorder()
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/admin/upstream-monitor-sync/config", bytes.NewBufferString(cfgPayload))
	reqPut.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(recPut, reqPut)
	require.Equal(t, http.StatusOK, recPut.Code, recPut.Body.String())
	require.True(t, gjson.GetBytes(recPut.Body.Bytes(), "data.has_bearer_token").Bool())
	require.NotContains(t, recPut.Body.String(), upstreamToken, "raw token must never be echoed back")

	// 2) Admin triggers manual sync
	recSync := httptest.NewRecorder()
	r.ServeHTTP(recSync, httptest.NewRequest(http.MethodPost, "/api/v1/admin/upstream-monitor-sync/sync", nil))
	require.Equal(t, http.StatusOK, recSync.Code, recSync.Body.String())
	require.Equal(t, int64(1), gjson.GetBytes(recSync.Body.Bytes(), "data.group_count").Int())
	require.Equal(t, int64(1), gjson.GetBytes(recSync.Body.Bytes(), "data.artwork_count").Int())

	// 3) User reads V4 matrix -> sanitized description, upstream_cache source
	recMat := httptest.NewRecorder()
	r.ServeHTTP(recMat, httptest.NewRequest(http.MethodGet, "/api/v1/channel-monitor-v4/matrix", nil))
	require.Equal(t, http.StatusOK, recMat.Code, recMat.Body.String())
	require.Equal(t, "upstream_cache", gjson.GetBytes(recMat.Body.Bytes(), "data.sync_meta.source").String())
	require.Equal(t, "OpenAI 企业级高可用号池", gjson.GetBytes(recMat.Body.Bytes(), "data.items.0.group_name").String())

	// 4) User reads account pool access & group pool
	recAcc := httptest.NewRecorder()
	r.ServeHTTP(recAcc, httptest.NewRequest(http.MethodGet, "/api/v1/account-pool/access", nil))
	require.Equal(t, http.StatusOK, recAcc.Code)
	require.True(t, gjson.GetBytes(recAcc.Body.Bytes(), "data.visible").Bool())

	recPool := httptest.NewRecorder()
	r.ServeHTTP(recPool, httptest.NewRequest(http.MethodGet, "/api/v1/account-pool/groups/2?version=4", nil))
	require.Equal(t, http.StatusOK, recPool.Code)
	require.True(t, gjson.GetBytes(recPool.Body.Bytes(), "data.configured").Bool())
	require.Equal(t, "abc*****@gmail.com", gjson.GetBytes(recPool.Body.Bytes(), "data.accounts.0.masked_email").String())

	// 5) Invalid group_id returns 400
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "/api/v1/account-pool/groups/invalid", nil))
	require.Equal(t, http.StatusBadRequest, recBad.Code)
}

func TestRunwayBridgeSmartMultimodalImageMapping(t *testing.T) {
	// 1) Model supporting first+end keyframes (no reference_images) with 2 attached images -> prompt_image + end_frame_image.
	path, req := buildRunwayBridgeRequest(
		[]byte(`{"model":"veo3_1"}`),
		"veo3_1",
		"smooth transition from frame 1 to frame 2",
		[]string{"https://example.com/start.png", "https://example.com/end.png"},
	)
	require.Equal(t, EndpointRunwayImageToVideo, path)
	require.Equal(t, "https://example.com/start.png", req["prompt_image"])
	require.Equal(t, "https://example.com/end.png", req["end_frame_image"])
	require.Nil(t, req["reference_images"])

	// 2) Seedance 2.5 with 1 image + explicit @图片1 reference tag -> reference_images.
	path2, req2 := buildRunwayBridgeRequest(
		[]byte(`{"model":"seedance-2-5"}`),
		"seedance-2-5",
		"以 @图片1 中的白发女为主角在舞台起舞",
		[]string{"https://example.com/hero.png"},
	)
	require.Equal(t, EndpointRunwayImageToVideo, path2)
	require.Nil(t, req2["prompt_image"])
	require.Equal(t, []string{"https://example.com/hero.png"}, req2["reference_images"])

	// 3) Seedance 2.5 with 1 image and NO @ reference tag -> keeps prompt_image (first_frame) backward-compatibility.
	path3, req3 := buildRunwayBridgeRequest(
		[]byte(`{"model":"seedance-2-5"}`),
		"seedance-2-5",
		"camera slowly zooms in",
		[]string{"https://example.com/frame0.png"},
	)
	require.Equal(t, EndpointRunwayImageToVideo, path3)
	require.Equal(t, "https://example.com/frame0.png", req3["prompt_image"])
	require.Nil(t, req3["reference_images"])
}
