//go:build unit

package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type stubOpenAIImageBridgeUpstream struct {
	lastURL  string
	lastBody []byte
	status   int
	respBody string
}

func (u *stubOpenAIImageBridgeUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.lastURL = req.URL.String()
	if req.Body != nil {
		u.lastBody, _ = io.ReadAll(req.Body)
	}
	status := u.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(u.respBody)),
		Request:    req,
	}, nil
}

func (u *stubOpenAIImageBridgeUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, accountConcurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, accountConcurrency)
}

type openAIImageBridgeAccountRepo struct {
	openAIImagesSizeRoutingAccountRepo
}

func (r openAIImageBridgeAccountRepo) ListSchedulableByGroupID(_ context.Context, _ int64) ([]service.Account, error) {
	return append([]service.Account(nil), r.accounts...), nil
}

func (r openAIImageBridgeAccountRepo) ListByGroup(_ context.Context, _ int64) ([]service.Account, error) {
	return append([]service.Account(nil), r.accounts...), nil
}

func newOpenAIImageBridgeTestHandler(t *testing.T, accounts []service.Account, upstream *stubOpenAIImageBridgeUpstream) *OpenAIGatewayHandler {
	t.Helper()
	cfg := &config.Config{
		RunMode: config.RunModeSimple,
		JWT:     config.JWTConfig{Secret: "test-image-bridge-jwt-secret"},
	}
	repo := openAIImageBridgeAccountRepo{
		openAIImagesSizeRoutingAccountRepo: openAIImagesSizeRoutingAccountRepo{
			openAIImagesFailoverAccountRepo: openAIImagesFailoverAccountRepo{accounts: accounts},
		},
	}
	gatewaySvc := service.NewOpenAIGatewayService(
		repo,
		nil, nil, nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil,
		upstream,
		nil, nil, nil, nil, nil, nil, nil, nil,
	)
	gatewaySvc.SetImageMediaCacheDirForTest(t.TempDir())
	billingSvc := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingSvc.Stop)
	cache := &concurrencyCacheMock{
		acquireUserSlotFn: func(context.Context, int64, int, string) (bool, error) {
			return true, nil
		},
		acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) {
			return true, nil
		},
	}
	h := NewOpenAIGatewayHandler(
		gatewaySvc,
		service.NewConcurrencyService(cache),
		billingSvc,
		service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg),
		nil, nil, nil, nil,
		cfg,
	)
	h.maxAccountSwitches = 3
	return h
}

func testOpenAIImageBridgeKey(groupID int64, allowImage bool) *service.APIKey {
	return &service.APIKey{
		ID:      7001,
		UserID:  7002,
		GroupID: &groupID,
		Group: &service.Group{
			ID:                    groupID,
			Platform:              service.PlatformOpenAI,
			AllowImageGeneration:  allowImage,
			AllowMessagesDispatch: true,
			RateMultiplier:        1,
		},
		User: &service.User{
			ID:      7002,
			Status:  service.StatusActive,
			Balance: 100,
		},
	}
}

