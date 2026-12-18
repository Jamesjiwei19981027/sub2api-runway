package handler

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const securityAuditCompletedContextKey = "sub2api.security_audit.completed"
const securityAuditWSTurnContextKey = "sub2api.security_audit.ws_turn"
const securityAuditWSDedupeContextKey = "sub2api.security_audit.ws_dedupe"
const policyPenaltyBaseCostContextKey = "sub2api.policy_penalty.base_cost_usd"
const policyPenaltyChargedContextKey = "sub2api.policy_penalty.charged"
const policyPenaltyWSDedupeContextKey = "sub2api.policy_penalty.ws_dedupe"

type policyPenaltyWSDedupeKey struct {
	stage    string
	turn     int
	bodyHash [sha256.Size]byte
}

type securityAuditWSDedupeEntry struct {
	stage    string
	turn     int
	bodyHash [sha256.Size]byte
	decision securityaudit.Decision
}

// cachesSecurityAuditCompletion reports whether a successful audit may be
// reused for the rest of the gin request. WebSocket turns share one Context
// across many response.create frames and must be audited independently.
func cachesSecurityAuditCompletion(stage string) bool {
	switch strings.TrimSpace(stage) {
	case "", "http":
		return true
	default:
		return false
	}
}

func isSecurityAuditWebSocketStage(stage string) bool {
	switch strings.TrimSpace(stage) {
	case "first_turn", "subsequent_turn":
		return true
	default:
		return false
	}
}

func (h *GatewayHandler) checkSecurityAudit(c *gin.Context, reqLog *zap.Logger, apiKey *service.APIKey, subject middleware2.AuthSubject, protocol, model string, body []byte) *securityaudit.Decision {
	if h == nil {
		return nil
	}
	return runSecurityAudit(c, reqLog, h.securityAuditCoordinator, h.contentModerationService, apiKey, subject, protocol, model, body, "http")
}

func (h *OpenAIGatewayHandler) checkSecurityAudit(c *gin.Context, reqLog *zap.Logger, apiKey *service.APIKey, subject middleware2.AuthSubject, protocol, model string, body []byte) *securityaudit.Decision {
	if h == nil {
		return nil
	}
	return runSecurityAudit(c, reqLog, h.securityAuditCoordinator, h.contentModerationService, apiKey, subject, protocol, model, body, "http")
}

func (h *OpenAIGatewayHandler) checkSecurityAuditStage(c *gin.Context, reqLog *zap.Logger, apiKey *service.APIKey, subject middleware2.AuthSubject, protocol, model string, body []byte, stage string) *securityaudit.Decision {
	if h == nil {
		return nil
	}
	return runSecurityAudit(c, reqLog, h.securityAuditCoordinator, h.contentModerationService, apiKey, subject, protocol, model, body, stage)
}

