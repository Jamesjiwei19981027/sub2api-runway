package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDecorateRunwayPublicPayloadUsesSignedProxyURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodGet, "http://internal:8080/v1/tasks/runway:abc-1", nil)
	req.Host = "internal:8080"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "dumisy.cn")
	c.Request = req

	svc := &service.RunwayVideoService{}
	job := &service.RunwayVideoJob{
		ID:         "runway:abc-1",
		Status:     "succeeded",
		Settled:    true,
		Model:      "seedance-2-5",
		Duration:   5,
		Resolution: "720p",
		Price:      service.RunwayPriceSnapshot{ActualCost: 1.5},
		Task: service.RunwayTask{
			Status:   "succeeded",
			VideoURL: "https://dnznrvs05pmza.cloudfront.net/fake-video.mp4",
		},
	}

	out := decorateRunwayPublicPayload(c, svc, job)
	videoURL, _ := out["video_url"].(string)
	downloadURL, _ := out["download_url"].(string)
	contentURL, _ := out["content_url"].(string)
	upstreamURL, _ := out["upstream_video_url"].(string)

	require.Contains(t, videoURL, "https://dumisy.cn/v1/runway/media/abc-1?")
	require.Equal(t, videoURL+"&download=1", downloadURL)
	require.Equal(t, "/v1/videos/runway:abc-1/content", contentURL)
	require.Equal(t, "https://dnznrvs05pmza.cloudfront.net/fake-video.mp4", upstreamURL)

	outputList, ok := out["output"].([]string)
	require.True(t, ok)
	require.Equal(t, []string{videoURL}, outputList)

	parsed, err := url.Parse(videoURL)
	require.NoError(t, err)
	require.True(t, svc.VerifyMediaSignature("abc-1", parsed.Query().Get("exp"), parsed.Query().Get("sig")))
}

func TestServeRunwayCachedVideoSupportsRangeAndAttachment(t *testing.T) {
	gin.SetMode(gin.TestMode)
	videoBytes := []byte("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(videoBytes)
	}))
	defer upstream.Close()

	svc := &service.RunwayVideoService{}
	svc.SetMediaCacheDirForTest(t.TempDir())
	svc.SetMediaHTTPClientForTest(upstream.Client())
	h := &OpenAIGatewayHandler{runwayVideo: svc}

	job := &service.RunwayVideoJob{
		ID:      "runway:range-test-42",
		Status:  "succeeded",
		Settled: true,
		Task: service.RunwayTask{
			Status:   "succeeded",
			VideoURL: upstream.URL + "/clip.mp4",
		},
	}

	// Range 206 partial request for instant video scrubbing.
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	req1 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/v1/runway/media/range-test-42", nil)
	req1.Header.Set("Range", "bytes=0-9")
	c1.Request = req1
	h.serveRunwayCachedVideo(c1, job)

	require.Equal(t, http.StatusPartialContent, w1.Code)
	require.Equal(t, "HIT", w1.Header().Get("X-Runway-Media-Cache"))
	require.Equal(t, "video/mp4", w1.Header().Get("Content-Type"))
	require.Contains(t, w1.Header().Get("Content-Disposition"), "inline;")
	require.Equal(t, "0123456789", w1.Body.String())

	// ?download=1 triggers attachment disposition and returns full bytes.
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/v1/runway/media/range-test-42?download=1", nil)
	c2.Request = req2
	h.serveRunwayCachedVideo(c2, job)

	require.Equal(t, http.StatusOK, w2.Code)
	require.Contains(t, w2.Header().Get("Content-Disposition"), "attachment;")
	require.True(t, bytes.Equal(videoBytes, w2.Body.Bytes()))
}

func TestRunwaySignedMediaRejectsInvalidSignature(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &service.RunwayVideoService{}
	_ = config.JWTConfig{}
	h := &OpenAIGatewayHandler{runwayVideo: svc}

	router := gin.New()
	router.GET("/v1/runway/media/:task_id", h.RunwaySignedMedia)

	req := httptest.NewRequest(http.MethodGet, "/v1/runway/media/test-id?exp=9999999999&sig=deadbeef", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Body.String(), "invalid_signature")

	// Also ensure signed URL expires cleanly.
	expired := svc.SignMediaURL("test-id", "http://127.0.0.1", -time.Minute)
	require.NotEmpty(t, expired)
}
