package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type updateGroupRunwayPricingRequest struct {
	service.RunwayPricingRule
	// ClearModelOverrides strips all Runway entries from groups.video_model_prices
	// (preserving non-Runway entries such as Grok video models) so legacy 100+ static
	// tables can switch cleanly to automatic cost pricing in one click.
	ClearModelOverrides bool `json:"clear_model_overrides,omitempty"`
}

// SetRunwayAutoPricingService wires the zero-multiplier Runway auto-cost pricing service into GroupHandler.
func (h *GroupHandler) SetRunwayAutoPricingService(svc *service.RunwayAutoPricingService) {
	if h == nil {
		return
	}
	h.runwayAutoPricing = svc
}

// ListRunwayPricingSummaries returns live zero-multiplier auto-cost summaries for all
// Runway and Composite groups so the admin groups table can display real-time rates & margins.
//
// GET /api/v1/admin/groups/runway-pricing/summary
func (h *GroupHandler) ListRunwayPricingSummaries(c *gin.Context) {
	if h.runwayAutoPricing == nil {
		response.Success(c, map[int64]service.RunwayGroupPricingSnapshot{})
		return
	}
	groups, err := h.adminService.GetAllGroups(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	summaries := h.runwayAutoPricing.ListGroupPricingSummaries(c.Request.Context(), groups)
	response.Success(c, summaries)
}

// GetRunwayPricing returns full admin diagnostics, active Runway account cost samples,
// and the read-only 41-model live price preview for one group.
//
// GET /api/v1/admin/groups/:id/runway-pricing
func (h *GroupHandler) GetRunwayPricing(c *gin.Context) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	group, err := h.adminService.GetGroup(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	svc := h.runwayAutoPricing
	if svc == nil {
		svc = service.NewRunwayAutoPricingService(nil, nil, nil)
	}
	detail := svc.GetGroupPricingDetail(c.Request.Context(), group)
	response.Success(c, detail)
}

// UpdateRunwayPricing saves a group's simplified Runway auto-cost pricing rule and
// optionally clears legacy static Runway entries in groups.video_model_prices.
//
// PUT /api/v1/admin/groups/:id/runway-pricing
func (h *GroupHandler) UpdateRunwayPricing(c *gin.Context) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	var req updateGroupRunwayPricingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	group, err := h.adminService.GetGroup(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if h.runwayAutoPricing == nil {
		response.InternalError(c, "Runway auto-pricing service unavailable")
		return
	}
	if err := h.runwayAutoPricing.SaveGroupPricingRule(c.Request.Context(), groupID, req.RunwayPricingRule); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if req.ClearModelOverrides {
		stripped := service.StripRunwayOverrides(group.VideoModelPrices)
		indep := false
		mult := 1.0
		updated, updErr := h.adminService.UpdateGroup(c.Request.Context(), groupID, &service.UpdateGroupInput{
			VideoModelPrices:     stripped,
			VideoRateIndependent: &indep,
			VideoRateMultiplier:  &mult,
		})
		if updErr != nil {
			response.ErrorFrom(c, updErr)
			return
		}
		group = updated
	}
	h.runwayAutoPricing.InvalidateGroup(groupID)
	detail := h.runwayAutoPricing.GetGroupPricingDetail(c.Request.Context(), group)
	response.Success(c, detail)
}