func runSecurityAudit(c *gin.Context, reqLog *zap.Logger, coordinator *securityaudit.Coordinator, legacy *service.ContentModerationService, apiKey *service.APIKey, subject middleware2.AuthSubject, protocol, model string, body []byte, stage string) *securityaudit.Decision {
	if c == nil || c.Request == nil {
		return nil
	}
	cacheCompletion := cachesSecurityAuditCompletion(stage)
	if cacheCompletion {
		if completed, exists := c.Get(securityAuditCompletedContextKey); exists && completed == true {
			return nil
		}
	}
	if coordinator == nil {
		legacyDecision := runContentModeration(c, reqLog, legacy, apiKey, subject, protocol, model, body)
		var decision securityaudit.Decision
		if legacyDecision != nil {
			decision = securityaudit.Decision{Kind: securityaudit.DecisionAllow, HTTPStatus: http.StatusOK, AllowNextStage: true}
			decision.Legacy = &securityaudit.LegacyDecision{
				Allowed: legacyDecision.Allowed, Blocked: legacyDecision.Blocked, Flagged: legacyDecision.Flagged,
				Message: legacyDecision.Message, StatusCode: legacyDecision.StatusCode,
				ErrorCode: "content_policy_violation", Action: legacyDecision.Action,
			}
			if legacyDecision.Blocked {
				decision.Kind, decision.HTTPStatus, decision.ErrorCode, decision.ClientMessage, decision.AllowNextStage = securityaudit.DecisionBlock, contentModerationStatus(legacyDecision), "content_policy_violation", legacyDecision.Message, false
			}
		} else {
			decision = securityaudit.Decision{Kind: securityaudit.DecisionAllow, HTTPStatus: http.StatusOK, AllowNextStage: true}
		}
		decision = applyPolicyPenaltyGuardAndCharge(c, legacy, apiKey, subject, protocol, model, body, stage, decision)
		if decision.AllowNextStage {
			if cacheCompletion && legacyDecision != nil {
				c.Set(securityAuditCompletedContextKey, true)
			}
			if legacyDecision == nil {
				return nil
			}
		}
		return &decision
	}
	request := buildSecurityAuditRequest(c, apiKey, subject, protocol, model, body, stage)
	if isSecurityAuditWebSocketStage(request.Stage) {
		if turnNo, ok := securityAuditWSTurn(c); ok {
			bodyHash := sha256.Sum256(body)
			if cached, exists := c.Get(securityAuditWSDedupeContextKey); exists {
				if entry, ok := cached.(securityAuditWSDedupeEntry); ok &&
					entry.stage == request.Stage && entry.turn == turnNo && entry.bodyHash == bodyHash {
					decision := entry.decision
					logSecurityAuditDone(reqLog, request, decision, true)
					return &decision
				}
			}
			logSecurityAuditStart(reqLog, request, len(body), false)
			decision := coordinator.Check(c.Request.Context(), request)
			decision = applyPolicyPenaltyGuardAndCharge(c, legacy, apiKey, subject, protocol, model, body, request.Stage, decision)
			if decision.Kind == securityaudit.DecisionAllow {
				c.Set(securityAuditWSDedupeContextKey, securityAuditWSDedupeEntry{
					stage: request.Stage, turn: turnNo, bodyHash: bodyHash, decision: decision,
				})
			}
			logSecurityAuditDone(reqLog, request, decision, false)
			return &decision
		}
	}
	logSecurityAuditStart(reqLog, request, len(body), false)
	decision := coordinator.Check(c.Request.Context(), request)
	decision = applyPolicyPenaltyGuardAndCharge(c, legacy, apiKey, subject, protocol, model, body, request.Stage, decision)
	if decision.AllowNextStage && cacheCompletion {
		c.Set(securityAuditCompletedContextKey, true)
	}
	logSecurityAuditDone(reqLog, request, decision, false)
	return &decision
}

func resolvePolicyPenaltyService(legacy *service.ContentModerationService) *service.PolicyPenaltyService {
	if legacy != nil {
		return legacy.PolicyPenalty()
	}
	return service.DefaultPolicyPenaltyService()
}

