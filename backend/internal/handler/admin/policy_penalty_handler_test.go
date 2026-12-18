//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPolicyPenaltyAdminEndpoints_ConfigValidationUsersResetAndEvents(t *testing.T) {
	gin.SetMode(gin.TestMode)
	penaltySvc := service.NewPolicyPenaltyService(nil, nil, nil, nil, nil, nil)
	cmSvc := &service.ContentModerationService{}
	cmSvc.SetPolicyPenaltyService(penaltySvc)
	h := NewContentModerationHandler(cmSvc)

	r := gin.New()
	risk := r.Group("/api/v1/admin/risk-control")
	risk.GET("/penalty/config", h.GetPolicyPenaltyConfig)
	risk.PUT("/penalty/config", h.UpdatePolicyPenaltyConfig)
	risk.GET("/penalty/users", h.ListPolicyPenaltyUsers)
	risk.POST("/penalty/users/:id/reset", h.ResetPolicyPenaltyUser)
	risk.GET("/penalty/events", h.ListPolicyPenaltyEvents)

	// 1. GET default config
	wGet := httptest.NewRecorder()
	r.ServeHTTP(wGet, httptest.NewRequest(http.MethodGet, "/api/v1/admin/risk-control/penalty/config", nil))
	require.Equal(t, http.StatusOK, wGet.Code)
	require.Contains(t, wGet.Body.String(), `"warning_threshold":3`)
	require.Contains(t, wGet.Body.String(), `"tier1_multiplier":2`)
	require.Contains(t, wGet.Body.String(), `"tier2_multiplier":4`)
	require.Contains(t, wGet.Body.String(), `"builtin_guard_scope":"video_only"`)
	require.Contains(t, wGet.Body.String(), `"penalize_text_upstream":false`)

	// 1b. PUT invalid builtin_guard_scope -> HTTP 400
	badScopePayload, _ := json.Marshal(service.PolicyPenaltyConfig{
		Enabled:             true,
		BuiltinGuardEnabled: true,
		BuiltinGuardScope:   "invalid",
		WarningThreshold:    3,
		Tier1Multiplier:     2.0,
		Tier2Multiplier:     4.0,
	})
	wBadScope := httptest.NewRecorder()
	reqBadScope := httptest.NewRequest(http.MethodPut, "/api/v1/admin/risk-control/penalty/config", bytes.NewReader(badScopePayload))
	reqBadScope.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wBadScope, reqBadScope)
	require.Equal(t, http.StatusBadRequest, wBadScope.Code)

	// 2. PUT invalid config (tier2 < tier1) -> HTTP 400
	badPayload, _ := json.Marshal(service.PolicyPenaltyConfig{
		Enabled:             true,
		BuiltinGuardEnabled: true,
		WarningThreshold:    3,
		Tier1Multiplier:     3.0,
		Tier2Multiplier:     2.0,
	})
	wBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPut, "/api/v1/admin/risk-control/penalty/config", bytes.NewReader(badPayload))
	reqBad.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wBad, reqBad)
	require.Equal(t, http.StatusBadRequest, wBad.Code)

	// 3. PUT valid config with fractional multipliers and custom terms -> HTTP 200
	okPayload, _ := json.Marshal(service.PolicyPenaltyConfig{
		Enabled:              true,
		BuiltinGuardEnabled:  true,
		BuiltinGuardScope:    service.PolicyGuardScopeMediaOnly,
		PenalizeTextUpstream: false,
		WarningThreshold:     3,
		Tier1Multiplier:      2.5,
		Tier2Multiplier:      4.5,
		TextBasePenaltyUSD:   0.15,
		ImageBasePenaltyUSD:  0.30,
		VideoBasePenaltyUSD:  0.60,
		SendWarningEmail:     true,
		CustomBlockedTerms:   []string{"banned_phrase_1", "banned_phrase_1", "  banned_phrase_2 "},
	})
	wOK := httptest.NewRecorder()
	reqOK := httptest.NewRequest(http.MethodPut, "/api/v1/admin/risk-control/penalty/config", bytes.NewReader(okPayload))
	reqOK.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wOK, reqOK)
	require.Equal(t, http.StatusOK, wOK.Code)
	require.Contains(t, wOK.Body.String(), `"tier1_multiplier":2.5`)
	require.Contains(t, wOK.Body.String(), `"builtin_guard_scope":"media_only"`)
	require.Contains(t, wOK.Body.String(), `"banned_phrase_2"`)

	// 4. Seed one violation event, inspect users & events, then reset user
	_, err := penaltySvc.RecordViolationAndCharge(context.Background(), service.PolicyPenaltyInput{
		UserID:      77,
		UserEmail:   "violator77@example.com",
		Source:      service.PolicyPenaltySourceBuiltinGuard,
		RequestType: service.PolicyPenaltyRequestTypeText,
		Model:       "gpt-6.3-astra",
		Reason:      "jailbreak_attempt",
	})
	require.NoError(t, err)

	wUsers := httptest.NewRecorder()
	r.ServeHTTP(wUsers, httptest.NewRequest(http.MethodGet, "/api/v1/admin/risk-control/penalty/users?search=violator77", nil))
	require.Equal(t, http.StatusOK, wUsers.Code)
	require.Contains(t, wUsers.Body.String(), `"user_id":77`)

	wEvents := httptest.NewRecorder()
	r.ServeHTTP(wEvents, httptest.NewRequest(http.MethodGet, "/api/v1/admin/risk-control/penalty/events?user_id=77", nil))
	require.Equal(t, http.StatusOK, wEvents.Code)
	require.Contains(t, wEvents.Body.String(), `"violation_number":1`)

	// Invalid user id -> HTTP 400
	wResetBad := httptest.NewRecorder()
	r.ServeHTTP(wResetBad, httptest.NewRequest(http.MethodPost, "/api/v1/admin/risk-control/penalty/users/abc/reset", nil))
	require.Equal(t, http.StatusBadRequest, wResetBad.Code)

	// Valid reset -> HTTP 200 and user disappears from violating users list
	wReset := httptest.NewRecorder()
	r.ServeHTTP(wReset, httptest.NewRequest(http.MethodPost, "/api/v1/admin/risk-control/penalty/users/77/reset", nil))
	require.Equal(t, http.StatusOK, wReset.Code)

	wUsersAfter := httptest.NewRecorder()
	r.ServeHTTP(wUsersAfter, httptest.NewRequest(http.MethodGet, "/api/v1/admin/risk-control/penalty/users", nil))
	require.Equal(t, http.StatusOK, wUsersAfter.Code)
	require.Contains(t, wUsersAfter.Body.String(), `"total":0`)
}
