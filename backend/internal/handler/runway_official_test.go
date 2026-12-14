package handler

import (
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