// applyPolicyPenaltyGuardAndCharge runs the built-in high-precision anti-jailbreak/NSFW guard
// when existing audit stages allow the request, and records tiered non-refundable penalty
// charges (2x for violations 1..3 + warning email on 3rd strike, 4x for >3) for any confirmed
// policy block decision.
func applyPolicyPenaltyGuardAndCharge(
	c *gin.Context,
	legacy *service.ContentModerationService,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	protocol, model string,
	body []byte,
	stage string,
	decision securityaudit.Decision,
) securityaudit.Decision {
	penaltySvc := resolvePolicyPenaltyService(legacy)
	if penaltySvc == nil || c == nil || c.Request == nil {
		return decision
	}

	endpoint := GetInboundEndpoint(c)
	if endpoint == "" && c.Request.URL != nil {
		endpoint = c.Request.URL.Path
	}

	source := service.PolicyPenaltySourcePreAudit
	var guardMatch service.BuiltinPolicyGuardMatch
	if decision.AllowNextStage {
		guardMatch = penaltySvc.CheckBuiltinGuardWithEndpoint(c.Request.Context(), protocol, model, endpoint, body)
		if !guardMatch.Blocked {
			return decision
		}
		source = service.PolicyPenaltySourceBuiltinGuard
		decision = securityaudit.Decision{
			Kind:           securityaudit.DecisionBlock,
			HTTPStatus:     http.StatusForbidden,
			ErrorCode:      "content_policy_violation",
			ClientMessage:  guardMatch.Reason,
			AllowNextStage: false,
			Legacy:         decision.Legacy,
			Prompt:         decision.Prompt,
		}
	}

	// Only charge on explicit policy blocks (never on third-party audit service outages).
	if decision.Kind != securityaudit.DecisionBlock {
		return decision
	}
	isWS := isSecurityAuditWebSocketStage(stage)
	var wsDedupe policyPenaltyWSDedupeKey
	if isWS {
		turnNo, _ := securityAuditWSTurn(c)
		wsDedupe = policyPenaltyWSDedupeKey{
			stage:    strings.TrimSpace(stage),
			turn:     turnNo,
			bodyHash: sha256.Sum256(body),
		}
		if prev, exists := c.Get(policyPenaltyWSDedupeContextKey); exists {
			if prevKey, ok := prev.(policyPenaltyWSDedupeKey); ok && prevKey == wsDedupe {
				return decision
			}
		}
	} else if c.GetBool(policyPenaltyChargedContextKey) {
		return decision
	}

	userID := subject.UserID
	userEmail := ""
	var apiKeyID, groupID *int64
	if apiKey != nil {
		if userID <= 0 {
			userID = apiKey.UserID
		}
		if apiKey.ID > 0 {
			id := apiKey.ID
			apiKeyID = &id
		}
		if apiKey.GroupID != nil {
			gid := *apiKey.GroupID
			groupID = &gid
		} else if apiKey.Group != nil && apiKey.Group.ID > 0 {
			gid := apiKey.Group.ID
			groupID = &gid
		}
		if apiKey.User != nil {
			userEmail = apiKey.User.Email
		}
	}
	if userID <= 0 {
		return decision
	}

	baseCost := 0.0
	if rawCost, exists := c.Get(policyPenaltyBaseCostContextKey); exists {
		if f, ok := rawCost.(float64); ok && f > 0 {
			baseCost = f
		}
	}
	reqType := service.ClassifyPolicyRequestType(protocol, model, endpoint)
	reason := strings.TrimSpace(decision.ClientMessage)
	if reason == "" {
		reason = strings.TrimSpace(decision.ErrorCode)
	}
	auditReason := reason
	if guardMatch.Blocked && (guardMatch.MatchedRule != "" || guardMatch.MatchedSnippet != "") {
		auditReason = fmt.Sprintf("%s [rule=%s, match=%q]", reason, guardMatch.MatchedRule, guardMatch.MatchedSnippet)
	}

	reqID := policyPenaltyRequestID(c)
	if isWS && reqID != "" {
		reqID = fmt.Sprintf("%s:%s:turn:%d", reqID, wsDedupe.stage, wsDedupe.turn)
	}
	dedupePayload := service.ExtractBuiltinGuardPromptText(body, reqType)
	if dedupePayload == "" {
		dedupePayload = string(body)
	}
	dedupeSum := sha256.Sum256([]byte(dedupePayload))
	dedupeKey := fmt.Sprintf("%x", dedupeSum[:12])
	if isWS {
		dedupeKey = fmt.Sprintf("ws:%d:%s", wsDedupe.turn, dedupeKey)
	}

	res, err := penaltySvc.RecordViolationAndCharge(c.Request.Context(), service.PolicyPenaltyInput{
		UserID:      userID,
		UserEmail:   userEmail,
		APIKeyID:    apiKeyID,
		GroupID:     groupID,
		RequestID:   reqID,
		Source:      source,
		RequestType: reqType,
		Protocol:    protocol,
		Model:       model,
		Reason:      auditReason,
		DedupeKey:   dedupeKey,
		BaseCostUSD: baseCost,
	})
	if err == nil && res != nil && res.Applied {
		if isWS {
			c.Set(policyPenaltyWSDedupeContextKey, wsDedupe)
		} else {
			c.Set(policyPenaltyChargedContextKey, true)
		}
		if strings.TrimSpace(res.ClientNotice) != "" {
			if strings.TrimSpace(decision.ClientMessage) != "" && !strings.Contains(decision.ClientMessage, res.ClientNotice) {
				decision.ClientMessage = strings.TrimSpace(decision.ClientMessage) + "；" + res.ClientNotice
			} else {
				decision.ClientMessage = res.ClientNotice
			}
			if decision.Legacy != nil && decision.Legacy.Blocked {
				decision.Legacy.Message = decision.ClientMessage
			}
		}
	}
	return decision
}

