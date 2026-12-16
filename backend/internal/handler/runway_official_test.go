package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestFormatOfficialVideoResponse_AllProtocols(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "https://dumisy.cn/api/v1/tasks/runway:abc123", nil)
	c.Request.Host = "dumisy.cn"

	now := time.Unix(1797200000, 0).UTC()
	job := &service.RunwayVideoJob{
		ID:         "runway:abc123",
		Model:      service.RunwayModelHappyWan,
		Duration:   5,
		Resolution: "720p",
		Status:     "succeeded",
		Settled:    true,
		CreatedAt:  now,
		Task: service.RunwayTask{
			ID:       "up-1",
			Status:   "succeeded",
			VideoURL: "https://cdn.runwayml.com/demo.mp4",
		},
	}

	// 1. DashScope / HappyWan
	ds := formatOfficialVideoResponse(c, nil, job, service.RunwayProtocolDashScope, false)
	dsOut, ok := ds["output"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "runway:abc123", dsOut["task_id"])
	require.Equal(t, "SUCCEEDED", dsOut["task_status"])
	require.Equal(t, "https://cdn.runwayml.com/demo.mp4", dsOut["video_url"])

	// 2. Volcengine Ark / Seedance
	ark := formatOfficialVideoResponse(c, nil, job, service.RunwayProtocolArkSeedance, false)
	require.Equal(t, "runway:abc123", ark["id"])
	require.Equal(t, "succeeded", ark["status"])
	arkContent, ok := ark["content"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "https://cdn.runwayml.com/demo.mp4", arkContent["video_url"])

	// 3. Kling AI
	kling := formatOfficialVideoResponse(c, nil, job, service.RunwayProtocolKling, false)
	require.Equal(t, 0, kling["code"])
	require.Equal(t, "SUCCEED", kling["message"])
	klingData, ok := kling["data"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "succeed", klingData["task_status"])
	klingRes, ok := klingData["task_result"].(map[string]any)
	require.True(t, ok)
	klingVideos, ok := klingRes["videos"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, klingVideos, 1)
	require.Equal(t, "https://cdn.runwayml.com/demo.mp4", klingVideos[0]["url"])
	require.Equal(t, "5", klingVideos[0]["duration"])

	// 4. MiniMax Hailuo
	mmCreate := formatOfficialVideoResponse(c, nil, job, service.RunwayProtocolMiniMax, true)
	require.Equal(t, "runway:abc123", mmCreate["task_id"])
	mmQuery := formatOfficialVideoResponse(c, nil, job, service.RunwayProtocolMiniMax, false)
	require.Equal(t, "Success", mmQuery["status"])
	require.Equal(t, "runway:abc123", mmQuery["file_id"])
	require.Equal(t, "https://cdn.runwayml.com/demo.mp4", mmQuery["video_url"])

	// 5. Google Veo LRO
	veo := formatOfficialVideoResponse(c, nil, job, service.RunwayProtocolGoogleVeo, false)
	require.Equal(t, "operations/runway:abc123", veo["name"])
	require.Equal(t, true, veo["done"])
	veoResp, ok := veo["response"].(map[string]any)
	require.True(t, ok)
	preds, ok := veoResp["predictions"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, preds, 1)
	require.Equal(t, "https://cdn.runwayml.com/demo.mp4", preds[0]["uri"])

	// 6. Lightricks LTX
	ltx := formatOfficialVideoResponse(c, nil, job, service.RunwayProtocolLTX, false)
	require.Equal(t, "completed", ltx["status"])
	ltxOuts, ok := ltx["outputs"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, ltxOuts, 1)
	require.Equal(t, "https://cdn.runwayml.com/demo.mp4", ltxOuts[0]["url"])
}

func TestIsVeoPredictLongRunningRequest(t *testing.T) {
	model, ok := IsVeoPredictLongRunningRequest("/veo-3.1-generate-preview:predictLongRunning")
	require.True(t, ok)
	require.Equal(t, "veo-3.1-generate-preview", model)

	_, ok = IsVeoPredictLongRunningRequest("/gemini-2.5-pro:generateContent")
	require.False(t, ok)
}

func TestRunwayRound3OfficialFailureCodesMiniMaxCreateAndBridgeMessage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "https://dumisy.cn/v1/video_generation", nil)

	var failedJob service.RunwayVideoJob
	require.NoError(t, json.Unmarshal([]byte(`{
		"id": "runway:fail-1",
		"model": "seedance-2-5",
		"duration": 15,
		"resolution": "1080p",
		"status": "failed",
		"failure": "upstream_insufficient_credits",
		"submission_error": {"stage": "submit_task", "http_status": 400, "code": "insufficient_credits"}
	}`), &failedJob))

	// 1. MiniMax create must report status_code=1000 (not 0/success) when creation immediately failed.
	mmCreate := formatOfficialVideoResponse(c, nil, &failedJob, service.RunwayProtocolMiniMax, true)
	require.Equal(t, "Fail", mmCreate["status"])
	mmBase, ok := mmCreate["base_resp"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, 1000, mmBase["status_code"])
	require.Equal(t, "upstream_insufficient_credits", mmBase["status_msg"])

	// 2. DashScope, Ark, and LTX propagate structured submission_error.code.
	ds := formatOfficialVideoResponse(c, nil, &failedJob, service.RunwayProtocolDashScope, true)
	dsOut := ds["output"].(map[string]any)
	require.Equal(t, "insufficient_credits", dsOut["code"])
	require.Equal(t, "upstream_insufficient_credits", dsOut["message"])

	ark := formatOfficialVideoResponse(c, nil, &failedJob, service.RunwayProtocolArkSeedance, true)
	arkErr := ark["error"].(map[string]any)
	require.Equal(t, "insufficient_credits", arkErr["code"])

	ltx := formatOfficialVideoResponse(c, nil, &failedJob, service.RunwayProtocolLTX, true)
	ltxErr := ltx["error"].(map[string]any)
	require.Equal(t, "insufficient_credits", ltxErr["type"])

	// 3. Bridge seedanceTaskMessage includes submission_error.code & supports upstream_insufficient_credits,
	// while keeping legacy formatting intact when code is omitted.
	twWithCode := &seedanceTaskWriter{body: *bytes.NewBufferString(`{"failure_reason":"upstream_insufficient_credits","submission_error":{"stage":"submit_task","http_status":400,"code":"insufficient_credits"}}`)}
	require.Equal(t, "upstream_insufficient_credits (submit_task, HTTP 400, insufficient_credits)", seedanceTaskMessage(twWithCode, "fallback"))

	twLegacy := &seedanceTaskWriter{body: *bytes.NewBufferString(`{"failure_reason":"upstream_rejected","submission_error":{"stage":"submit_task","http_status":400}}`)}
	require.Equal(t, "upstream_rejected (submit_task, HTTP 400)", seedanceTaskMessage(twLegacy, "fallback"))

	// 4. Immediate failure predicate fails fast on terminal create states and polls queued/running.
	require.True(t, isImmediateVideoCreateFailure("failed"))
	require.True(t, isImmediateVideoCreateFailure("cancelled"))
	require.True(t, isImmediateVideoCreateFailure("submission_unknown"))
	require.False(t, isImmediateVideoCreateFailure("queued"))
	require.False(t, isImmediateVideoCreateFailure("running"))
}
