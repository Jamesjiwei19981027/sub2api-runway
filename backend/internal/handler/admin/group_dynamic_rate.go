package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type updateGroupDynamicRateRequest struct {
	service.GroupDynamicRateConfig
	ApplyNow *bool `json:"apply_now"`
}

// SetGroupDynamicRateService wires the dynamic cost-following rate engine into GroupHandler.
func (h *GroupHandler) SetGroupDynamicRateService(svc *service.GroupDynamicRateService) {
	if h == nil {
		return
	}
	h.dynamicRateService = svc
}

// ListDynamicRates returns all configured group dynamic rate policies and live states.
// GET /api/v1/admin/groups/dynamic-rates
func (h *GroupHandler) ListDynamicRates(c *gin.Context) {
	if h.dynamicRateService == nil {
		response.ErrorFrom(c, service.ErrGroupDynamicRateUnavailable)
		return
	}
	entries, err := h.dynamicRateService.ListEntries(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, entries)
}

// GetDynamicRate returns the dynamic rate policy, runtime state, and live upstream preview for one group.
// GET /api/v1/admin/groups/:id/dynamic-rate
func (h *GroupHandler) GetDynamicRate(c *gin.Context) {
	if h.dynamicRateService == nil {
		response.ErrorFrom(c, service.ErrGroupDynamicRateUnavailable)
		return
	}
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	detail, err := h.dynamicRateService.GetGroupDetail(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, detail)
}

// UpdateDynamicRate saves and validates a group's transparent dynamic cost-follow policy.
// PUT /api/v1/admin/groups/:id/dynamic-rate
func (h *GroupHandler) UpdateDynamicRate(c *gin.Context) {
	if h.dynamicRateService == nil {
		response.ErrorFrom(c, service.ErrGroupDynamicRateUnavailable)
		return
	}
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	var req updateGroupDynamicRateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	applyNow := true
	if req.ApplyNow != nil {
		applyNow = *req.ApplyNow
	}
	detail, err := h.dynamicRateService.SaveGroupConfig(c.Request.Context(), groupID, req.GroupDynamicRateConfig, applyNow)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, detail)
}

// SyncDynamicRateNow forces an immediate recalculation and public rate sync for one group.
// POST /api/v1/admin/groups/:id/dynamic-rate/sync
func (h *GroupHandler) SyncDynamicRateNow(c *gin.Context) {
	if h.dynamicRateService == nil {
		response.ErrorFrom(c, service.ErrGroupDynamicRateUnavailable)
		return
	}
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	detail, err := h.dynamicRateService.SyncGroupNow(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, detail)
}
