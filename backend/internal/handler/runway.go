package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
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
		// Allow up to 64 MiB when inline image data URLs (first/end frame or multi-image references)
		// may be embedded (/image_to_video or /videos*); keep /text_to_video bounded at 1 MiB.
		const (
			textToVideoLimit  int64 = 1 << 20
			imageToVideoLimit int64 = 64 << 20
		)
		maxBody := textToVideoLimit
		if isImageToVideo || strings.Contains(c.Request.URL.Path, "/videos") {
			maxBody = imageToVideoLimit
		}
		body, readErr := io.ReadAll(io.LimitReader(c.Request.Body, maxBody+1))
		if readErr != nil || int64(len(body)) > maxBody {
			msg := "Runway request exceeds 1 MiB"
			if maxBody == imageToVideoLimit {
				msg = "Runway request exceeds 64 MiB"
			}
			h.errorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", msg)
			return
		}
		normalized, normErr := service.NormalizeOfficialVideoRequest(body, service.OfficialVideoRequestOptions{
			Protocol:       service.RunwayProtocolNative,
			IsImageToVideo: isImageToVideo,
		})
		if normErr != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", normErr.Error())
			return
		}
		body = normalized.Body
		parsed, parseErr := service.ParseRunwayRequest(body)
		if parseErr != nil {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", parseErr.Error())
			return
		}
		if isImageToVideo && !parsed.HasAnyInputImage() {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "prompt_image, image_url, or reference_images is required for image_to_video")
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
		if estCost, ok := h.runwayVideo.EstimateVideoCost(c.Request.Context(), key, parsed); ok {
			c.Set(policyPenaltyBaseCostContextKey, estCost)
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
		if errors.Is(err, service.ErrRunwayInsufficientCredits) {
			h.errorResponse(c, http.StatusServiceUnavailable, "runway_insufficient_credits", err.Error())
			return
		}
		if errors.Is(err, service.ErrRunwayBusy) {
			h.errorResponse(c, http.StatusTooManyRequests, "runway_busy", err.Error())
			return
		}
		response.ErrorFrom(c, err)
		return
	}
	payload := decorateRunwayPublicPayload(c, h.runwayVideo, job)
	if strings.Contains(c.Request.URL.Path, "/videos") {
		payload["request_id"] = job.ID
		if videoURL, ok := payload["video_url"].(string); ok && videoURL != "" {
			payload["video"] = map[string]any{
				"url":      videoURL,
				"duration": job.Duration,
			}
		}
	}
	c.JSON(http.StatusOK, payload)
}

func buildRunwayExternalBaseURL(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	proto := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Proto"), ",")[0])
	if proto == "" {
		if c.Request.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	host := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Host"), ",")[0])
	if host == "" {
		host = strings.TrimSpace(c.Request.Host)
	}
	if host == "" {
		return ""
	}
	return proto + "://" + host
}

func decorateRunwayPublicPayload(c *gin.Context, svc *service.RunwayVideoService, job *service.RunwayVideoJob) map[string]any {
	out := job.Public()
	if svc == nil || job == nil || !job.Settled || job.Status != "succeeded" || strings.TrimSpace(job.Task.VideoURL) == "" {
		return out
	}
	out["upstream_video_url"] = job.Task.VideoURL
	out["content_url"] = "/v1/videos/" + url.PathEscape(job.ID) + "/content"
	if signedURL := svc.SignMediaURL(job.ID, buildRunwayExternalBaseURL(c), service.RunwayMediaDefaultSignTTL); signedURL != "" {
		out["video_url"] = signedURL
		out["output"] = []string{signedURL}
		out["download_url"] = signedURL + "&download=1"
	}
	return out
}

// RunwayTaskContent streams or downloads a completed Runway video with API-key
// owner isolation via OpenAI-compatible /v1/videos/:request_id/content and
// /v1/tasks/:task_id/content routes.
func (h *OpenAIGatewayHandler) RunwayTaskContent(c *gin.Context) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil || (key.Group.Platform != service.PlatformRunway && key.Group.Platform != service.PlatformComposite) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Runway requires a Runway or composite group")
		return
	}
	if h.runwayVideo == nil {
		h.errorResponse(c, http.StatusServiceUnavailable, "runway_unavailable", "Runway task service is unavailable")
		return
	}
	taskID := firstNonEmptyString(
		strings.TrimSpace(c.Param("task_id")),
		strings.TrimSpace(c.Param("request_id")),
		strings.TrimSpace(c.Param("id")),
	)
	if taskID == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Task ID is required")
		return
	}
	job, err := h.runwayVideo.Find(c.Request.Context(), key, taskID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if !job.Settled || job.Status != "succeeded" || strings.TrimSpace(job.Task.VideoURL) == "" {
		h.errorResponse(c, http.StatusConflict, "runway_video_not_ready", "Runway video is not ready yet")
		return
	}
	h.serveRunwayCachedVideo(c, job)
}