func TestOpenAIImageMediaCacheStoreSignVerifyAndServe(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tinyPNG, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")
	require.NoError(t, err)

	h := newOpenAIImageBridgeTestHandler(t, nil, &stubOpenAIImageBridgeUpstream{})
	mediaID, signedURL, err := h.gatewayService.StoreOpenAIImageMedia(tinyPNG, "png", "https://gateway.example.com", time.Hour)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(mediaID, ".png"))
	require.True(t, strings.HasPrefix(signedURL, "https://gateway.example.com/v1/images/media/"+mediaID+"?"))

	parsedURL, err := url.Parse(signedURL)
	require.NoError(t, err)
	exp := parsedURL.Query().Get("exp")
	sig := parsedURL.Query().Get("sig")
	require.True(t, h.gatewayService.VerifyOpenAIImageMediaSignature(mediaID, exp, sig))
	require.False(t, h.gatewayService.VerifyOpenAIImageMediaSignature(mediaID, exp, "deadbeef"))

	// Valid GET serves PNG bytes inline.
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, parsedURL.RequestURI(), nil)
	c.Params = gin.Params{{Key: "media_id", Value: mediaID}}
	h.OpenAISignedImageMedia(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	require.Contains(t, rec.Header().Get("Content-Disposition"), "inline")
	require.Equal(t, tinyPNG, rec.Body.Bytes())

	// download=1 sets attachment Content-Disposition.
	recDL := httptest.NewRecorder()
	cDL, _ := gin.CreateTestContext(recDL)
	cDL.Request = httptest.NewRequest(http.MethodGet, parsedURL.RequestURI()+"&download=1", nil)
	cDL.Params = gin.Params{{Key: "media_id", Value: mediaID}}
	h.OpenAISignedImageMedia(cDL)
	require.Equal(t, http.StatusOK, recDL.Code)
	require.Contains(t, recDL.Header().Get("Content-Disposition"), "attachment")

	// Tampered signature returns 403.
	recBad := httptest.NewRecorder()
	cBad, _ := gin.CreateTestContext(recBad)
	cBad.Request = httptest.NewRequest(http.MethodGet, "/v1/images/media/"+mediaID+"?exp="+exp+"&sig=0000", nil)
	cBad.Params = gin.Params{{Key: "media_id", Value: mediaID}}
	h.OpenAISignedImageMedia(cBad)
	require.Equal(t, http.StatusForbidden, recBad.Code)
}

