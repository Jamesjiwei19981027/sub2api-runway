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
			AllowImageGeneration: true,
			RateMultiplier:       2.0,
			VideoRateIndependent: true,
			VideoRateMultiplier:  1.25,
			VideoModelPrices: service.NormalizeVideoModelPrices(map[string]map[string]float64{
				service.VideoPriceFamilyRunwaySeedance25: {"480p": 0.40, "720p": 0.60, "1080p": 1.36},
			}),
		},
	}

	// 1. POST /v1/videos/estimate without prompt succeeds with flat 1.0x override calculation (8s * 0.40 = 3.20; ignores text/video multipliers).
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
	require.InDelta(t, 1.0, quote.EffectiveMultiplier, 1e-9)
	require.InDelta(t, 0.40, quote.EffectivePricePerSecondUSD, 1e-9)
	require.InDelta(t, 3.20, quote.EstimatedActualCostUSD, 1e-9)
	require.InDelta(t, 0.60, quote.AvailableResolutionsUSDPerSecond["720p"], 1e-9)

	// 2. GET /v1/videos/estimate query syntax works identically (10s * 0.60 = 6.00).
	wGet := httptest.NewRecorder()
	cGet, _ := gin.CreateTestContext(wGet)
	cGet.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/estimate?model=doubao-seedance-2-5&resolution=720p&duration=10", nil)
	cGet.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayVideoEstimate(cGet)
	require.Equal(t, http.StatusOK, wGet.Code, wGet.Body.String())
	require.InDelta(t, 6.00, gjson.GetBytes(wGet.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)

	// 3. Unoverridden valid resolution (4k) automatically falls back to built-in auto-cost pricing (110 credits/s * 8s = 880 credits * $1.30/100 = $11.44).
	wAuto4k := httptest.NewRecorder()
	cAuto4k, _ := gin.CreateTestContext(wAuto4k)
	cAuto4k.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/estimate", strings.NewReader(`{"model":"seedance-2-5","resolution":"4k","duration":8}`))
	cAuto4k.Request.Header.Set("Content-Type", "application/json")
	cAuto4k.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayVideoEstimate(cAuto4k)
	require.Equal(t, http.StatusOK, wAuto4k.Code, wAuto4k.Body.String())
	require.Equal(t, service.RunwayPricingModeAutoCost, gjson.GetBytes(wAuto4k.Body.Bytes(), "pricing_source").String())
	require.InDelta(t, 11.44, gjson.GetBytes(wAuto4k.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)

	// 4. GET /v1/videos/pricing lists all 41 Runway models with overrides merged over auto-cost defaults.
	wPricing := httptest.NewRecorder()
	cPricing, _ := gin.CreateTestContext(wPricing)
	cPricing.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/pricing", nil)
	cPricing.Set(string(middleware.ContextKeyAPIKey), key)
	h.RunwayVideoPricing(cPricing)
	require.Equal(t, http.StatusOK, wPricing.Code, wPricing.Body.String())
	var catalog service.RunwayVideoPricingCatalog
	require.NoError(t, json.Unmarshal(wPricing.Body.Bytes(), &catalog))
	require.True(t, catalog.DryRun)
	require.Len(t, catalog.Models, len(service.AllRunwayModelSpecs()))
	require.Equal(t, service.RunwayModelSeedance25, catalog.Models[0].Model)
	require.InDelta(t, 0.40, catalog.Models[0].EffectivePricesUSDPerSecond["480p"], 1e-9)
	require.NotNil(t, catalog.Models[0].DefaultDurationEstimateUSD)
	require.InDelta(t, 3.00, *catalog.Models[0].DefaultDurationEstimateUSD, 1e-9)

	// 5. GET /v1/models embeds live flat pricing.per_second_usd on Runway entries when API key context is present.
	wModels := httptest.NewRecorder()
	cModels, _ := gin.CreateTestContext(wModels)
	cModels.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	cModels.Set(string(middleware.ContextKeyAPIKey), key)
	writeRunwayModelsList(cModels, []string{service.RunwayModelSeedance25})
	require.Equal(t, http.StatusOK, wModels.Code)
	require.InDelta(t, 0.40, gjson.GetBytes(wModels.Body.Bytes(), "data.0.pricing.per_second_usd.480p").Float(), 1e-9)
	require.Equal(t, "/v1/videos/estimate", gjson.GetBytes(wModels.Body.Bytes(), "data.0.pricing.estimate_endpoint").String())
}

func TestRunwayVideoEstimateRound1VendorProtocolsPermissionsAndPrecision(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &OpenAIGatewayHandler{
		runwayVideo: &service.RunwayVideoService{},
	}
	groupID := int64(21)
	newKey := func(allowImage bool, mult float64, prices map[string]map[string]float64, allowlist []string) *service.APIKey {
		grp := &service.Group{
			ID:                   groupID,
			Name:                 "Round1 Video",
			Platform:             service.PlatformRunway,
			AllowImageGeneration: allowImage,
			RateMultiplier:       1.0,
			VideoRateIndependent: true,
			VideoRateMultiplier:  mult,
			VideoModelPrices:     service.NormalizeVideoModelPrices(prices),
		}
		if len(allowlist) > 0 {
			grp.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: allowlist}
		}
		return &service.APIKey{
			ID: 8, UserID: 9, User: &service.User{ID: 9, Balance: 100},
			GroupID: &groupID,
			Group:   grp,
		}
	}

	allPrices := map[string]map[string]float64{
		service.VideoPriceFamilyRunwaySeedance25: {"480p": 0.40, "720p": 0.60, "1080p": 1.36},
		service.VideoPriceFamilyRunwayVeo31:      {"720p": 0.50, "1080p": 1.00},
		service.VideoPriceFamilyRunwayHappyWan:   {"720p": 0.30, "1080p": 0.70},
		service.VideoPriceFamilyRunwayKling4:     {"720p": 0.45, "1080p": 0.90},
		service.VideoPriceFamilyRunwayMinimaxH3:  {"768p": 0.35, "2k": 0.80},
		service.VideoPriceFamilyRunwayLTX25Pro:   {"720p": 0.40, "1080p": 0.55},
		service.VideoPriceFamilyRunwayLTX25Fast:  {"720p": 0.20, "1080p": 0.25, "1440p": 0.50, "4k": 0.95},
	}
	key := newKey(true, 1.0, allPrices, nil)

	// 1. All 7 vendor native payloads without prompt must be normalized accurately.
	vendorCases := []struct {
		name     string
		body     string
		wantMod  string
		wantRes  string
		wantDur  int
		wantCost float64
	}{
		{
			name:     "google_veo_with_instances_no_prompt",
			body:     `{"model":"veo-3.1","instances":[{}],"parameters":{"resolution":"1080p","durationSeconds":8,"aspectRatio":"9:16"}}`,
			wantMod:  service.RunwayModelVeo31,
			wantRes:  "1080p",
			wantDur:  8,
			wantCost: 8.00,
		},
		{
			name:     "google_veo_parameters_only_no_instances",
			body:     `{"model":"veo-3.1","parameters":{"resolution":"1080p","aspectRatio":"9:16"}}`,
			wantMod:  service.RunwayModelVeo31,
			wantRes:  "1080p",
			wantDur:  8,
			wantCost: 8.00,
		},
		{
			name:     "ark_seedance_inline_flags_only",
			body:     `{"model":"seedance-2-5","content":[{"type":"text","text":"--rs 1080p --dur 10"}]}`,
			wantMod:  service.RunwayModelSeedance25,
			wantRes:  "1080p",
			wantDur:  10,
			wantCost: 13.60,
		},
		{
			name:     "ark_seedance_empty_content_no_text",
			body:     `{"model":"seedance-2-5","content":[],"resolution":"480p","duration":8}`,
			wantMod:  service.RunwayModelSeedance25,
			wantRes:  "480p",
			wantDur:  8,
			wantCost: 3.20,
		},
		{
			name:     "dashscope_parameters_size_no_prompt",
			body:     `{"model":"happywan","parameters":{"size":"1280*720","duration":5}}`,
			wantMod:  service.RunwayModelHappyWan,
			wantRes:  "720p",
			wantDur:  5,
			wantCost: 1.50,
		},
		{
			name:     "kling_model_name_mode_pro_string_duration",
			body:     `{"model_name":"kling-v4","mode":"pro","duration":"5"}`,
			wantMod:  service.RunwayModelKling4,
			wantRes:  "1080p",
			wantDur:  5,
			wantCost: 4.50,
		},
		{
			name:     "minimax_1080P_maps_to_2k",
			body:     `{"model":"MiniMax-Hailuo-3.0","resolution":"1080P","duration":6}`,
			wantMod:  service.RunwayModelMinimaxH3,
			wantRes:  "2k",
			wantDur:  6,
			wantCost: 4.80,
		},
		{
			name:     "ltx_1920x1080_maps_to_1080p",
			body:     `{"model":"ltx-2-5-pro","resolution":"1920x1080","duration":6}`,
			wantMod:  service.RunwayModelLTX25Pro,
			wantRes:  "1080p",
			wantDur:  6,
			wantCost: 3.30,
		},
	}

	for _, tc := range vendorCases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/estimate", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set(string(middleware.ContextKeyAPIKey), key)
			h.RunwayVideoEstimate(c)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var quote service.RunwayVideoQuote
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &quote))
			require.Equal(t, tc.wantMod, quote.Model)
			require.Equal(t, tc.wantRes, quote.Resolution)
			require.Equal(t, tc.wantDur, quote.Duration)
			require.InDelta(t, tc.wantCost, quote.EstimatedActualCostUSD, 1e-9)
		})
	}

	// 2. GET /v1/videos/estimate supports mode=pro (Kling) and validates fps/hdr strictly.
	t.Run("get_query_mode_and_fps_hdr_validation", func(t *testing.T) {
		wMode := httptest.NewRecorder()
		cMode, _ := gin.CreateTestContext(wMode)
		cMode.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/estimate?model=kling-v4&mode=pro&duration=5", nil)
		cMode.Set(string(middleware.ContextKeyAPIKey), key)
		h.RunwayVideoEstimate(cMode)
		require.Equal(t, http.StatusOK, wMode.Code, wMode.Body.String())
		require.Equal(t, "1080p", gjson.GetBytes(wMode.Body.Bytes(), "resolution").String())
		require.InDelta(t, 4.50, gjson.GetBytes(wMode.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)

		// Invalid Kling 4.0 HDR at 720p must fail with 400.
		wHDR := httptest.NewRecorder()
		cHDR, _ := gin.CreateTestContext(wHDR)
		cHDR.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/estimate?model=kling_4&resolution=720p&hdr=true&duration=5", nil)
		cHDR.Set(string(middleware.ContextKeyAPIKey), key)
		h.RunwayVideoEstimate(cHDR)
		require.Equal(t, http.StatusBadRequest, wHDR.Code, wHDR.Body.String())

		// Invalid LTX-2.5 Fast 4k 48fps 12s combination must fail with 400.
		wFPS := httptest.NewRecorder()
		cFPS, _ := gin.CreateTestContext(wFPS)
		cFPS.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/estimate?model=ltx_2_5_fast&resolution=4k&fps=48&duration=12", nil)
		cFPS.Set(string(middleware.ContextKeyAPIKey), key)
		h.RunwayVideoEstimate(cFPS)
		require.Equal(t, http.StatusBadRequest, wFPS.Code, wFPS.Body.String())

		// Non-integer fps query param rejected cleanly.
		wBadFPS := httptest.NewRecorder()
		cBadFPS, _ := gin.CreateTestContext(wBadFPS)
		cBadFPS.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/estimate?model=ltx_2_5_fast&fps=24.5", nil)
		cBadFPS.Set(string(middleware.ContextKeyAPIKey), key)
		h.RunwayVideoEstimate(cBadFPS)
		require.Equal(t, http.StatusBadRequest, wBadFPS.Code)
	})

	// 3. Empty static video_model_prices succeeds seamlessly via automatic cost pricing (zero manual setup).
	t.Run("empty_video_model_prices_uses_auto_cost", func(t *testing.T) {
		emptyKey := newKey(true, 1.0, map[string]map[string]float64{}, nil)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/estimate", strings.NewReader(`{"model":"seedance-2-5","resolution":"720p","duration":5}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(string(middleware.ContextKeyAPIKey), emptyKey)
		h.RunwayVideoEstimate(c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, service.RunwayPricingModeAutoCost, gjson.GetBytes(w.Body.Bytes(), "pricing_source").String())
		require.InDelta(t, 1.95, gjson.GetBytes(w.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)
		avail := gjson.GetBytes(w.Body.Bytes(), "available_resolutions_usd_per_second")
		require.True(t, avail.Exists() && avail.IsObject())
		require.InDelta(t, 0.39, avail.Get("720p").Float(), 1e-9)
	})

	// 4. Permissions: disabled AllowImageGeneration and ModelAllowlist reject with 403.
	t.Run("permissions_enforced_on_estimate", func(t *testing.T) {
		noImgKey := newKey(false, 1.0, allPrices, nil)
		wNoImg := httptest.NewRecorder()
		cNoImg, _ := gin.CreateTestContext(wNoImg)
		cNoImg.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/estimate", strings.NewReader(`{"model":"seedance-2-5","resolution":"720p","duration":5}`))
		cNoImg.Request.Header.Set("Content-Type", "application/json")
		cNoImg.Set(string(middleware.ContextKeyAPIKey), noImgKey)
		h.RunwayVideoEstimate(cNoImg)
		require.Equal(t, http.StatusForbidden, wNoImg.Code, wNoImg.Body.String())

		restrictedKey := newKey(true, 1.0, allPrices, []string{service.RunwayModelVeo31})
		wDeny := httptest.NewRecorder()
		cDeny, _ := gin.CreateTestContext(wDeny)
		cDeny.Request = httptest.NewRequest(http.MethodPost, "/v1/videos/estimate", strings.NewReader(`{"model":"seedance-2-5","resolution":"720p","duration":5}`))
		cDeny.Request.Header.Set("Content-Type", "application/json")
		cDeny.Set(string(middleware.ContextKeyAPIKey), restrictedKey)
		h.RunwayVideoEstimate(cDeny)
		require.Equal(t, http.StatusForbidden, wDeny.Code, wDeny.Body.String())
	})

	// 5. Quantization parity across QuoteVideoRequest, ListVideoPricingForKey, and GET /v1/models.
	t.Run("quantization_parity_across_quote_pricing_and_models", func(t *testing.T) {
		precKey := newKey(true, 0.3, map[string]map[string]float64{
			service.VideoPriceFamilyRunwaySeedance25: {"720p": 0.333333},
		}, nil)

		// Quote for default duration (5s) & default resolution (720p)
		wQ := httptest.NewRecorder()
		cQ, _ := gin.CreateTestContext(wQ)
		cQ.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/estimate?model=seedance-2-5", nil)
		cQ.Set(string(middleware.ContextKeyAPIKey), precKey)
		h.RunwayVideoEstimate(cQ)
		require.Equal(t, http.StatusOK, wQ.Code, wQ.Body.String())
		quoteActual := gjson.GetBytes(wQ.Body.Bytes(), "estimated_actual_cost_usd").Float()

		// ListVideoPricingForKey default_duration_estimate_usd
		wP := httptest.NewRecorder()
		cP, _ := gin.CreateTestContext(wP)
		cP.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/pricing", nil)
		cP.Set(string(middleware.ContextKeyAPIKey), precKey)
		h.RunwayVideoPricing(cP)
		require.Equal(t, http.StatusOK, wP.Code, wP.Body.String())
		pricingDefEst := gjson.GetBytes(wP.Body.Bytes(), "models.0.default_duration_estimate_usd").Float()

		// GET /v1/models default_duration_estimate_usd
		wM := httptest.NewRecorder()
		cM, _ := gin.CreateTestContext(wM)
		cM.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		cM.Set(string(middleware.ContextKeyAPIKey), precKey)
		writeRunwayModelsList(cM, []string{service.RunwayModelSeedance25})
		require.Equal(t, http.StatusOK, wM.Code)
		modelsDefEst := gjson.GetBytes(wM.Body.Bytes(), "data.0.pricing.default_duration_estimate_usd").Float()

		// Expected: Quantize(Quantize(0.333333 * 5) * 0.3) = Quantize(1.666665 * 0.3) = 0.500000
		// Note: naive Quantize(0.333333 * 0.3) * 5 = 0.0999999 -> 0.100000 * 5 = 0.500000; test 0.333333 * 7s * 0.3 as well.
		require.Equal(t, quoteActual, pricingDefEst)
		require.Equal(t, quoteActual, modelsDefEst)

		// Also verify 0.333335 * 5 * 0.3 where two-step vs single-step quantization diverges by 1e-6:
		// step-1: Quantize(0.333335 * 5) = 1.666675 -> Quantize(1.666675 * 0.3) = 0.500003 (vs Quantize(0.333335*0.3)*5 = 0.100001*5 = 0.500005)
		divKey := newKey(true, 0.3, map[string]map[string]float64{
			service.VideoPriceFamilyRunwaySeedance25: {"720p": 0.333335},
		}, nil)
		wQ2 := httptest.NewRecorder()
		cQ2, _ := gin.CreateTestContext(wQ2)
		cQ2.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/estimate?model=seedance-2-5", nil)
		cQ2.Set(string(middleware.ContextKeyAPIKey), divKey)
		h.RunwayVideoEstimate(cQ2)
		require.Equal(t, http.StatusOK, wQ2.Code)
		q2 := gjson.GetBytes(wQ2.Body.Bytes(), "estimated_actual_cost_usd").Float()

		wP2 := httptest.NewRecorder()
		cP2, _ := gin.CreateTestContext(wP2)
		cP2.Request = httptest.NewRequest(http.MethodGet, "/v1/videos/pricing", nil)
		cP2.Set(string(middleware.ContextKeyAPIKey), divKey)
		h.RunwayVideoPricing(cP2)
		require.Equal(t, http.StatusOK, wP2.Code)
		p2 := gjson.GetBytes(wP2.Body.Bytes(), "models.0.default_duration_estimate_usd").Float()

		wM2 := httptest.NewRecorder()
		cM2, _ := gin.CreateTestContext(wM2)
		cM2.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		cM2.Set(string(middleware.ContextKeyAPIKey), divKey)
		writeRunwayModelsList(cM2, []string{service.RunwayModelSeedance25})
		require.Equal(t, http.StatusOK, wM2.Code)
		m2 := gjson.GetBytes(wM2.Body.Bytes(), "data.0.pricing.default_duration_estimate_usd").Float()

		require.Equal(t, q2, p2, "pricing default_duration_estimate_usd must exactly match QuoteVideoRequest")
		require.Equal(t, q2, m2, "models list default_duration_estimate_usd must exactly match QuoteVideoRequest")
	})
}
