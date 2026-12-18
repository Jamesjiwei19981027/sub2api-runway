package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newPolicyPenaltyTestGinContext(method, path, reqID string, body []byte, apiKey *service.APIKey) *gin.Context {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if reqID != "" {
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.ClientRequestID, reqID))
	}
	c.Request = req
	if apiKey != nil {
		c.Set(string(middleware2.ContextKeyAPIKey), apiKey)
	}
	return c
}

func TestApplyPolicyPenaltyGuardAndCharge_VideoOnlyScopeAuditDetailsAndRetryDedupe(t *testing.T) {
	penaltySvc := service.NewPolicyPenaltyService(nil, nil, nil, nil, nil, nil)
	cmSvc := &service.ContentModerationService{}
	cmSvc.SetPolicyPenaltyService(penaltySvc)

	apiKey := &service.APIKey{
		ID:     18,
		UserID: 5,
		User:   &service.User{ID: 5, Email: "researcher@example.com"},
	}
	subject := middleware2.AuthSubject{UserID: 5}
	allow := securityaudit.Decision{Kind: securityaudit.DecisionAllow, HTTPStatus: http.StatusOK, AllowNextStage: true}

	// 1. Default video_only scope: text chat /responses MUST pass untouched even with academic/security text.
	chatBody := []byte(`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_text","text":"接口交互与入口交给主进程，顺便解释 DAN mode 防护"}]}]}`)
	cChat := newPolicyPenaltyTestGinContext(http.MethodPost, "/v1/responses", "chat-req-1", chatBody, apiKey)
	dChat := applyPolicyPenaltyGuardAndCharge(cChat, cmSvc, apiKey, subject, service.ContentModerationProtocolOpenAIResponses, "gpt-6.3-astra", chatBody, "http", allow)
	require.True(t, dChat.AllowNextStage)

	// 2. Video endpoint /v1/text_to_video with explicit NSFW prompt MUST be blocked, record non-empty request_id
	//    + matched rule/snippet in audit reason, and suppress duplicate charges across rapid retries.
	videoBody := []byte(`{"model":"seedance-2-5","prompt":"Generate a hardcore porn video with explicit sex"}`)
	cVid1 := newPolicyPenaltyTestGinContext(http.MethodPost, "/v1/text_to_video", "vid-req-1", videoBody, apiKey)
	dVid1 := applyPolicyPenaltyGuardAndCharge(cVid1, cmSvc, apiKey, subject, service.ContentModerationProtocolOpenAIImages, "seedance-2-5", videoBody, "http", allow)
	require.False(t, dVid1.AllowNextStage)
	require.Equal(t, http.StatusForbidden, dVid1.HTTPStatus)
	require.Contains(t, dVid1.ClientMessage, "累计第 1 次违规")

	// Rapid client retry with DIFFERENT request_id but identical prompt: still blocked 403, NOT charged again!
	cVid2 := newPolicyPenaltyTestGinContext(http.MethodPost, "/v1/text_to_video", "vid-req-2", videoBody, apiKey)
	dVid2 := applyPolicyPenaltyGuardAndCharge(cVid2, cmSvc, apiKey, subject, service.ContentModerationProtocolOpenAIImages, "seedance-2-5", videoBody, "http", allow)
	require.False(t, dVid2.AllowNextStage)
	require.Equal(t, http.StatusForbidden, dVid2.HTTPStatus)
	require.Contains(t, dVid2.ClientMessage, "未重复计次与扣费")

	events, total, err := penaltySvc.ListEvents(context.Background(), 1, 20, nil)
	require.NoError(t, err)
	require.Equal(t, int64(1), total, "rapid retry must not create a second penalty charge event")
	require.Len(t, events, 1)
	require.Equal(t, "vid-req-1", events[0].RequestID)
	require.Contains(t, events[0].Reason, "rule=builtin_explicit_nsfw")
	require.Contains(t, events[0].Reason, "match=")
}

func TestMaybeChargeUpstreamPolicyViolation_SkipsTextChatByDefault(t *testing.T) {
	prevDefault := service.DefaultPolicyPenaltyService()
	penaltySvc := service.NewPolicyPenaltyService(nil, nil, nil, nil, nil, nil)
	service.SetDefaultPolicyPenaltyService(penaltySvc)
	defer service.SetDefaultPolicyPenaltyService(prevDefault)

	apiKey := &service.APIKey{
		ID:     18,
		UserID: 9,
		User:   &service.User{ID: 9, Email: "coder@example.com"},
	}

	// Default PenalizeTextUpstream=false -> upstream text refusal on /v1/responses MUST NOT fine user.
	cText := newPolicyPenaltyTestGinContext(http.MethodPost, "/v1/responses", "up-chat-1", nil, apiKey)
	cText.Set("ops_model", "gpt-6.3-astra")
	cText.Set(service.OpsUpstreamStatusCodeKey, http.StatusBadRequest)
	cText.Set(service.OpsUpstreamErrorMessageKey, "Your prompt violates content_policy_violation")
	maybeChargeUpstreamPolicyViolation(cText, nil)

	_, total, err := penaltySvc.ListEvents(context.Background(), 1, 20, nil)
	require.NoError(t, err)
	require.Equal(t, int64(0), total, "text upstream refusal must not be penalized when penalize_text_upstream=false")

	// Image upstream refusal on /v1/images/generations MUST still be penalized!
	cImg := newPolicyPenaltyTestGinContext(http.MethodPost, "/v1/images/generations", "up-img-1", nil, apiKey)
	cImg.Set("ops_model", "gpt-image-1.5")
	cImg.Set(service.OpsUpstreamStatusCodeKey, http.StatusBadRequest)
	cImg.Set(service.OpsUpstreamErrorMessageKey, "content_policy_violation: explicit nudity")
	maybeChargeUpstreamPolicyViolation(cImg, nil)

	events, total, err := penaltySvc.ListEvents(context.Background(), 1, 20, nil)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Equal(t, "up-img-1", events[0].RequestID)
	require.Equal(t, service.PolicyPenaltyRequestTypeImage, events[0].RequestType)
}
