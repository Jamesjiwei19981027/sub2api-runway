package handler

import (
	"encoding/json"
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
}
