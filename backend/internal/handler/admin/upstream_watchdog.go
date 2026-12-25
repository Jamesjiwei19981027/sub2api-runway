package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// EmailService exposes the underlying EmailService for internal route wiring (e.g. upstream watchdog).
func (h *SettingHandler) EmailService() *service.EmailService {
	if h == nil {
		return nil
	}
	return h.emailService
}

// AdminService exposes the underlying AdminService for internal route wiring (e.g. upstream watchdog).
func (h *AccountHandler) AdminService() service.AdminService {
	if h == nil {
		return nil
	}
	return h.adminService
}

// UpstreamWatchdogHandler serves admin endpoints for active upstream probes & <85% email alerting.
type UpstreamWatchdogHandler struct {
	watchdog *service.UpstreamWatchdogService
}

func NewUpstreamWatchdogHandler(watchdog *service.UpstreamWatchdogService) *UpstreamWatchdogHandler {
	return &UpstreamWatchdogHandler{watchdog: watchdog}
}

// GetStatus returns live upstream probes, traffic health channels, watchdog config, and alert history.
// GET /api/v1/admin/upstream-watchdog/status
func (h *UpstreamWatchdogHandler) GetStatus(c *gin.Context) {
	if h == nil || h.watchdog == nil {
		response.Error(c, 503, "upstream watchdog service unavailable")
		return
	}
	status, err := h.watchdog.GetStatus(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

// GetConfig returns the current upstream watchdog configuration.
// GET /api/v1/admin/upstream-watchdog/config
func (h *UpstreamWatchdogHandler) GetConfig(c *gin.Context) {
	if h == nil || h.watchdog == nil {
		response.Error(c, 503, "upstream watchdog service unavailable")
		return
	}
	response.Success(c, h.watchdog.GetConfig(c.Request.Context()))
}

// UpdateConfig validates and saves the upstream watchdog configuration.
// PUT /api/v1/admin/upstream-watchdog/config
func (h *UpstreamWatchdogHandler) UpdateConfig(c *gin.Context) {
	if h == nil || h.watchdog == nil {
		response.Error(c, 503, "upstream watchdog service unavailable")
		return
	}
	var req service.UpstreamWatchdogConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid watchdog configuration: "+err.Error())
		return
	}
	updated, err := h.watchdog.UpdateConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

type updateAccountWatchdogEmailRequest struct {
	Enabled *bool `json:"enabled"`
}

// UpdateAccountEmailNotifications controls only this account's active probe alert/recovery emails.
// PUT /api/v1/admin/upstream-watchdog/accounts/:id/email-notifications
func (h *UpstreamWatchdogHandler) UpdateAccountEmailNotifications(c *gin.Context) {
	if h == nil || h.watchdog == nil {
		response.Error(c, 503, "upstream watchdog service unavailable")
		return
	}
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "invalid upstream account ID")
		return
	}
	var req updateAccountWatchdogEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		response.BadRequest(c, "enabled is required")
		return
	}
	updated, err := h.watchdog.SetAccountEmailNotificationsEnabled(c.Request.Context(), accountID, *req.Enabled)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

type triggerUpstreamProbeRequest struct {
	AccountID int64 `json:"account_id"`
}

// TriggerProbe executes an on-demand upstream probe (single account or all active accounts) and returns fresh status.
// POST /api/v1/admin/upstream-watchdog/probe
func (h *UpstreamWatchdogHandler) TriggerProbe(c *gin.Context) {
	if h == nil || h.watchdog == nil {
		response.Error(c, 503, "upstream watchdog service unavailable")
		return
	}
	var req triggerUpstreamProbeRequest
	_ = c.ShouldBindJSON(&req)
	if _, err := h.watchdog.ProbeAccounts(c.Request.Context(), req.AccountID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	status, err := h.watchdog.EvaluateOnce(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

// TriggerCheck immediately evaluates current traffic & probe success rates against the threshold.
// POST /api/v1/admin/upstream-watchdog/check
func (h *UpstreamWatchdogHandler) TriggerCheck(c *gin.Context) {
	if h == nil || h.watchdog == nil {
		response.Error(c, 503, "upstream watchdog service unavailable")
		return
	}
	status, err := h.watchdog.EvaluateOnce(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

type sendWatchdogTestEmailRequest struct {
	Email string `json:"email"`
}

// SendTestEmail dispatches a sample watchdog alert email to verify SMTP delivery.
// POST /api/v1/admin/upstream-watchdog/test-email
func (h *UpstreamWatchdogHandler) SendTestEmail(c *gin.Context) {
	if h == nil || h.watchdog == nil {
		response.Error(c, 503, "upstream watchdog service unavailable")
		return
	}
	var req sendWatchdogTestEmailRequest
	_ = c.ShouldBindJSON(&req)
	evt, err := h.watchdog.SendTestAlertEmail(c.Request.Context(), req.Email)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, evt)
}