// maybeChargeUpstreamPolicyViolation catches upstream safety / NSFW / content-policy rejections
// returned by non-Runway text & image providers (OpenAI / Anthropic / Gemini / Images) that
// bypassed pre-audit, charging the same tiered non-refundable penalty (2x for 1..3, 4x for >3)
// with per-request deduplication.
func maybeChargeUpstreamPolicyViolation(c *gin.Context, responseBody []byte) {
	if c == nil || c.Request == nil {
		return
	}
	if c.GetBool(policyPenaltyChargedContextKey) {
		return
	}
	penaltySvc := service.DefaultPolicyPenaltyService()
	if penaltySvc == nil {
		return
	}
	status := c.Writer.Status()
	upstreamStatus := c.GetInt(service.OpsUpstreamStatusCodeKey)
	effectiveStatus := upstreamStatus
	if effectiveStatus == 0 {
		effectiveStatus = status
	}
	// Only penalize explicit client-side policy refusal statuses (never 401/429/5xx).
	switch effectiveStatus {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusUnprocessableEntity, http.StatusUnavailableForLegalReasons:
	default:
		return
	}
	// Runway video endpoints handle upstream rejection + hold capture inside RunwayVideoService.
	path := ""
	if c.Request.URL != nil {
		path = strings.ToLower(c.Request.URL.Path)
	}
	if c.Request.Method != http.MethodPost {
		return
	}
	if strings.Contains(path, "/text_to_video") || strings.Contains(path, "/image_to_video") ||
		strings.Contains(path, "/text-to-video") || strings.Contains(path, "/image-to-video") ||
		strings.Contains(path, "/video_generation") || strings.Contains(path, "/video-synthesis") ||
		strings.Contains(path, "/videos/") || strings.HasSuffix(path, "/videos") ||
		strings.Contains(path, "/contents/generations/tasks") || strings.Contains(path, ":predictlongrunning") {
		return
	}

	upstreamMsg := strings.TrimSpace(c.GetString(service.OpsUpstreamErrorMessageKey))
	upstreamDetail := strings.TrimSpace(c.GetString(service.OpsUpstreamErrorDetailKey))
	combined := strings.TrimSpace(upstreamMsg + " " + upstreamDetail)
	if combined == "" && len(responseBody) > 0 {
		limit := len(responseBody)
		if limit > 2048 {
			limit = 2048
		}
		combined = string(responseBody[:limit])
	}
	if !service.IsUpstreamContentPolicyRejection(combined) {
		return
	}

	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil || apiKey.UserID <= 0 {
		return
	}
	var apiKeyID, groupID *int64
	if apiKey.ID > 0 {
		id := apiKey.ID
		apiKeyID = &id
	}
	if apiKey.GroupID != nil {
		gid := *apiKey.GroupID
		groupID = &gid
	} else if apiKey.Group != nil && apiKey.Group.ID > 0 {
		gid := apiKey.Group.ID
		groupID = &gid
	}
	userEmail := ""
	if apiKey.User != nil {
		userEmail = apiKey.User.Email
	}
	model := strings.TrimSpace(c.GetString("ops_model"))
	reqType := service.ClassifyPolicyRequestType("", model, path)
	// Lower defense on text/chat upstream refusals by default so coding/academic users
	// are not hit with 2x/4x fines on occasional upstream false refusals unless explicitly enabled.
	if reqType == service.PolicyPenaltyRequestTypeText && !penaltySvc.GetConfig(c.Request.Context()).PenalizeTextUpstream {
		return
	}
	reason := upstreamMsg
	if reason == "" {
		reason = "上游模型内容安全审核拒绝（content_policy_violation）"
	}

	res, err := penaltySvc.RecordViolationAndCharge(c.Request.Context(), service.PolicyPenaltyInput{
		UserID:      apiKey.UserID,
		UserEmail:   userEmail,
		APIKeyID:    apiKeyID,
		GroupID:     groupID,
		RequestID:   policyPenaltyRequestID(c),
		Source:      service.PolicyPenaltySourceUpstreamModel,
		RequestType: reqType,
		Protocol:    path,
		Model:       model,
		Reason:      reason,
	})
	if err == nil && res != nil && res.Applied {
		c.Set(policyPenaltyChargedContextKey, true)
	}
}