// RunwaySignedMedia serves a cached Runway MP4 via a time-limited HMAC-signed URL
// so browser previews, desktop Agents, and curl downloads work without extra headers
// and support full HTTP Range seeking.
func (h *OpenAIGatewayHandler) RunwaySignedMedia(c *gin.Context) {
	if h.runwayVideo == nil {
		h.errorResponse(c, http.StatusServiceUnavailable, "runway_unavailable", "Runway task service is unavailable")
		return
	}
	taskID := strings.TrimSpace(c.Param("task_id"))
	exp := strings.TrimSpace(c.Query("exp"))
	sig := strings.TrimSpace(c.Query("sig"))
	if !h.runwayVideo.VerifyMediaSignature(taskID, exp, sig) {
		h.errorResponse(c, http.StatusForbidden, "invalid_signature", "Media link is invalid or has expired")
		return
	}
	job, err := h.runwayVideo.FindByIDUnscoped(c.Request.Context(), taskID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if !job.Settled || job.Status != "succeeded" || strings.TrimSpace(job.Task.VideoURL) == "" {
		h.errorResponse(c, http.StatusConflict, "runway_video_not_ready", "Runway video is not ready yet")
		return
	}
	h.serveRunwayCachedVideo(c, job)
}

func runwayMediaFilename(taskID string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(taskID), "runway:")
	var b strings.Builder
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 24 {
			break
		}
	}
	if b.Len() == 0 {
		return "runway-video.mp4"
	}
	return "runway-" + b.String() + ".mp4"
}

func (h *OpenAIGatewayHandler) serveRunwayCachedVideo(c *gin.Context, job *service.RunwayVideoJob) {
	filename := runwayMediaFilename(job.ID)
	disposition := "inline"
	if dl := strings.TrimSpace(c.Query("download")); dl == "1" || strings.EqualFold(dl, "true") {
		disposition = "attachment"
	}

	filePath, contentType, err := h.runwayVideo.EnsureCachedMedia(c.Request.Context(), job)
	if err == nil && filePath != "" {
		f, openErr := os.Open(filePath)
		if openErr == nil {
			defer f.Close()
			if info, statErr := f.Stat(); statErr == nil && info.Size() > 0 {
				if contentType == "" {
					contentType = "video/mp4"
				}
				c.Header("Content-Type", contentType)
				c.Header("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, filename))
				c.Header("Cache-Control", "private, max-age=3600")
				c.Header("X-Content-Type-Options", "nosniff")
				c.Header("X-Runway-Media-Cache", "HIT")
				http.ServeContent(c.Writer, c.Request, filename, info.ModTime(), f)
				return
			}
		}
	}

	// Fallback: stream directly from upstream if local cache could not be populated.
	resp, streamErr := h.runwayVideo.StreamUpstreamMedia(c.Request.Context(), job, c.GetHeader("Range"))
	if streamErr != nil {
		h.errorResponse(c, http.StatusBadGateway, "runway_media_fetch_failed", "Failed to fetch Runway video from upstream")
		return
	}
	defer resp.Body.Close()

	ct := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if ct == "" {
		ct = "video/mp4"
	}
	c.Header("Content-Type", ct)
	c.Header("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, filename))
	c.Header("Cache-Control", "private, max-age=300")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Runway-Media-Cache", "STREAM")
	for _, hdr := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(hdr); v != "" {
			c.Header(hdr, v)
		}
	}
	c.Status(resp.StatusCode)
	if c.Request.Method != http.MethodHead {
		_, _ = io.Copy(c.Writer, resp.Body)
	}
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
