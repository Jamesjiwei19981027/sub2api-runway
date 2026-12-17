package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type multiKeyRouteAPIKeyRepo struct {
	service.APIKeyRepository
	keys map[string]*service.APIKey
}

func (r *multiKeyRouteAPIKeyRepo) GetByKeyForAuth(_ context.Context, key string) (*service.APIKey, error) {
	k, ok := r.keys[key]
	if !ok || k == nil {
		return nil, service.ErrAPIKeyNotFound
	}
	clone := *k
	return &clone, nil
}

func (r *multiKeyRouteAPIKeyRepo) UpdateLastUsed(_ context.Context, _ int64, _ time.Time) error {
	return nil
}

type videoPricingStubGroupRepo struct {
	service.GroupRepository
	groups []service.Group
}

func (r *videoPricingStubGroupRepo) ListActive(_ context.Context) ([]service.Group, error) {
	out := make([]service.Group, len(r.groups))
	copy(out, r.groups)
	return out, nil
}

type videoPricingStubChannelRepo struct {
	service.ChannelRepository
}

func (r *videoPricingStubChannelRepo) ListAll(_ context.Context) ([]service.Channel, error) {
	return nil, nil
}

type videoPricingStubAccountRepo struct {
	service.AccountRepository
}

func (r *videoPricingStubAccountRepo) ListSchedulableByGroupID(_ context.Context, _ int64) ([]service.Account, error) {
	return nil, nil
}

func (r *videoPricingStubAccountRepo) ListSchedulable(_ context.Context) ([]service.Account, error) {
	return nil, nil
}

