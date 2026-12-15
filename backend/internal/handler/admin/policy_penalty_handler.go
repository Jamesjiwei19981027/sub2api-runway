package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *ContentModerationHandler) policyPenaltyService() *service.PolicyPenaltyService {
	if h != nil && h.service != nil {
		return h.service.PolicyPenalty()
	}
	return service.DefaultPolicyPenaltyService()
}

// GetPolicyPenaltyConfig returns the tiered anti-jailbreak / NSFW penalty configuration.
// GET /api/v1/admin/risk-control/penalty/config
func (h *ContentModerationHandler) GetPolicyPenaltyConfig(c *gin.Context) {
	svc := h.policyPenaltyService()
	if svc == nil {
		response.Success(c, service.DefaultPolicyPenaltyConfig())
		return
	}
	response.Success(c, svc.GetConfig(c.Request.Context()))
}

// UpdatePolicyPenaltyConfig updates the tiered penalty configuration.
// PUT /api/v1/admin/risk-control/penalty/config
func (h *ContentModerationHandler) UpdatePolicyPenaltyConfig(c *gin.Context) {
	svc := h.policyPenaltyService()
	if svc == nil {
		response.Error(c, 503, "Policy penalty service is unavailable")
		return
	}
	var req service.PolicyPenaltyConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := service.ValidatePolicyPenaltyConfig(req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	updated, err := svc.UpdateConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// ListPolicyPenaltyUsers returns paginated users with policy violation counts & penalty totals.
// GET /api/v1/admin/risk-control/penalty/users
func (h *ContentModerationHandler) ListPolicyPenaltyUsers(c *gin.Context) {
	svc := h.policyPenaltyService()
	if svc == nil {
		response.Paginated(c, []service.PolicyPenaltyUserState{}, 0, 1, 20)
		return
	}
	page, _ := strconv.Atoi(strings.TrimSpace(c.DefaultQuery("page", "1")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(c.DefaultQuery("page_size", "20")))
	search := strings.TrimSpace(c.Query("search"))
	items, total, err := svc.ListUserStates(c.Request.Context(), page, pageSize, search)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	response.Paginated(c, items, total, page, pageSize)
}

// ResetPolicyPenaltyUser clears a user's accumulated violation count.
// POST /api/v1/admin/risk-control/penalty/users/:id/reset
func (h *ContentModerationHandler) ResetPolicyPenaltyUser(c *gin.Context) {
	svc := h.policyPenaltyService()
	if svc == nil {
		response.Error(c, 503, "Policy penalty service is unavailable")
		return
	}
	userID, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "Invalid user id")
		return
	}
	if err := svc.ResetUserViolations(c.Request.Context(), userID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"reset": true, "user_id": userID})
}

// ListPolicyPenaltyEvents returns paginated audit records of penalty deductions.
// GET /api/v1/admin/risk-control/penalty/events
func (h *ContentModerationHandler) ListPolicyPenaltyEvents(c *gin.Context) {
	svc := h.policyPenaltyService()
	if svc == nil {
		response.Paginated(c, []service.PolicyPenaltyEvent{}, 0, 1, 20)
		return
	}
	page, _ := strconv.Atoi(strings.TrimSpace(c.DefaultQuery("page", "1")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(c.DefaultQuery("page_size", "20")))
	var userIDPtr *int64
	if rawUID := strings.TrimSpace(c.Query("user_id")); rawUID != "" {
		if parsed, err := strconv.ParseInt(rawUID, 10, 64); err == nil && parsed > 0 {
			userIDPtr = &parsed
		}
	}
	items, total, err := svc.ListEvents(c.Request.Context(), page, pageSize, userIDPtr)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	response.Paginated(c, items, total, page, pageSize)
}

// PublishPolicyPenaltyAnnouncement creates or updates the active site-wide compliance announcement.
// POST /api/v1/admin/risk-control/penalty/publish-announcement
func (h *ContentModerationHandler) PublishPolicyPenaltyAnnouncement(c *gin.Context) {
	svc := h.policyPenaltyService()
	if svc == nil {
		response.Error(c, 503, "Policy penalty service is unavailable")
		return
	}
	var actorID *int64
	if subject, ok := middleware2.GetAuthSubjectFromContext(c); ok && subject.UserID > 0 {
		uid := subject.UserID
		actorID = &uid
	}
	announcement, err := svc.PublishOrUpdateComplianceAnnouncement(c.Request.Context(), actorID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, announcement)
}
