package handler

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDocsHandlers_LLMsTxtAndCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/llms.txt", ServeLLMsTxt)
	r.GET("/api/v1/docs/agent.md", ServeAgentDocsMarkdown)
	r.GET("/api/v1/docs/catalog", ServeDocsCatalog)

	// 1. GET /llms.txt reflects X-Forwarded-Host / X-Forwarded-Proto
	req := httptest.NewRequest(http.MethodGet, "/llms.txt", nil)
	req.Host = "internal:8080"
	req.Header.Set("X-Forwarded-Host", "dumisy.cn")
	req.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Header().Get("Content-Type"), "text/markdown")
	body := w.Body.String()
	require.Contains(t, body, "https://dumisy.cn/v1/responses")
	require.Contains(t, body, "https://dumisy.cn/api/v1/services/aigc/video-generation/video-synthesis")
	require.Contains(t, body, "https://dumisy.cn/api/v3/contents/generations/tasks")
	require.Contains(t, body, "https://dumisy.cn/v1/videos/text2video")
	require.Contains(t, body, "https://dumisy.cn/v1/video_generation")
	require.Contains(t, body, "veo-3.1-generate-preview:predictLongRunning")
	require.Contains(t, body, "gpt-6.3-astra")
	require.Contains(t, body, "seedance-2-5")
	require.Contains(t, body, "happywan")
	require.Contains(t, body, "Non-Refundable Tiered Penalty Policy")
	require.Contains(t, body, "2x")
	require.Contains(t, body, "4x")

	// 2. GET /api/v1/docs/agent.md?download=1 sets Content-Disposition
	dlReq := httptest.NewRequest(http.MethodGet, "/api/v1/docs/agent.md?download=1", nil)
	dlReq.Host = "127.0.0.1:18088"
	dlW := httptest.NewRecorder()
	r.ServeHTTP(dlW, dlReq)
	require.Equal(t, http.StatusOK, dlW.Code)
	require.Contains(t, dlW.Header().Get("Content-Disposition"), "api-agent-guide.md")
	require.Contains(t, dlW.Body.String(), "http://127.0.0.1:18088/v1/models")

	// 3. GET /api/v1/docs/catalog returns full model list and 7 protocols
	catReq := httptest.NewRequest(http.MethodGet, "/api/v1/docs/catalog", nil)
	catReq.Host = "dumisy.cn"
	catReq.Header.Set("X-Forwarded-Proto", "https")
	catW := httptest.NewRecorder()
	r.ServeHTTP(catW, catReq)
	require.Equal(t, http.StatusOK, catW.Code)

	var envelope struct {
		Code int                 `json:"code"`
		Data DocsCatalogResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(catW.Body.Bytes(), &envelope))
	require.Equal(t, 0, envelope.Code)
	require.Equal(t, "https://dumisy.cn", envelope.Data.BaseURL)
	require.Equal(t, len(service.AllRunwayModelSpecs()), envelope.Data.VideoModelCount)
	require.Len(t, envelope.Data.VideoModels, len(service.AllRunwayModelSpecs()))
	require.Len(t, envelope.Data.VideoProtocols, 7)
	require.True(t, envelope.Data.ContentPolicy.Enabled)
	require.Equal(t, 3, envelope.Data.ContentPolicy.WarningThreshold)
	require.InDelta(t, 2.0, envelope.Data.ContentPolicy.Tier1Multiplier, 1e-9)
	require.InDelta(t, 4.0, envelope.Data.ContentPolicy.Tier2Multiplier, 1e-9)

	// 4. Fractional multipliers & disabled state reflect accurately in /llms.txt (no %.0f rounding)
	penaltySvc := service.NewPolicyPenaltyService(nil, nil, nil, nil, nil, nil)
	prev := service.DefaultPolicyPenaltyService()
	service.SetDefaultPolicyPenaltyService(penaltySvc)
	defer service.SetDefaultPolicyPenaltyService(prev)

	_, err := penaltySvc.UpdateConfig(req.Context(), service.PolicyPenaltyConfig{
		Enabled:             true,
		BuiltinGuardEnabled: true,
		WarningThreshold:    4,
		Tier1Multiplier:     1.5,
		Tier2Multiplier:     3.5,
		TextBasePenaltyUSD:  0.15,
		ImageBasePenaltyUSD: 0.25,
		VideoBasePenaltyUSD: 0.50,
		SendWarningEmail:    true,
	})
	require.NoError(t, err)
	mdCustom := BuildAgentDocsMarkdown("https://dumisy.cn")
	require.Contains(t, mdCustom, "1.5x")
	require.Contains(t, mdCustom, "3.5x")
	require.Contains(t, mdCustom, "Violation #4")
	require.Contains(t, mdCustom, "Violation #5")
	require.Contains(t, mdCustom, "https://dumisy.cn/v1/videos/estimate")
	require.Contains(t, mdCustom, "https://dumisy.cn/v1/videos/pricing")

	// 5. Live public video pricing provider surfaces USD/s rates in both /llms.txt and /api/v1/docs/catalog
	SetDocsPublicVideoPricingProvider(func(_ context.Context) map[string]map[string]float64 {
		return map[string]map[string]float64{
			service.RunwayModelSeedance25: {"480p": 0.40, "720p": 0.60, "1080p": 1.36},
		}
	})
	defer SetDocsPublicVideoPricingProvider(nil)

	mdPriced := BuildAgentDocsMarkdown("https://dumisy.cn")
	require.Contains(t, mdPriced, "480p: $0.40/s")
	require.Contains(t, mdPriced, "720p: $0.60/s")
	require.Contains(t, mdPriced, "1080p: $1.36/s")

	catPricedReq := httptest.NewRequest(http.MethodGet, "/api/v1/docs/catalog", nil)
	catPricedReq.Host = "dumisy.cn"
	catPricedReq.Header.Set("X-Forwarded-Proto", "https")
	catPricedW := httptest.NewRecorder()
	r.ServeHTTP(catPricedW, catPricedReq)
	require.Equal(t, http.StatusOK, catPricedW.Code)
	var pricedEnv struct {
		Code int                 `json:"code"`
		Data DocsCatalogResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(catPricedW.Body.Bytes(), &pricedEnv))
	require.Equal(t, "https://dumisy.cn/v1/videos/estimate", pricedEnv.Data.VideoEstimateURL)
	require.Equal(t, "https://dumisy.cn/v1/videos/pricing", pricedEnv.Data.VideoPricingURL)
	var seedanceDoc *DocsVideoModelItem
	for i := range pricedEnv.Data.VideoModels {
		if pricedEnv.Data.VideoModels[i].ID == service.RunwayModelSeedance25 {
			seedanceDoc = &pricedEnv.Data.VideoModels[i]
			break
		}
	}
	require.NotNil(t, seedanceDoc)
	require.InDelta(t, 0.40, seedanceDoc.PricingUSDPerSecond["480p"], 1e-9)
	require.Equal(t, "duration_seconds * usd_per_second", seedanceDoc.PricingFormula)

	// 6. Vary header, zero-price free tiers, and NaN/Inf/negative defensive filtering
	require.Contains(t, w.Header().Get("Vary"), "X-Forwarded-Host")
	require.Contains(t, dlW.Header().Get("Vary"), "X-Forwarded-Host")
	require.Contains(t, catPricedW.Header().Get("Vary"), "X-Forwarded-Host")

	SetDocsPublicVideoPricingProvider(func(_ context.Context) map[string]map[string]float64 {
		return map[string]map[string]float64{
			service.RunwayModelSeedance25: {
				"480p":  0.0,
				"720p":  math.NaN(),
				"1080p": math.Inf(1),
				"4k":    -1.0,
			},
		}
	})
	mdEdge := BuildAgentDocsMarkdown("https://dumisy.cn")
	require.Contains(t, mdEdge, "480p: $0.00/s")
	require.NotContains(t, mdEdge, "NaN")
	require.NotContains(t, mdEdge, "Inf")

	catEdgeReq := httptest.NewRequest(http.MethodGet, "/api/v1/docs/catalog", nil)
	catEdgeReq.Host = "dumisy.cn"
	catEdgeW := httptest.NewRecorder()
	r.ServeHTTP(catEdgeW, catEdgeReq)
	require.Equal(t, http.StatusOK, catEdgeW.Code)
	var edgeEnv struct {
		Code int                 `json:"code"`
		Data DocsCatalogResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(catEdgeW.Body.Bytes(), &edgeEnv))
	for i := range edgeEnv.Data.VideoModels {
		if edgeEnv.Data.VideoModels[i].ID == service.RunwayModelSeedance25 {
			require.Equal(t, map[string]float64{"480p": 0.0}, edgeEnv.Data.VideoModels[i].PricingUSDPerSecond)
		}
	}
}