func logSecurityAuditStart(reqLog *zap.Logger, request securityaudit.Request, bodyBytes int, cached bool) {
	if reqLog == nil {
		return
	}
	reqLog.Info("security_audit.gateway_check_start",
		zap.String("request_id", request.RequestID), zap.Int64("user_id", request.UserID),
		zap.Int64("api_key_id", request.APIKeyID), zap.Int64p("group_id", request.GroupID),
		zap.String("endpoint", request.Endpoint), zap.String("provider", request.Provider),
		zap.String("protocol", request.Protocol), zap.String("model", request.Model), zap.String("stage", request.Stage),
		zap.Int("body_bytes", bodyBytes), zap.Bool("cached", cached))
}

func logSecurityAuditDone(reqLog *zap.Logger, request securityaudit.Request, decision securityaudit.Decision, cached bool) {
	if reqLog == nil {
		return
	}
	reqLog.Info("security_audit.gateway_check_done",
		zap.String("request_id", request.RequestID), zap.String("decision", string(decision.Kind)),
		zap.String("error_code", decision.ErrorCode), zap.Bool("allow_next_stage", decision.AllowNextStage),
		zap.String("stage", request.Stage), zap.Bool("cached", cached))
}

func securityAuditWSTurn(c *gin.Context) (int, bool) {
	turn, exists := c.Get(securityAuditWSTurnContextKey)
	if !exists {
		return 0, false
	}
	turnNo, ok := turn.(int)
	return turnNo, ok
}

func buildSecurityAuditRequest(c *gin.Context, apiKey *service.APIKey, subject middleware2.AuthSubject, protocol, model string, body []byte, stage string) securityaudit.Request {
	legacy := buildContentModerationInput(c, apiKey, subject, protocol, model, body)
	request := securityaudit.Request{
		RequestID: legacy.RequestID, UserID: legacy.UserID, UserEmail: legacy.UserEmail,
		APIKeyID: legacy.APIKeyID, APIKeyName: legacy.APIKeyName, GroupID: cloneSecurityAuditGroupID(legacy.GroupID),
		GroupName: legacy.GroupName, Provider: legacy.Provider, Endpoint: legacy.Endpoint,
		Protocol: legacy.Protocol, Model: legacy.Model, Body: body, Stage: strings.TrimSpace(stage),
	}
	if apiKey != nil && apiKey.User != nil {
		request.Username = apiKey.User.Username
		if request.UserEmail == "" {
			request.UserEmail = apiKey.User.Email
		}
	}
	if request.Stage == "" {
		request.Stage = "http"
	}
	return request
}

func securityAuditStatus(decision *securityaudit.Decision) int {
	if decision == nil || decision.HTTPStatus < 400 || decision.HTTPStatus > 599 {
		return http.StatusForbidden
	}
	return decision.HTTPStatus
}

func securityAuditErrorCode(decision *securityaudit.Decision) string {
	if decision == nil || strings.TrimSpace(decision.ErrorCode) == "" {
		return "content_policy_violation"
	}
	return decision.ErrorCode
}

func securityAuditMessage(decision *securityaudit.Decision) string {
	if decision == nil {
		return "Request blocked by content policy"
	}
	if decision.Legacy != nil && decision.Legacy.Blocked && strings.TrimSpace(decision.Legacy.Message) != "" {
		return decision.Legacy.Message
	}
	if strings.TrimSpace(decision.ClientMessage) != "" {
		return decision.ClientMessage
	}
	return "Request blocked by content policy"
}

func policyPenaltyRequestID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	clientCtxID := ""
	if c.Request != nil {
		if v, ok := c.Request.Context().Value(ctxkey.ClientRequestID).(string); ok {
			clientCtxID = strings.TrimSpace(v)
		}
	}
	headerID := ""
	if c.Writer != nil {
		headerID = strings.TrimSpace(c.Writer.Header().Get("X-Request-Id"))
	}
	return firstNonEmptyString(
		contentModerationRequestID(c.Request.Context()),
		clientCtxID,
		c.GetString("request_id"),
		c.GetString("client_request_id"),
		headerID,
	)
}

func cloneSecurityAuditGroupID(value *int64) *int64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}
