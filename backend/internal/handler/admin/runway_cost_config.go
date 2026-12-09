package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

type updateRunwayCostConfigRequest struct {
	DefaultAccountCostUSD *float64 `json:"default_account_cost_usd" binding:"required"`
	DefaultTotalCredits   *int     `json:"default_total_credits" binding:"required"`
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
	response.Success(c, cfg)
}
