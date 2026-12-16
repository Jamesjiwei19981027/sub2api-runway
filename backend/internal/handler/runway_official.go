package handler

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// DashScopeVideoTasks exposes Alibaba Cloud Model Studio (DashScope) / HappyWan / Wan
// native video synthesis & polling endpoints:
//   - POST /api/v1/services/aigc/video-generation/video-synthesis
//   - POST /api/v1/videos/tasks
//   - GET  /api/v1/tasks/:task_id
//   - GET  /api/v1/videos/tasks/:task_id
func (h *OpenAIGatewayHandler) DashScopeVideoTasks(c *gin.Context) {
	h.runwayTasksWithProtocol(c, service.OfficialVideoRequestOptions{
		Protocol: service.RunwayProtocolDashScope,
	})
}

// KlingVideoTasks exposes Kling AI native video generation & polling endpoints:
//   - POST/GET /v1/videos/text2video[/:task_id]
//   - POST/GET /v1/videos/image2video[/:task_id]
//   - POST/GET /v1/videos/multi-image2video[/:task_id]
//   - POST/GET /v1/videos/omni-video[/:task_id]
func (h *OpenAIGatewayHandler) KlingVideoTasks(c *gin.Context) {
	path := strings.ToLower(c.Request.URL.Path)
	h.runwayTasksWithProtocol(c, service.OfficialVideoRequestOptions{
		Protocol:       service.RunwayProtocolKling,
		IsImageToVideo: strings.Contains(path, "/image2video"),
		IsMultiImage:   strings.Contains(path, "/multi-image2video"),
	})
}

// MiniMaxVideoTasks exposes MiniMax Hailuo native video generation & query endpoints:
//   - POST /v1/video_generation
//   - GET  /v1/query/video_generation?task_id=...
func (h *OpenAIGatewayHandler) MiniMaxVideoTasks(c *gin.Context) {
	h.runwayTasksWithProtocol(c, service.OfficialVideoRequestOptions{
		Protocol: service.RunwayProtocolMiniMax,
	})
}

// MiniMaxFileRetrieve exposes MiniMax's GET /v1/files/retrieve?file_id=... endpoint
// so official Hailuo SDKs / workflows that resolve file_id -> download_url work seamlessly.
func (h *OpenAIGatewayHandler) MiniMaxFileRetrieve(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("CDN-Cache-Control", "no-store")
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil || (key.Group.Platform != service.PlatformRunway && key.Group.Platform != service.PlatformComposite) {
		c.JSON(http.StatusForbidden, gin.H{
			"base_resp": gin.H{"status_code": 1004, "status_msg": "MiniMax video retrieval requires a Runway or composite group"},
		})
		return
	}
	if h.runwayVideo == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"base_resp": gin.H{"status_code": 1000, "status_msg": "Video task service is unavailable"},
		})
		return
	}
	fileID := strings.TrimSpace(c.Query("file_id"))
	if fileID == "" {
		fileID = strings.TrimSpace(c.Query("task_id"))
	}
	if fileID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"base_resp": gin.H{"status_code": 2013, "status_msg": "file_id is required"},
		})
		return
	}
	job, err := h.runwayVideo.Find(c.Request.Context(), key, fileID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"base_resp": gin.H{"status_code": 2013, "status_msg": "Video file not found"},
		})
		return
	}
	if !job.Settled || job.Status != "succeeded" || strings.TrimSpace(job.Task.VideoURL) == "" {
		c.JSON(http.StatusConflict, gin.H{
			"base_resp": gin.H{"status_code": 2013, "status_msg": "Video file is not ready yet"},
		})
		return
	}
	videoURL, downloadURL := resolveRunwayMediaURLs(c, h.runwayVideo, job)
	c.JSON(http.StatusOK, gin.H{
		"file": gin.H{
			"file_id":      job.ID,
			"filename":     runwayMediaFilename(job.ID),
			"purpose":      "video_generation",
			"created_at":   job.CreatedAt.Unix(),
			"download_url": firstNonEmptyString(downloadURL, videoURL),
			"video_url":    videoURL,
		},
		"base_resp": gin.H{
			"status_code": 0,
			"status_msg":  "success",
		},
	})
}

// LTXVideoTasks exposes Lightricks LTX native video endpoints:
//   - POST /v1/text-to-video, /v2/text-to-video
//   - POST /v1/image-to-video, /v2/image-to-video
//   - GET  /v1/text-to-video/:task_id, /v2/text-to-video/:task_id, /v1/image-to-video/:task_id, /v2/image-to-video/:task_id
func (h *OpenAIGatewayHandler) LTXVideoTasks(c *gin.Context) {
	path := strings.ToLower(c.Request.URL.Path)
	h.runwayTasksWithProtocol(c, service.OfficialVideoRequestOptions{
		Protocol:       service.RunwayProtocolLTX,
		IsImageToVideo: strings.Contains(path, "/image-to-video"),
	})
}

