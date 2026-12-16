package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRunwayNormalizeInboundEndpoint(t *testing.T) {
	require.Equal(t, EndpointRunwayTextToVideo, NormalizeInboundEndpoint("/v1/text_to_video"))
	require.Equal(t, EndpointRunwayImageToVideo, NormalizeInboundEndpoint("/v1/image_to_video"))
	require.Equal(t, EndpointRunwayTasks, NormalizeInboundEndpoint("/v1/tasks/runway:12345"))
	require.Equal(t, EndpointRunwayTasks, NormalizeInboundEndpoint("/v1/tasks"))
}

func TestWriteRunwayModelsListReturnsAllModelsInOpenAIFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)

	ids := defaultModelIDsForPlatform(service.PlatformRunway)
	require.Len(t, ids, 41)

	writeModelsList(c, service.PlatformRunway, ids)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Object string `json:"object"`
		Data   []struct {
			ID          string `json:"id"`
			Object      string `json:"object"`
			OwnedBy     string `json:"owned_by"`
			Type        string `json:"type"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Equal(t, "list", resp.Object)
	require.Len(t, resp.Data, 41)

	seen := make(map[string]string, len(resp.Data))
	for _, m := range resp.Data {
		require.Equal(t, "model", m.Object)
		require.Equal(t, "runway", m.OwnedBy)
		require.Equal(t, "model", m.Type)
		require.NotEmpty(t, m.DisplayName)
		seen[m.ID] = m.DisplayName
	}
	require.Equal(t, "Seedance 2.5", seen[service.RunwayModelSeedance25])
	require.Equal(t, "Kling 4.0", seen[service.RunwayModelKling4])
	require.Equal(t, "Gen-4.5", seen[service.RunwayModelGen45])
	require.Equal(t, "Veo 3.1", seen[service.RunwayModelVeo31])
	require.Equal(t, "FLUX 3 Video", seen[service.RunwayModelFlux3Video])
}

func TestRunwayDispatchAndBridgeRequestBuilders(t *testing.T) {
	gin.SetMode(gin.TestMode)

	runwayKey := &service.APIKey{Group: &service.Group{Platform: service.PlatformRunway}}
	openAIKey := &service.APIKey{Group: &service.Group{Platform: service.PlatformOpenAI}}
	compositeKey := &service.APIKey{Group: &service.Group{Platform: service.PlatformComposite}}

	cRunway, _ := gin.CreateTestContext(httptest.NewRecorder())
	cRunway.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	for _, spec := range service.AllRunwayModelSpecs() {
		require.True(t, shouldDispatchRunwayVideo(cRunway, runwayKey, spec.ID), "model=%s", spec.ID)
		require.True(t, shouldHandleVideoResponsesBridge(cRunway, runwayKey, spec.ID), "model=%s", spec.ID)
	}
	require.False(t, shouldDispatchRunwayVideo(cRunway, runwayKey, "gpt-5"))

	// OpenAI group keeps seedance-2-5 on Ark SeedanceTasks, never Runway.
	cOpenAI, _ := gin.CreateTestContext(httptest.NewRecorder())
	cOpenAI.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	require.False(t, shouldDispatchRunwayVideo(cOpenAI, openAIKey, service.RunwayModelSeedance25))
	require.True(t, shouldHandleVideoResponsesBridge(cOpenAI, openAIKey, service.RunwayModelSeedance25))
	require.False(t, shouldHandleVideoResponsesBridge(cOpenAI, openAIKey, service.RunwayModelKling4))

	// Composite group resolves all Runway models to PlatformRunway via DetectModelPlatform.
	cComp, _ := gin.CreateTestContext(httptest.NewRecorder())
	cComp.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ensureCompositeTargetPlatform(cComp, compositeKey, service.RunwayModelGen45)
	require.True(t, shouldDispatchRunwayVideo(cComp, compositeKey, service.RunwayModelGen45))
	require.True(t, openAICompatibleTextTargetAllowed(cComp, compositeKey, service.RunwayModelGen45))

	// Responses prompt + image extraction + optional video fields forwarding.
	respBody := []byte(`{
		"model": "kling_4",
		"input": [{"role": "user", "content": [
			{"type": "input_text", "text": "Sunset over Tokyo"},
			{"type": "input_image", "image_url": "https://cdn.example.com/frame.png"}
		]}],
		"duration": 5,
		"resolution": "1080p",
		"aspect_ratio": "9:16",
		"generate_audio": false,
		"hdr": true
	}`)
	prompt, imgs := extractResponsesPromptAndImages(gjson.GetBytes(respBody, "input"))
	require.Equal(t, "Sunset over Tokyo", prompt)
	require.Equal(t, []string{"https://cdn.example.com/frame.png"}, imgs)

	createPath, req := buildRunwayBridgeRequest(respBody, "kling_4", prompt, imgs)
	require.Equal(t, EndpointRunwayImageToVideo, createPath)
	require.Equal(t, "kling_4", req["model"])
	require.Equal(t, "Sunset over Tokyo", req["prompt_text"])
	require.Equal(t, "https://cdn.example.com/frame.png", req["prompt_image"])
	require.Equal(t, 5, req["duration"])
	require.Equal(t, "1080p", req["resolution"])
	require.Equal(t, "9:16", req["ratio"])
	require.Equal(t, false, req["generate_audio"])
	require.Equal(t, true, req["hdr"])

	// Chat Completions extraction (single image -> prompt_image; multiple images -> reference_images).
	chatBody := []byte(`{
		"model": "veo3_1",
		"messages": [
			{"role": "system", "content": "ignore"},
			{"role": "user", "content": [
				{"type": "text", "text": "Cinematic drone shot"},
				{"type": "image_url", "image_url": {"url": "https://cdn.example.com/start.jpg"}}
			]}
		],
		"duration_seconds": 8,
		"resolution": "1080p"
	}`)
	chatPrompt, chatImgs := extractChatPromptAndImages(gjson.GetBytes(chatBody, "messages"))
	require.Equal(t, "Cinematic drone shot", chatPrompt)
	require.Equal(t, []string{"https://cdn.example.com/start.jpg"}, chatImgs)
	chatPath, chatReq := buildRunwayBridgeRequest(chatBody, "veo3_1", chatPrompt, chatImgs)
	require.Equal(t, EndpointRunwayImageToVideo, chatPath)
	require.Equal(t, 8, chatReq["duration"])
	require.Equal(t, "1080p", chatReq["resolution"])

	multiChatBody := []byte(`{
		"model": "seedance-2-5",
		"messages": [
			{"role": "user", "content": [
				{"type": "text", "text": "@图片1 脸部，@图片2 三视图"},
				{"type": "image_url", "image_url": {"url": "https://cdn.example.com/face.jpg"}},
				{"type": "image_url", "image_url": {"url": "https://cdn.example.com/sheet.jpg"}}
			]}
		],
		"duration": 10,
		"resolution": "720p"
	}`)
	multiPrompt, multiImgs := extractChatPromptAndImages(gjson.GetBytes(multiChatBody, "messages"))
	require.Equal(t, []string{"https://cdn.example.com/face.jpg", "https://cdn.example.com/sheet.jpg"}, multiImgs)
	multiPath, multiReq := buildRunwayBridgeRequest(multiChatBody, "seedance-2-5", multiPrompt, multiImgs)
	require.Equal(t, EndpointRunwayImageToVideo, multiPath)
	require.Nil(t, multiReq["prompt_image"])
	require.Equal(t, []string{"https://cdn.example.com/face.jpg", "https://cdn.example.com/sheet.jpg"}, multiReq["reference_images"])
}

func TestRunwayTasksImageToVideoValidationAndDelete501(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &OpenAIGatewayHandler{
		runwayVideo:         &service.RunwayVideoService{},
		billingCacheService: &service.BillingCacheService{},
	}
	groupID := int64(9)
	key := &service.APIKey{
		ID: 1, UserID: 2, User: &service.User{ID: 2, Balance: 100},
		GroupID: &groupID,
		Group:   &service.Group{ID: groupID, Platform: service.PlatformRunway},
	}

	// DELETE remains 501 Not Implemented.
	wDel := httptest.NewRecorder()
	cDel, _ := gin.CreateTestContext(wDel)
	cDel.Request = httptest.NewRequest(http.MethodDelete, "/v1/tasks/runway:abc", nil)
	cDel.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayTasks(cDel)
	require.Equal(t, http.StatusNotImplemented, wDel.Code)

	// POST /v1/image_to_video is no longer 501; without image it returns 400.
	wI2V := httptest.NewRecorder()
	cI2V, _ := gin.CreateTestContext(wI2V)
	cI2V.Request = httptest.NewRequest(http.MethodPost, "/v1/image_to_video", strings.NewReader(`{"model":"gen4_turbo","prompt":"waves"}`))
	cI2V.Request.Header.Set("Content-Type", "application/json")
	cI2V.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayTasks(cI2V)
	require.Equal(t, http.StatusBadRequest, wI2V.Code, wI2V.Body.String())
	require.Contains(t, wI2V.Body.String(), "reference_images is required")

	// POST /v1/image_to_video with reference_images + first_frame combined fails validation cleanly at 400.
	wCombo := httptest.NewRecorder()
	cCombo, _ := gin.CreateTestContext(wCombo)
	cCombo.Request = httptest.NewRequest(http.MethodPost, "/v1/image_to_video", strings.NewReader(`{"model":"seedance-2-5","prompt":"x","first_frame":"https://example.com/1.png","reference_images":["https://example.com/2.png"]}`))
	cCombo.Request.Header.Set("Content-Type", "application/json")
	cCombo.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayTasks(cCombo)
	require.Equal(t, http.StatusBadRequest, wCombo.Code, wCombo.Body.String())
	require.Contains(t, wCombo.Body.String(), "cannot be combined")
}

func TestRunwayVideoEstimatePricingAndModelsListPricing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &OpenAIGatewayHandler{
		runwayVideo: &service.RunwayVideoService{},
	}
	groupID := int64(12)
	key := &service.APIKey{
		ID: 5, UserID: 7, User: &service.User{ID: 7, Balance: 50},
		GroupID: &groupID,
		Group: &service.Group{
			ID:                   groupID,
			Name:                 "Video Pro",
			Platform:             service.PlatformRunway,
			RateMultiplier:       2.0,
			VideoRateIndependent: true,
			VideoRateMultiplier:  1.25,
			VideoModelPrices: service.NormalizeVideoModelPrices(map[string]map[string]float64{
				service.VideoPriceFamilyRunwaySeedance25: {"480p": 0.40, "720p": 0.60, "1080p": 1.36},
			}),
		},
	}

	// 1. POST /v1/videos/estimate without prompt succeeds with exact zero-charge calculation (8s * 0.40 * 1.25 = 4.00).
	wPost := httptest.NewRecorder()
	cPost, _ := gin.CreateTestContext(wPost)
	cPost.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/estimate", strings.NewReader(`{"model":"seedance-2-5","resolution":"480p","duration":8,"ratio":"16:9"}`))
	cPost.Request.Header.Set("Content-Type", "application/json")
	cPost.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayVideoEstimate(cPost)
	require.Equal(t, http.StatusOK, wPost.Code, wPost.Body.String())
	var quote service.RunwayVideoQuote
	require.NoError(t, json.Unmarshal(wPost.Body.Bytes(), &quote))
	require.True(t, quote.DryRun)
	require.False(t, quote.Billable)
	require.Equal(t, service.RunwayModelSeedance25, quote.Model)
	require.Equal(t, "480p", quote.Resolution)
	require.Equal(t, 8, quote.Duration)
	require.InDelta(t, 0.40, quote.BasePricePerSecondUSD, 1e-9)
	require.InDelta(t, 1.25, quote.EffectiveMultiplier, 1e-9)
	require.InDelta(t, 0.50, quote.EffectivePricePerSecondUSD, 1e-9)
	require.InDelta(t, 4.00, quote.EstimatedActualCostUSD, 1e-9)
	require.InDelta(t, 0.75, quote.AvailableResolutionsUSDPerSecond["720p"], 1e-9)

	// 2. GET /v1/videos/estimate query syntax works identically.
	wGet := httptest.NewRecorder()
	cGet, _ := gin.CreateTestContext(wGet)
	cGet.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/estimate?model=doubao-seedance-2-5&resolution=720p&duration=10", nil)
	cGet.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayVideoEstimate(cGet)
	require.Equal(t, http.StatusOK, wGet.Code, wGet.Body.String())
	require.InDelta(t, 7.50, gjson.GetBytes(wGet.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)

	// 3. Unpriced resolution (4k) returns 400 RUNWAY_PRICE_REQUIRED along with available configured resolutions.
	wUnpriced := httptest.NewRecorder()
	cUnpriced, _ := gin.CreateTestContext(wUnpriced)
	cUnpriced.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/estimate", strings.NewReader(`{"model":"seedance-2-5","resolution":"4k","duration":8}`))
	cUnpriced.Request.Header.Set("Content-Type", "application/json")
	cUnpriced.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayVideoEstimate(cUnpriced)
	require.Equal(t, http.StatusBadRequest, wUnpriced.Code, wUnpriced.Body.String())
	require.Equal(t, "RUNWAY_PRICE_REQUIRED", gjson.GetBytes(wUnpriced.Body.Bytes(), "error.code").String())
	require.InDelta(t, 0.50, gjson.GetBytes(wUnpriced.Body.Bytes(), "error.available_resolutions_usd_per_second.480p").Float(), 1e-9)

	// 4. GET /v1/videos/pricing lists all priced models for the key's group.
	wPricing := httptest.NewRecorder()
	cPricing, _ := gin.CreateTestContext(wPricing)
	cPricing.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/pricing", nil)
	cPricing.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayVideoPricing(cPricing)
	require.Equal(t, http.StatusOK, wPricing.Code, wPricing.Body.String())
	var catalog service.RunwayVideoPricingCatalog
	require.NoError(t, json.Unmarshal(wPricing.Body.Bytes(), &catalog))
	require.True(t, catalog.DryRun)
	require.Len(t, catalog.Models, 1)
	require.Equal(t, service.RunwayModelSeedance25, catalog.Models[0].Model)
	require.InDelta(t, 0.50, catalog.Models[0].EffectivePricesUSDPerSecond["480p"], 1e-9)
	require.NotNil(t, catalog.Models[0].DefaultDurationEstimateUSD)
	require.InDelta(t, 3.75, *catalog.Models[0].DefaultDurationEstimateUSD, 1e-9)

	// 5. GET /v1/models embeds live pricing.per_second_usd on Runway entries when API key context is present.
	wModels := httptest.NewRecorder()
	cModels, _ := gin.CreateTestContext(wModels)
	cModels.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	cModels.Set(string(middleware.ContextKeyAPIKey), key)
	writeRunwayModelsList(cModels, []string{service.RunwayModelSeedance25})
	require.Equal(t, http.StatusOK, wModels.Code)
	require.InDelta(t, 0.50, gjson.GetBytes(wModels.Body.Bytes(), "data.0.pricing.per_second_usd.480p").Float(), 1e-9)
	require.Equal(t, "/v1/videos/estimate", gjson.GetBytes(wModels.Body.Bytes(), "data.0.pricing.estimate_endpoint").String())
}