func TestOpenAIImageBridgeChatResponsesMessagesAndAlias(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const tinyPNGB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="
	upstreamResp := `{"created":1796926865,"output_format":"png","size":"1024x1024","data":[{"b64_json":"` + tinyPNGB64 + `","revised_prompt":"a glowing red sphere"}]}`

	account := service.Account{
		ID:          91,
		Name:        "openai-image-pool",
		Platform:    service.PlatformOpenAI,
		Type:        service.AccountTypeAPIKey,
		Status:      service.StatusActive,
		Schedulable: true,
		Concurrency: 5,
		Credentials: map[string]any{
			"api_key":  "sk-upstream-test",
			"base_url": "https://upstream.example.test/v1",
			"model_mapping": map[string]any{
				"gpt-image-2":          "gpt-image-2",
				"gpt-image-2.5-flare":  "gpt-image-2.5-flare",
				"gpt-draw-2":           "gpt-image-2",
				"gpt-6.2-sol":          "gpt-6.2-sol",
			},
		},
	}

	// 1) Chat Completions (non-stream + stream) with gpt-image-2 & Magpie-friendly alias gpt-draw-2.
	for _, tc := range []struct {
		name         string
		model        string
		wantUpstream string
		stream       bool
	}{
		{"chat_nonstream_direct", "gpt-image-2", "gpt-image-2", false},
		{"chat_stream_alias", "gpt-draw-2", "gpt-image-2", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := &stubOpenAIImageBridgeUpstream{respBody: upstreamResp}
			h := newOpenAIImageBridgeTestHandler(t, []service.Account{account}, up)
			key := testOpenAIImageBridgeKey(101, true)

			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			reqBody, _ := json.Marshal(map[string]any{
				"model":    tc.model,
				"stream":   tc.stream,
				"size":     "1024x1024",
				"quality":  "low",
				"messages": []map[string]any{{"role": "user", "content": "draw a red sphere"}},
			})
			c.Request = httptest.NewRequest(http.MethodPost, "https://gateway.example.com/v1/chat/completions", bytes.NewReader(reqBody))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set(string(middleware.ContextKeyAPIKey), key)
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: 5})

			h.ChatCompletions(c)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.True(t, strings.HasSuffix(up.lastURL, "/images/generations"), "url=%s", up.lastURL)
			require.Equal(t, tc.wantUpstream, gjson.GetBytes(up.lastBody, "model").String())
			require.Equal(t, "draw a red sphere", gjson.GetBytes(up.lastBody, "prompt").String())

			if tc.stream {
				require.Contains(t, rec.Body.String(), "![Generated Image](https://gateway.example.com/v1/images/media/")
				require.Contains(t, rec.Body.String(), "data: [DONE]")
			} else {
				content := gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.content").String()
				require.Contains(t, content, "![Generated Image](https://gateway.example.com/v1/images/media/")
				require.Contains(t, content, "Download: https://gateway.example.com/v1/images/media/")
				require.Contains(t, content, "a glowing red sphere")
			}
		})
	}

	// 2) Responses API (non-stream + stream) with gpt-image-2.5-flare and multimodal edit routing.
	t.Run("responses_stream_and_multimodal_edit", func(t *testing.T) {
		up := &stubOpenAIImageBridgeUpstream{respBody: upstreamResp}
		h := newOpenAIImageBridgeTestHandler(t, []service.Account{account}, up)
		key := testOpenAIImageBridgeKey(101, true)

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		reqBody := `{"model":"gpt-image-2.5-flare","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"make the sky purple"},{"type":"input_image","image_url":"https://cdn.example.com/in.png"}]}]}`
		c.Request = httptest.NewRequest(http.MethodPost, "https://gateway.example.com/v1/responses", strings.NewReader(reqBody))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: 5})

		h.Responses(c)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.True(t, strings.HasSuffix(up.lastURL, "/images/edits"), "multimodal input must route to /images/edits, got %s", up.lastURL)
		require.Equal(t, "https://cdn.example.com/in.png", gjson.GetBytes(up.lastBody, "images.0.image_url").String())
		require.Contains(t, rec.Body.String(), "event: response.completed")
		require.Contains(t, rec.Body.String(), "![Generated Image](https://gateway.example.com/v1/images/media/")
	})

	// 3) Anthropic Messages API (CCSwitch / Claude Code) with gpt-image-2.
	t.Run("messages_nonstream_bridge", func(t *testing.T) {
		up := &stubOpenAIImageBridgeUpstream{respBody: upstreamResp}
		h := newOpenAIImageBridgeTestHandler(t, []service.Account{account}, up)
		key := testOpenAIImageBridgeKey(101, true)

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		reqBody := `{"model":"gpt-image-2","max_tokens":1024,"messages":[{"role":"user","content":"paint a tiny cat"}]}`
		c.Request = httptest.NewRequest(http.MethodPost, "https://gateway.example.com/v1/messages", strings.NewReader(reqBody))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: 5})

		h.Messages(c)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, "message", gjson.GetBytes(rec.Body.Bytes(), "type").String())
		require.Contains(t, gjson.GetBytes(rec.Body.Bytes(), "content.0.text").String(), "![Generated Image](https://gateway.example.com/v1/images/media/")
	})

	// 4) Group with AllowImageGeneration=false still gets 403 before scheduling.
	t.Run("permission_denied_when_group_disables_images", func(t *testing.T) {
		up := &stubOpenAIImageBridgeUpstream{respBody: upstreamResp}
		h := newOpenAIImageBridgeTestHandler(t, []service.Account{account}, up)
		key := testOpenAIImageBridgeKey(101, false)

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		reqBody := `{"model":"gpt-image-2","messages":[{"role":"user","content":"draw"}]}`
		c.Request = httptest.NewRequest(http.MethodPost, "https://gateway.example.com/v1/chat/completions", strings.NewReader(reqBody))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: 5})

		h.ChatCompletions(c)
		require.Equal(t, http.StatusForbidden, rec.Code)
		require.Empty(t, up.lastURL)
	})
}