// ArkSeedanceRunwayTasks exposes Volcengine Ark / Doubao Seedance native endpoints
// (/api/v3/contents/generations/tasks, /v3/..., /v1/..., /...) backed by RunwayVideoService.
func (h *OpenAIGatewayHandler) ArkSeedanceRunwayTasks(c *gin.Context) {
	h.runwayTasksWithProtocol(c, service.OfficialVideoRequestOptions{
		Protocol: service.RunwayProtocolArkSeedance,
	})
}

// GoogleVeoVideoTasks exposes Google Gemini/Veo Long-Running Operation (LRO) endpoints:
//   - POST /v1beta/models/{model}:predictLongRunning
//   - GET  /v1beta/operations/:operation_id
//   - GET  /v1beta/models/:model/operations/:operation_id
func (h *OpenAIGatewayHandler) GoogleVeoVideoTasks(c *gin.Context, routeModel string) {
	h.runwayTasksWithProtocol(c, service.OfficialVideoRequestOptions{
		Protocol:   service.RunwayProtocolGoogleVeo,
		RouteModel: routeModel,
	})
}

func (h *OpenAIGatewayHandler) runwayTasksWithProtocol(c *gin.Context, opts service.OfficialVideoRequestOptions) {
	c.Header("Cache-Control", "no-store")
	c.Header("CDN-Cache-Control", "no-store")

	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.Group == nil || (key.Group.Platform != service.PlatformRunway && key.Group.Platform != service.PlatformComposite) {
		h.writeOfficialVideoError(c, opts.Protocol, http.StatusForbidden, "permission_error", "Video generation requires a Runway or composite group")
		return
	}
	if h.runwayVideo == nil {
		h.writeOfficialVideoError(c, opts.Protocol, http.StatusServiceUnavailable, "runway_unavailable", "Video task service is unavailable")
		return
	}
	if c.Request.Method == http.MethodDelete {
		h.writeOfficialVideoError(c, opts.Protocol, http.StatusNotImplemented, "runway_unsupported", "Task cancellation is not available on this endpoint")
		return
	}

	var job *service.RunwayVideoJob
	var err error
	isCreate := c.Request.Method == http.MethodPost

	if c.Request.Method == http.MethodGet {
		taskID := extractOfficialVideoTaskID(c)
		if taskID == "" {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusBadRequest, "invalid_request_error", "task_id is required")
			return
		}
		job, err = h.runwayVideo.Find(c.Request.Context(), key, taskID)
	} else {
		if ct := strings.TrimSpace(c.GetHeader("Content-Type")); ct != "" {
			mediaType, _, parseErr := mime.ParseMediaType(ct)
			if parseErr != nil || mediaType != "application/json" {
				h.writeOfficialVideoError(c, opts.Protocol, http.StatusUnsupportedMediaType, "invalid_request_error", "Request Content-Type must be application/json")
				return
			}
		}
		const maxOfficialVideoBody int64 = 64 << 20
		rawBody, readErr := io.ReadAll(io.LimitReader(c.Request.Body, maxOfficialVideoBody+1))
		if readErr != nil || int64(len(rawBody)) > maxOfficialVideoBody {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusRequestEntityTooLarge, "invalid_request_error", "Video request exceeds 64 MiB")
			return
		}
		normalized, normErr := service.NormalizeOfficialVideoRequest(rawBody, opts)
		if normErr != nil {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusBadRequest, "invalid_request_error", normErr.Error())
			return
		}
		parsed, parseErr := service.ParseRunwayRequest(normalized.Body)
		if parseErr != nil {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusBadRequest, "invalid_request_error", parseErr.Error())
			return
		}
		if opts.IsImageToVideo && !parsed.HasAnyInputImage() {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusBadRequest, "invalid_request_error", "An input image is required for image-to-video")
			return
		}
		if err = h.billingCacheService.CheckBillingEligibility(c.Request.Context(), key.User, key, key.Group, nil, service.PlatformRunway); err != nil {
			response.ErrorFrom(c, err)
			return
		}
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusUnauthorized, "authentication_error", "User context not found")
			return
		}
		reqLog := requestLogger(c, "handler.openai_gateway.runway_official")
		if !service.GroupAllowsImageGeneration(key.Group) {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
			return
		}
		if estCost, ok := h.runwayVideo.EstimateVideoCost(c.Request.Context(), key, parsed); ok {
			c.Set(policyPenaltyBaseCostContextKey, estCost)
		}
		moderationBody := service.GrokMediaRequestInfo{Model: parsed.Model, Prompt: parsed.Prompt}.ModerationBody()
		decision := h.checkSecurityAudit(c, reqLog, key, subject, service.ContentModerationProtocolOpenAIImages, parsed.Model, moderationBody)
		if decision != nil && !decision.AllowNextStage {
			h.writeOfficialVideoError(c, opts.Protocol, securityAuditStatus(decision), securityAuditErrorCode(decision), securityAuditMessage(decision))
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
		idempotencyKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if idempotencyKey == "" {
			idempotencyKey = normalized.FallbackIdempotency
		}
		job, err = h.runwayVideo.Create(c.Request.Context(), key, normalized.Body, idempotencyKey)
	}

	if err != nil {
		if errors.Is(err, service.ErrNoAvailableAccounts) {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusServiceUnavailable, "runway_no_eligible_account", "No available video account")
			return
		}
		if errors.Is(err, service.ErrRunwayInsufficientCredits) {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusServiceUnavailable, "runway_insufficient_credits", err.Error())
			return
		}
		if errors.Is(err, service.ErrRunwayBusy) {
			h.writeOfficialVideoError(c, opts.Protocol, http.StatusTooManyRequests, "runway_busy", err.Error())
			return
		}
		if opts.Protocol == service.RunwayProtocolKling || opts.Protocol == service.RunwayProtocolMiniMax || opts.Protocol == service.RunwayProtocolDashScope || opts.Protocol == service.RunwayProtocolGoogleVeo {
			if errors.Is(err, service.ErrRunwayTaskNotFound) {
				h.writeOfficialVideoError(c, opts.Protocol, http.StatusNotFound, "not_found_error", "Video task not found")
				return
			}
		}
		response.ErrorFrom(c, err)
		return
	}

	c.JSON(http.StatusOK, formatOfficialVideoResponse(c, h.runwayVideo, job, opts.Protocol, isCreate))
}

