package handler

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// RunwayTasks exposes Runway text-to-video and image-to-video creation and
// owner-scoped task lookup across all supported Runway web video models.
// Cancellation returns 501. Admission freezes the explicit USD/second price;
// a durable background worker settles or refunds it. Polling by the client is
// never the trigger for charging the wallet.
func (h *OpenAIGatewayHandler) RunwayTasks(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("CDN-Cache-Control", "no-store")
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil || (key.Group.Platform != service.PlatformRunway && key.Group.Platform != service.PlatformComposite) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Runway requires a Runway or composite group")
		return
	}
	if h.runwayVideo == nil {
		h.errorResponse(c, http.StatusServiceUnavailable, "runway_unavailable", "Runway task service is unavailable")
		return
	}
	if c.Request.Method == http.MethodDelete {
		h.errorResponse(c, http.StatusNotImplemented, "runway_unsupported", "This Runway operation is not available")
		return
	}
	var job *service.RunwayVideoJob
	var err error
	if c.Request.Method == http.MethodGet {
		taskID := strings.TrimSpace(c.Param("task_id"))
		if taskID == "" {
			taskID = strings.TrimSpace(c.Param("request_id"))
		}
		job, err = h.runwayVideo.Find(c.Request.Context(), key, taskID)
	} else {
		mediaType, _, parseErr := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if parseErr != nil || mediaType != "application/json" {
			h.errorResponse(c, http.StatusUnsupportedMediaType, "invalid_request_error", "Runway requires application/json")
			return
		}
		isImageToVideo := strings.Contains(c.Request.URL.Path, "/image_to_video")
		// Allow up to 20 MiB when an image data URL may be embedded (/image_to_video or /videos*);
		// keep /text_to_video bounded at 1 MiB.
		const (
			textToVideoLimit  int64 = 1 << 20
			imageToVideoLimit int64 = 20 << 20
		)
		maxBody := textToVideoLimit
		if isImageToVideo || strings.Contains(c.Request.URL.Path, "/videos") {
			maxBody = imageToVideoLimit
		}
		body, readErr := io.ReadAll(io.LimitReader(c.Request.Body, maxBody+1))
		if readErr != nil || int64(len(body)) > maxBody {
			msg := "Runway request exceeds 1 MiB"
			if maxBody == imageToVideoLimit {
				msg = "Runway request exceeds 20 MiB"
			}
			h.errorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", msg)
			return
		}
		parsed, parseErr := service.ParseRunwayRequest(body)
		if parseErr != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", parseErr.Error())
			return
		}
		if isImageToVideo && parsed.ImageURL == "" && parsed.ImageDataURL == "" {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "prompt_image or image_url is required for image_to_video")
			return
		}
		if err = h.billingCacheService.CheckBillingEligibility(c.Request.Context(), key.User, key, key.Group, nil, service.PlatformRunway); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok {
			h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
			return
		}
		reqLog := requestLogger(c, "handler.openai_gateway.runway")
		if !service.GroupAllowsImageGeneration(key.Group) {
			h.errorResponse(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
			return
		}
		moderationBody := service.GrokMediaRequestInfo{Model: parsed.Model, Prompt: parsed.Prompt}.ModerationBody()
		decision := h.checkSecurityAudit(c, reqLog, key, subject, service.ContentModerationProtocolOpenAIImages, parsed.Model, moderationBody)
		if decision != nil && !decision.AllowNextStage {
			h.openAISecurityAuditError(c, decision)
			return
		}
		streamStarted := false
		release, acquired := h.acquireResponsesUserSlot(c, subject.UserID, subject.Concurrency, false, &streamStarted, reqLog)
		if !acquired {
			return
		}
		if release != nil {
			defer release()
		}
		job, err = h.runwayVideo.Create(c.Request.Context(), key, body, strings.TrimSpace(c.GetHeader("Idempotency-Key")))
	}
	if err != nil {
		if errors.Is(err, service.ErrNoAvailableAccounts) {
			h.errorResponse(c, http.StatusServiceUnavailable, "runway_no_eligible_account", "No available Runway account")
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	c.JSON(http.StatusOK, job.Public())
}

// Runway 视频按网站 credits/秒计费（Seedance 2.5 720p 实测 30/s、1080p UI
// 报价 68/s 未实测；Gen-4.5 12/s、Gen-4 Turbo 5/s 未实核），
// 由 ForwardRunway 在 succeeded 时把 credits 数写进 Usage.OutputTokens。
// 与 Seedance 一样：只有首次 claim 成功才真正记账，重复轮询不重复扣费。
func prepareRunwayCompletionBilling(ctx context.Context, h *OpenAIGatewayHandler, key *service.APIKey, subject middleware.AuthSubject, taskID string, result *service.OpenAIForwardResult) *service.OpenAIForwardResult {
	if result == nil || result.VideoCount <= 0 || result.Usage.OutputTokens <= 0 {
		return nil
	}
	pending, err := h.gatewayService.LoadGrokVideoPendingBilling(ctx, taskID, subject.UserID, key.ID)
	if err != nil || pending == nil {
		return nil
	}
	claimed, err := h.gatewayService.ClaimGrokVideoBilling(ctx, taskID, subject.UserID, key.ID)
	if err != nil || !claimed {
		return nil
	}
	merged := *result
	merged.Model = pending.Model
	merged.BillingModel = firstNonEmptyString(pending.BillingModel, pending.Model)
	merged.UpstreamModel = firstNonEmptyString(pending.UpstreamModel, result.UpstreamModel)
	merged.VideoResolution = firstNonEmptyString(pending.VideoResolution, result.VideoResolution)
	if merged.VideoDurationSeconds <= 0 {
		merged.VideoDurationSeconds = pending.VideoDurationSeconds
	}
	merged.Usage.OutputTokens = service.RunwayCreditsForResolution(merged.UpstreamModel, merged.VideoDurationSeconds, merged.VideoResolution)
	merged.RequestID = service.StableRunwayBillingRequestID(taskID)
	merged.ResponseID = taskID
	merged.Duration = service.GrokVideoE2EDuration(pending.CreatedAt, time.Now())
	return &merged
}