func TestOpenAIModelsListOrderAndCodexImageVisibility(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1) /v1/models ordering: regular chat models first, image models next, codex-auto-* last.
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	writeOpenAIModelsList(c, []string{
		"codex-auto-review",
		"gpt-image-2",
		"gpt-5.6",
		"gpt-6.2-sol",
		"gpt-image-2.5-flare",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	var ids []string
	gjson.GetBytes(rec.Body.Bytes(), "data.#.id").ForEach(func(_, v gjson.Result) bool {
		ids = append(ids, v.String())
		return true
	})
	require.Equal(t, []string{"gpt-5.6", "gpt-6.2-sol", "gpt-image-2", "gpt-image-2.5-flare", "codex-auto-review"}, ids)

	// 2) Codex / CockpitTools manifest exposes GPT image models when AllowImageGeneration=true,
	//    and keeps them filtered out when AllowImageGeneration=false.
	all := []string{"codex-auto-review", "gpt-6.2-sol", "gpt-image-2", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst"}
	disabledGroup := &service.Group{ID: 1, Platform: service.PlatformOpenAI, AllowImageGeneration: false}
	enabledGroup := &service.Group{ID: 2, Platform: service.PlatformOpenAI, AllowImageGeneration: true}

	require.Equal(t, []string{"gpt-6.2-sol"}, service.FilterCodexModelIDsForGroup(all, disabledGroup))
	require.Equal(t, []string{"gpt-6.2-sol", "gpt-image-2", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst"}, service.FilterCodexModelIDsForGroup(all, enabledGroup))

	// BuildGroupConfiguredCodexModelsManifest includes gpt-image-* with ["text","image"] modalities.
	acc := service.Account{
		ID: 10, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true,
		Credentials: map[string]any{
			"model_mapping": map[string]any{
				"gpt-6.2-sol":            "gpt-6.2-sol",
				"gpt-image-2":            "gpt-image-2",
				"gpt-image-2.5-flare":    "gpt-image-2.5-flare",
				"gpt-image-2.5-sunburst": "gpt-image-2.5-sunburst",
				"codex-auto-review":      "codex-auto-review",
			},
		},
	}
	h := newOpenAIImageBridgeTestHandler(t, []service.Account{acc}, &stubOpenAIImageBridgeUpstream{})
	manifest, ok, err := h.gatewayService.BuildGroupConfiguredCodexModelsManifest(context.Background(), enabledGroup, "")
	require.NoError(t, err)
	require.True(t, ok)
	var slugs []string
	gjson.GetBytes(manifest.Body, "models.#.slug").ForEach(func(_, v gjson.Result) bool {
		slugs = append(slugs, v.String())
		return true
	})
	require.Contains(t, slugs, "gpt-6.2-sol")
	require.Contains(t, slugs, "gpt-image-2")
	require.Contains(t, slugs, "gpt-image-2.5-flare")
	require.Contains(t, slugs, "gpt-image-2.5-sunburst")
	require.NotContains(t, slugs, "codex-auto-review")

	// 3) Passthrough APIKey account (no model_mapping) discovering upstream /v1/models
	//    via CodexModels retains gpt-image-* when AllowImageGeneration=true, and hides
	//    them when AllowImageGeneration=false.
	passthroughAcc := service.Account{
		ID: 11, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true,
		Credentials: map[string]any{
			"api_key":  "sk-upstream-passthrough",
			"base_url": "https://upstream.example.test/v1",
		},
	}
	upstreamModelsResp := `{"object":"list","data":[{"id":"codex-auto-review","object":"model"},{"id":"gpt-6.2-sol","object":"model"},{"id":"gpt-image-2","object":"model"},{"id":"gpt-image-2.5-flare","object":"model"}]}`
	for _, allowImg := range []bool{true, false} {
		up := &stubOpenAIImageBridgeUpstream{respBody: upstreamModelsResp}
		hPass := newOpenAIImageBridgeTestHandler(t, []service.Account{passthroughAcc}, up)
		key := testOpenAIImageBridgeKey(202, allowImg)

		recPass := httptest.NewRecorder()
		cPass, _ := gin.CreateTestContext(recPass)
		cPass.Request = httptest.NewRequest(http.MethodGet, "https://gateway.example.com/v1/models?client_version=0.149.0", nil)
		cPass.Set(string(middleware.ContextKeyAPIKey), key)
		cPass.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID})

		hPass.CodexModels(cPass)
		require.Equal(t, http.StatusOK, recPass.Code, recPass.Body.String())
		var gotSlugs []string
		gjson.GetBytes(recPass.Body.Bytes(), "models.#.slug").ForEach(func(_, v gjson.Result) bool {
			gotSlugs = append(gotSlugs, v.String())
			return true
		})
		require.Contains(t, gotSlugs, "gpt-6.2-sol")
		if allowImg {
			require.Contains(t, gotSlugs, "gpt-image-2")
			require.Contains(t, gotSlugs, "gpt-image-2.5-flare")
			modalities := gjson.GetBytes(recPass.Body.Bytes(), `models.#(slug=="gpt-image-2").input_modalities`).Raw
			require.Contains(t, modalities, `"image"`)
		} else {
			require.NotContains(t, gotSlugs, "gpt-image-2")
			require.NotContains(t, gotSlugs, "gpt-image-2.5-flare")
		}
	}
}