func extractOfficialVideoTaskID(c *gin.Context) string {
	for _, raw := range []string{
		c.Param("task_id"),
		c.Param("request_id"),
		c.Param("operation_id"),
		c.Param("id"),
		c.Query("task_id"),
		c.Query("id"),
	} {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			// Google Veo callers may pass "operations/runway:..." or just "runway:..."
			trimmed = strings.TrimPrefix(trimmed, "/")
			if idx := strings.LastIndex(trimmed, "/operations/"); idx >= 0 {
				trimmed = trimmed[idx+len("/operations/"):]
			}
			trimmed = strings.TrimPrefix(trimmed, "operations/")
			if trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func resolveRunwayMediaURLs(c *gin.Context, svc *service.RunwayVideoService, job *service.RunwayVideoJob) (videoURL, downloadURL string) {
	if job == nil || !job.Settled || job.Status != "succeeded" || strings.TrimSpace(job.Task.VideoURL) == "" {
		return "", ""
	}
	if svc != nil {
		if signed := svc.SignMediaURL(job.ID, buildRunwayExternalBaseURL(c), service.RunwayMediaDefaultSignTTL); signed != "" {
			return signed, signed + "&download=1"
		}
	}
	return job.Task.VideoURL, job.Task.VideoURL
}

func normalizedPublicJobStatus(job *service.RunwayVideoJob) string {
	if job == nil {
		return "queued"
	}
	switch job.Status {
	case "preparing", "submitting", "queued":
		return "queued"
	case "succeeded":
		if !job.Settled {
			return "running"
		}
		return "succeeded"
	case "failed":
		return "failed"
	case "cancelled":
		return "cancelled"
	default:
		return "running"
	}
}

func formatOfficialVideoResponse(
	c *gin.Context,
	svc *service.RunwayVideoService,
	job *service.RunwayVideoJob,
	protocol service.RunwayOfficialProtocol,
	isCreate bool,
) map[string]any {
	status := normalizedPublicJobStatus(job)
	videoURL, downloadURL := resolveRunwayMediaURLs(c, svc, job)
	requestID := firstNonEmptyString(c.GetString("client_request_id"), job.ID)

	switch protocol {
	case service.RunwayProtocolDashScope:
		dsStatus := "PENDING"
		switch status {
		case "queued":
			dsStatus = "PENDING"
		case "running":
			dsStatus = "RUNNING"
		case "succeeded":
			dsStatus = "SUCCEEDED"
		case "failed":
			dsStatus = "FAILED"
		case "cancelled":
			dsStatus = "CANCELED"
		}
		output := map[string]any{
			"task_id":     job.ID,
			"task_status": dsStatus,
			"submit_time": job.CreatedAt.UTC().Format("2006-01-02 15:04:05.000"),
		}
		if status == "succeeded" && videoURL != "" {
			output["video_url"] = videoURL
			output["download_url"] = downloadURL
			output["content_url"] = "/v1/videos/" + url.PathEscape(job.ID) + "/content"
		}
		if job.Failure != "" {
			errCode := "TaskFailed"
			if job.SubmissionError != nil && job.SubmissionError.Code != "" {
				errCode = job.SubmissionError.Code
			}
			output["code"] = errCode
			output["message"] = job.Failure
		}
		resp := map[string]any{
			"request_id": requestID,
			"output":     output,
		}
		if status == "succeeded" {
			resp["usage"] = map[string]any{
				"video_duration": job.Duration,
				"video_count":    1,
			}
		}
		return resp

	case service.RunwayProtocolArkSeedance:
		resp := map[string]any{
			"id":         job.ID,
			"model":      job.Model,
			"status":     status,
			"created_at": job.CreatedAt.Unix(),
			"updated_at": job.LastPolledAt.Unix(),
			"resolution": job.Resolution,
			"duration":   job.Duration,
		}
		if job.LastPolledAt.IsZero() {
			resp["updated_at"] = job.CreatedAt.Unix()
		}
		if status == "succeeded" && videoURL != "" {
			resp["content"] = map[string]any{
				"video_url": videoURL,
			}
			resp["video_url"] = videoURL
			resp["download_url"] = downloadURL
			credits := max(0, service.RunwayCreditsForResolution(job.Model, job.Duration, job.Resolution))
			resp["usage"] = map[string]any{
				"completion_tokens": credits,
				"total_tokens":      credits,
			}
		}
		if job.Failure != "" {
			errCode := "TaskFailed"
			if job.SubmissionError != nil && job.SubmissionError.Code != "" {
				errCode = job.SubmissionError.Code
			}
			resp["error"] = map[string]any{
				"code":    errCode,
				"message": job.Failure,
			}
		}
		return resp

	case service.RunwayProtocolKling:
		klingStatus := "submitted"
		switch status {
		case "queued":
			klingStatus = "submitted"
		case "running":
			klingStatus = "processing"
		case "succeeded":
			klingStatus = "succeed"
		case "failed", "cancelled":
			klingStatus = "failed"
		}
		updatedAt := job.LastPolledAt
		if updatedAt.IsZero() {
			updatedAt = job.CreatedAt
		}
		data := map[string]any{
			"task_id":         job.ID,
			"task_status":     klingStatus,
			"task_status_msg": job.Failure,
			"created_at":      job.CreatedAt.UnixMilli(),
			"updated_at":      updatedAt.UnixMilli(),
		}
		if status == "succeeded" && videoURL != "" {
			data["task_result"] = map[string]any{
				"videos": []map[string]any{
					{
						"id":           job.ID,
						"url":          videoURL,
						"download_url": downloadURL,
						"duration":     strconv.Itoa(job.Duration),
					},
				},
			}
		}
		return map[string]any{
			"code":       0,
			"message":    "SUCCEED",
			"request_id": requestID,
			"data":       data,
		}

	case service.RunwayProtocolMiniMax:
		mmStatus := "Queueing"
		switch status {
		case "queued":
			mmStatus = "Queueing"
		case "running":
			mmStatus = "Processing"
		case "succeeded":
			mmStatus = "Success"
		case "failed", "cancelled":
			mmStatus = "Fail"
		}
		if isCreate {
			if status == "failed" || status == "cancelled" {
				return map[string]any{
					"task_id": job.ID,
					"status":  mmStatus,
					"base_resp": map[string]any{
						"status_code": 1000,
						"status_msg":  firstNonEmptyString(job.Failure, "video generation failed"),
					},
				}
			}
			return map[string]any{
				"task_id": job.ID,
				"base_resp": map[string]any{
					"status_code": 0,
					"status_msg":  "success",
				},
			}
		}
		resp := map[string]any{
			"task_id": job.ID,
			"status":  mmStatus,
			"base_resp": map[string]any{
				"status_code": 0,
				"status_msg":  "success",
			},
		}
		if status == "succeeded" && videoURL != "" {
			resp["file_id"] = job.ID
			resp["video_url"] = videoURL
			resp["download_url"] = downloadURL
			resp["content"] = map[string]any{
				"url": videoURL,
			}
		}
		if status == "failed" || status == "cancelled" {
			resp["base_resp"] = map[string]any{
				"status_code": 1000,
				"status_msg":  firstNonEmptyString(job.Failure, "video generation failed"),
			}
		}
		return resp

	case service.RunwayProtocolGoogleVeo:
		opName := "operations/" + job.ID
		resp := map[string]any{
			"name": opName,
			"done": status == "succeeded" || status == "failed" || status == "cancelled",
			"metadata": map[string]any{
				"model":      job.Model,
				"status":     status,
				"duration":   job.Duration,
				"resolution": job.Resolution,
			},
		}
		if status == "succeeded" && videoURL != "" {
			resp["response"] = map[string]any{
				"@type": "type.googleapis.com/google.ai.generativelanguage.v1beta.PredictLongRunningResponse",
				"generateVideoResponse": map[string]any{
					"generatedSamples": []map[string]any{
						{
							"video": map[string]any{
								"uri":          videoURL,
								"download_uri": downloadURL,
							},
						},
					},
				},
				"predictions": []map[string]any{
					{
						"mimeType": "video/mp4",
						"uri":      videoURL,
					},
				},
			}
		} else if status == "failed" || status == "cancelled" {
			resp["error"] = map[string]any{
				"code":    13,
				"message": firstNonEmptyString(job.Failure, "Veo video generation failed"),
			}
		}
		return resp

	case service.RunwayProtocolLTX:
		ltxStatus := "pending"
		switch status {
		case "queued":
			ltxStatus = "pending"
		case "running":
			ltxStatus = "processing"
		case "succeeded":
			ltxStatus = "completed"
		case "failed", "cancelled":
			ltxStatus = "failed"
		}
		resp := map[string]any{
			"id":         job.ID,
			"status":     ltxStatus,
			"model":      job.Model,
			"duration":   job.Duration,
			"resolution": job.Resolution,
			"created_at": job.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		}
		if status == "succeeded" && videoURL != "" {
			resp["video_url"] = videoURL
			resp["download_url"] = downloadURL
			resp["outputs"] = []map[string]any{
				{
					"url":          videoURL,
					"content_type": "video/mp4",
				},
			}
		}
		if job.Failure != "" {
			errType := "generation_error"
			if job.SubmissionError != nil && job.SubmissionError.Code != "" {
				errType = job.SubmissionError.Code
			}
			resp["error"] = map[string]any{
				"type":    errType,
				"message": job.Failure,
			}
		}
		return resp

	default:
		out := decorateRunwayPublicPayload(c, svc, job)
		if protocol == service.RunwayProtocolOpenAIVideos {
			out["request_id"] = job.ID
			if status == "succeeded" && videoURL != "" {
				out["video"] = map[string]any{
					"url":      videoURL,
					"duration": job.Duration,
				}
			}
		}
		return out
	}
}

func (h *OpenAIGatewayHandler) writeOfficialVideoError(c *gin.Context, protocol service.RunwayOfficialProtocol, status int, errType, message string) {
	switch protocol {
	case service.RunwayProtocolDashScope:
		c.JSON(status, gin.H{
			"code":       errType,
			"message":    message,
			"request_id": c.GetString("client_request_id"),
		})
	case service.RunwayProtocolKling:
		c.JSON(status, gin.H{
			"code":       status,
			"message":    message,
			"request_id": c.GetString("client_request_id"),
		})
	case service.RunwayProtocolMiniMax:
		c.JSON(status, gin.H{
			"base_resp": gin.H{
				"status_code": status,
				"status_msg":  message,
			},
		})
	case service.RunwayProtocolGoogleVeo:
		c.JSON(status, gin.H{
			"error": gin.H{
				"code":    status,
				"message": message,
				"status":  strings.ToUpper(errType),
			},
		})
	default:
		h.errorResponse(c, status, errType, message)
	}
}

// IsVeoPredictLongRunningRequest reports whether a /v1beta/models/*modelAction path
// targets Google Veo's predictLongRunning action and resolves to a Runway video model.
func IsVeoPredictLongRunningRequest(modelAction string) (model string, ok bool) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(modelAction), "/")
	idx := strings.LastIndex(trimmed, ":")
	if idx <= 0 {
		return "", false
	}
	modelName := strings.TrimSpace(trimmed[:idx])
	action := strings.TrimSpace(trimmed[idx+1:])
	if action != "predictLongRunning" {
		return "", false
	}
	if _, matched := service.LookupRunwayModelSpec(modelName); !matched {
		return "", false
	}
	return modelName, true
}
