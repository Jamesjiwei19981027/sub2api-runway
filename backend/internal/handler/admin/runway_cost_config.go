package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type updateRunwayCostConfigRequest struct {
	DefaultAccountCostUSD *float64 `json:"default_account_cost_usd" binding:"required"`
	DefaultTotalCredits   *int     `json:"default_total_credits" binding:"required"`
}

type updateRunwayPricingConfigRequest struct {
	service.RunwayPricingRule
	DefaultAccountCostUSD *float64 `json:"default_account_cost_usd,omitempty"`
	DefaultTotalCredits   *int     `json:"default_total_credits,omitempty"`
}

// GetRunwayCostConfig returns the global fallback acquisition cost configuration
// for Runway own-account video generation billing.
//
// GET /api/v1/admin/runway/cost-config
func (h *SettingHandler) GetRunwayCostConfig(c *gin.Context) {
	cfg := h.settingService.GetRunwayGlobalCostConfig(c.Request.Context())
	response.Success(c, cfg)
}

// UpdateRunwayCostConfig updates the global fallback acquisition cost configuration
// for Runway own-account video generation billing.
//
// PUT /api/v1/admin/runway/cost-config
func (h *SettingHandler) UpdateRunwayCostConfig(c *gin.Context) {
	var req updateRunwayCostConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.DefaultAccountCostUSD == nil || req.DefaultTotalCredits == nil {
		response.BadRequest(c, "Invalid request: default_account_cost_usd and default_total_credits are required")
		return
	}
	cfg, err := h.settingService.UpdateRunwayGlobalCostConfig(
		c.Request.Context(),
		*req.DefaultAccountCostUSD,
		*req.DefaultTotalCredits,
	)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if h.runwayAutoPricing != nil {
		h.runwayAutoPricing.InvalidateAll()
	}
	response.Success(c, cfg)
}

// GetRunwayPricingConfig returns the global default Runway auto-cost pricing policy,
// default acquisition cost basis, and live sample model prices.
//
// GET /api/v1/admin/runway/pricing-config
func (h *SettingHandler) GetRunwayPricingConfig(c *gin.Context) {
	svc := h.runwayAutoPricing
	if svc == nil {
		svc = service.NewRunwayAutoPricingService(h.settingService, nil, nil)
	}
	summary := svc.GetGlobalPricingSummary(c.Request.Context())
	response.Success(c, summary)
}

// UpdateRunwayPricingConfig updates the global default Runway auto-cost pricing policy
// (and optionally updates the global acquisition cost basis in the same request).
//
// PUT /api/v1/admin/runway/pricing-config
func (h *SettingHandler) UpdateRunwayPricingConfig(c *gin.Context) {
	var req updateRunwayPricingConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	svc := h.runwayAutoPricing
	if svc == nil {
		svc = service.NewRunwayAutoPricingService(h.settingService, nil, nil)
	}
	summary, err := svc.UpdateGlobalPricingRule(
		c.Request.Context(),
		req.RunwayPricingRule,
		req.DefaultAccountCostUSD,
		req.DefaultTotalCredits,
	)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, summary)
}