func TestGatewayRoutesVideoPricingEstimateAndPublicDocsEndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)

	runwayGroupID := int64(501)
	runwayGroup := &service.Group{
		ID:                   runwayGroupID,
		Name:                 "Public Video Standard",
		Status:               service.StatusActive,
		Hydrated:             true,
		Platform:             service.PlatformRunway,
		SubscriptionType:     service.SubscriptionTypeStandard,
		AllowImageGeneration: true,
		RateMultiplier:       2.0,
		VideoRateIndependent: true,
		VideoRateMultiplier:  1.25,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{service.RunwayModelSeedance25, service.RunwayModelKling4},
		},
		VideoModelPrices: service.NormalizeVideoModelPrices(map[string]map[string]float64{
			service.VideoPriceFamilyRunwaySeedance25: {"480p": 0.40, "720p": 0.60, "1080p": 1.36},
			service.VideoPriceFamilyRunwayKling4:     {"720p": 0.45, "1080p": 0.90},
			service.VideoPriceFamilyRunwayVeo31:      {"1080p": 1.00},
		}),
	}

	compositeGroupID := int64(502)
	compositeGroup := &service.Group{
		ID:                   compositeGroupID,
		Name:                 "Composite All-In-One",
		Status:               service.StatusActive,
		Hydrated:             true,
		Platform:             service.PlatformComposite,
		SubscriptionType:     service.SubscriptionTypeStandard,
		AllowImageGeneration: true,
		RateMultiplier:       1.0,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{service.RunwayModelSeedance25},
		},
		VideoModelPrices: service.NormalizeVideoModelPrices(map[string]map[string]float64{
			service.VideoPriceFamilyRunwaySeedance25: {"480p": 0.36, "720p": 0.54},
		}),
	}

	exclusiveGroup := service.Group{
		ID:                   503,
		Name:                 "Exclusive Internal VIP",
		Status:               service.StatusActive,
		Hydrated:             true,
		IsExclusive:          true,
		Platform:             service.PlatformRunway,
		SubscriptionType:     service.SubscriptionTypeStandard,
		AllowImageGeneration: true,
		RateMultiplier:       0.1,
		VideoModelPrices: service.NormalizeVideoModelPrices(map[string]map[string]float64{
			service.VideoPriceFamilyRunwaySeedance25: {"480p": 0.01, "4k": 0.02},
		}),
	}

	user := &service.User{ID: 77, Role: service.RoleUser, Status: service.StatusActive, Balance: 500}
	runwayKey := &service.APIKey{
		ID: 1001, UserID: user.ID, Key: "sk-test-runway-e2e", Status: service.StatusActive,
		User: user, GroupID: &runwayGroupID, Group: runwayGroup,
	}
	compositeKey := &service.APIKey{
		ID: 1002, UserID: user.ID, Key: "sk-test-composite-e2e", Status: service.StatusActive,
		User: user, GroupID: &compositeGroupID, Group: compositeGroup,
	}

	cfg := &config.Config{
		Gateway: config.GatewayConfig{
			MaxBodySize: 10 << 20,
		},
	}
	rateRepo := &keyBillingRouteRateRepo{}
	apiKeyService := service.NewAPIKeyService(
		&multiKeyRouteAPIKeyRepo{
			keys: map[string]*service.APIKey{
				runwayKey.Key:    runwayKey,
				compositeKey.Key: compositeKey,
			},
		},
		nil, nil, nil, rateRepo, nil, cfg,
	)
	accountRepo := &videoPricingStubAccountRepo{}
	gatewayService := service.NewGatewayService(
		accountRepo, nil, nil, nil, nil, nil, rateRepo, nil, cfg, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	openAIGatewayService := service.NewOpenAIGatewayService(
		nil, nil, nil, nil, nil, rateRepo, nil, cfg, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	gatewayHandler := handler.NewGatewayHandler(
		gatewayService, openAIGatewayService, nil, nil, nil, nil, nil, nil,
		apiKeyService, nil, nil, nil, nil, cfg, nil,
	)
	openAIHandler := handler.ProvideOpenAIGatewayHandler(
		&service.RunwayVideoService{},
		openAIGatewayService,
		nil, nil, nil, apiKeyService, nil, nil, nil, nil, nil, cfg, nil, nil,
	)

	plazaSvc := service.NewModelPlazaService(
		&videoPricingStubChannelRepo{},
		&videoPricingStubGroupRepo{groups: []service.Group{*runwayGroup, *compositeGroup, exclusiveGroup}},
		nil, nil, nil,
	)
	handler.SetDocsPublicVideoPricingProvider(plazaSvc.ListPublicVideoPricing)
	t.Cleanup(func() { handler.SetDocsPublicVideoPricingProvider(nil) })

	router := gin.New()
	RegisterCommonRoutes(router)
	RegisterGatewayRoutes(
		router,
		&handler.Handlers{Gateway: gatewayHandler, OpenAIGateway: openAIHandler},
		servermiddleware.NewAPIKeyAuthMiddleware(apiKeyService, nil, cfg),
		apiKeyService,
		nil, nil, nil, nil, cfg,
	)

	doReq := func(method, path, apiKey, body string) *httptest.ResponseRecorder {
		var req *http.Request
		if body != "" {
			req = httptest.NewRequest(method, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		req.Host = "dumisy.cn"
		req.Header.Set("X-Forwarded-Proto", "https")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// 1. Runway group: GET /v1/videos/pricing & root /videos/pricing return allowlisted models only with flat 1.0x pricing.
	for _, path := range []string{"/v1/videos/pricing", "/videos/pricing"} {
		w := doReq(http.MethodGet, path, runwayKey.Key, "")
		require.Equal(t, http.StatusOK, w.Code, "path=%s body=%s", path, w.Body.String())
		require.Len(t, gjson.GetBytes(w.Body.Bytes(), "models").Array(), 2)
		require.InDelta(t, 1.0, gjson.GetBytes(w.Body.Bytes(), "effective_video_multiplier").Float(), 1e-9)
	}

	// 2. Runway group: POST /v1/videos/estimate with official alias doubao-seedance-2-5 passes GroupModelAllowlist (flat 8s * $0.40 = $3.20).
	wEst := doReq(http.MethodPost, "/v1/videos/estimate", runwayKey.Key, `{"model":"doubao-seedance-2-5","resolution":"480p","duration":8}`)
	require.Equal(t, http.StatusOK, wEst.Code, wEst.Body.String())
	require.Equal(t, service.RunwayModelSeedance25, gjson.GetBytes(wEst.Body.Bytes(), "model").String())
	require.InDelta(t, 3.20, gjson.GetBytes(wEst.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)

	// 3. Runway group: POST /v1/videos/quote with Kling payload (model_name + mode=pro) works end-to-end (flat 5s * $0.90 = $4.50).
	wKling := doReq(http.MethodPost, "/v1/videos/quote", runwayKey.Key, `{"model_name":"kling-v4","mode":"pro","duration":"5"}`)
	require.Equal(t, http.StatusOK, wKling.Code, wKling.Body.String())
	require.Equal(t, service.RunwayModelKling4, gjson.GetBytes(wKling.Body.Bytes(), "model").String())
	require.Equal(t, "1080p", gjson.GetBytes(wKling.Body.Bytes(), "resolution").String())
	require.InDelta(t, 4.50, gjson.GetBytes(wKling.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)

	// 4. Runway group: GET /v1/videos/estimate with alias passes middleware (flat 10s * $0.60 = $6.00).
	wGetEst := doReq(http.MethodGet, "/v1/videos/estimate?model=doubao-seedance-2-5&resolution=720p&duration=10", runwayKey.Key, "")
	require.Equal(t, http.StatusOK, wGetEst.Code, wGetEst.Body.String())
	require.InDelta(t, 6.00, gjson.GetBytes(wGetEst.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)

	// 5. Runway group: disallowed model veo3_1 is blocked by GroupModelAllowlist middleware (404).
	wBlocked := doReq(http.MethodPost, "/v1/videos/estimate", runwayKey.Key, `{"model":"veo3_1","resolution":"1080p","duration":8}`)
	require.Equal(t, http.StatusNotFound, wBlocked.Code, wBlocked.Body.String())

	// 6. Runway group: GET /v1/models and GET /v1/models/seedance-2-5 embed live flat pricing.
	wModels := doReq(http.MethodGet, "/v1/models", runwayKey.Key, "")
	require.Equal(t, http.StatusOK, wModels.Code, wModels.Body.String())
	require.Len(t, gjson.GetBytes(wModels.Body.Bytes(), "data").Array(), 2)
	wSingle := doReq(http.MethodGet, "/v1/models/seedance-2-5", runwayKey.Key, "")
	require.Equal(t, http.StatusOK, wSingle.Code, wSingle.Body.String())
	require.InDelta(t, 0.40, gjson.GetBytes(wSingle.Body.Bytes(), "pricing.per_second_usd.480p").Float(), 1e-9)

	// 7. Composite group: POST /v1/videos/estimate with alias passes GroupModelAllowlist + compositeTarget.
	wCompEst := doReq(http.MethodPost, "/v1/videos/estimate", compositeKey.Key, `{"model":"doubao-seedance-2-5","resolution":"480p","duration":10}`)
	require.Equal(t, http.StatusOK, wCompEst.Code, wCompEst.Body.String())
	require.InDelta(t, 3.60, gjson.GetBytes(wCompEst.Body.Bytes(), "estimated_actual_cost_usd").Float(), 1e-9)

	wCompPricing := doReq(http.MethodGet, "/v1/videos/pricing", compositeKey.Key, "")
	require.Equal(t, http.StatusOK, wCompPricing.Code, wCompPricing.Body.String())
	require.Len(t, gjson.GetBytes(wCompPricing.Body.Bytes(), "models").Array(), 1)
	require.InDelta(t, 0.36, gjson.GetBytes(wCompPricing.Body.Bytes(), "models.0.effective_prices_usd_per_second.480p").Float(), 1e-9)

	// 8. Public docs endpoints (/llms.txt & /api/v1/docs/catalog) expose minimum public group prices
	// (0.36 from Composite vs 0.40 from Runway, and auto-cost 1.43 for 4k) and NEVER leak Exclusive group prices (0.01 / 0.02).
	wLLMs := doReq(http.MethodGet, "/llms.txt", "", "")
	require.Equal(t, http.StatusOK, wLLMs.Code)
	require.Contains(t, wLLMs.Body.String(), "480p: $0.36/s")
	require.NotContains(t, wLLMs.Body.String(), "$0.01/s")
	require.NotContains(t, wLLMs.Body.String(), "4k: $0.02/s")

	wCat := doReq(http.MethodGet, "/api/v1/docs/catalog", "", "")
	require.Equal(t, http.StatusOK, wCat.Code)
	var env struct {
		Code int                         `json:"code"`
		Data handler.DocsCatalogResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wCat.Body.Bytes(), &env))
	require.Equal(t, 0, env.Code)
	var seedanceDoc *handler.DocsVideoModelItem
	for i := range env.Data.VideoModels {
		if env.Data.VideoModels[i].ID == service.RunwayModelSeedance25 {
			seedanceDoc = &env.Data.VideoModels[i]
			break
		}
	}
	require.NotNil(t, seedanceDoc)
	require.InDelta(t, 0.36, seedanceDoc.PricingUSDPerSecond["480p"], 1e-9)
	// 4k uses public auto-cost ($1.43/s), never the exclusive group's $0.02/s!
	require.InDelta(t, 1.43, seedanceDoc.PricingUSDPerSecond["4k"], 1e-9)
}
