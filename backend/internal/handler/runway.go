package handler

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// RunwayTasks exposes the Runway Dev API compatible async video task protocol
// for Runway website subscription accounts (session auth, no Dev API key).
//   - POST /v1/text_to_video  (text to video)
//   - POST /v1/image_to_video (image to video)
//   - GET  /v1/tasks/:task_id (status; content download via the same lookup)
//   - DELETE /v1/tasks/:task_id (cancel)
//
// 任务与计费规则仿 Seedance：创建不扣费，首次查询到 succeeded 且有 video_url
// 后才按网站 credits/秒扣费，重复查询由共享 claim 去重；Redis 任务绑定 24
// 小时；查询/删除只能访问同一用户、同一 Key、同一分组创建的任务。
func (h *OpenAIGatewayHandler) RunwayTasks(c *gin.Context) {
	if c.Request.Method == http.MethodPost && c.GetHeader("Content-Type") != "" {
		mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if err != nil || mediaType != "application/json" {
			h.errorResponse(c, http.StatusUnsupportedMediaType, "invalid_request_error", "Runway requires application/json")
			return
		}
	}
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key.Group == nil || (key.Group.Platform != service.PlatformRunway && key.Group.Platform != service.PlatformComposite) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Runway requires a Runway or composite group")
		return
	}
	endpoint := service.RunwayEndpointCreate
	setActualUpstreamEndpoint(c, EndpointRunwayTextToVideo)
	if strings.Contains(c.Request.URL.Path, "/image_to_video") {
		setActualUpstreamEndpoint(c, EndpointRunwayImageToVideo)
	}
	taskID := ""
	if c.Request.Method != http.MethodPost {
		taskID = service.RunwayTaskKey(c.Param("task_id"))
		endpoint = service.RunwayEndpointStatus
		setActualUpstreamEndpoint(c, EndpointRunwayTasks)
		if c.Request.Method == http.MethodDelete {
			endpoint = service.RunwayEndpointDelete
		}
	}
	h.handleGrokMedia(c, endpoint, taskID)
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
	merged.RequestID = service.StableRunwayBillingRequestID(taskID)
	merged.ResponseID = taskID
	merged.Duration = service.GrokVideoE2EDuration(pending.CreatedAt, time.Now())
	return &merged
}
