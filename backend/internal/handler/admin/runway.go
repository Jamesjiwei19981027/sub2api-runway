package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type runwayLoginRequest struct {
	Email      string `json:"email"`
	Username   string `json:"username"`
	Identifier string `json:"identifier"`
	Password   string `json:"password" binding:"required"`
	ProxyID    *int64 `json:"proxy_id"`
}

// RunwayLogin signs in to Runway using email/username + password and returns
// the website JWT access token and available workspaces. The password is only
// forwarded in memory and is never persisted or logged.
// POST /api/v1/admin/runway/login
func (h *AccountHandler) RunwayLogin(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req runwayLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Email/username and password are required")
		return
	}
	identifier := strings.TrimSpace(req.Identifier)
	if identifier == "" {
		identifier = strings.TrimSpace(req.Email)
	}
	if identifier == "" {
		identifier = strings.TrimSpace(req.Username)
	}
	if identifier == "" || strings.TrimSpace(req.Password) == "" {
		response.BadRequest(c, "Email/username and password are required")
		return
	}

	proxyURL := ""
	if req.ProxyID != nil && *req.ProxyID > 0 && h.adminService != nil {
		proxy, err := h.adminService.GetProxy(c.Request.Context(), *req.ProxyID)
		if err != nil {
			response.BadRequest(c, "Invalid proxy_id")
			return
		}
		if proxy != nil {
			proxyURL = proxy.URL()
		}
	}

	var (
		result *service.RunwayLoginResult
		err    error
	)
	if h.RunwayVideos != nil {
		result, err = h.RunwayVideos.Login(c.Request.Context(), proxyURL, identifier, req.Password)
	} else {
		result, err = service.LoginRunwayWeb(c.Request.Context(), nil, proxyURL, identifier, req.Password)
	}
	if err != nil {
		var loginErr *service.RunwayLoginError
		if errors.As(err, &loginErr) {
			status := loginErr.Status
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				response.Error(c, http.StatusBadRequest, loginErr.Error())
				return
			}
			if status == http.StatusTooManyRequests {
				response.Error(c, http.StatusTooManyRequests, loginErr.Error())
				return
			}
			if status >= 400 && status < 500 {
				response.BadRequest(c, loginErr.Error())
				return
			}
			response.Error(c, http.StatusBadGateway, loginErr.Error())
			return
		}
		response.Error(c, http.StatusBadGateway, "Runway login failed")
		return
	}

	response.Success(c, result)
}

func (h *AccountHandler) ListRunwayTasks(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	if h.RunwayVideos == nil {
		response.InternalError(c, "Runway task service unavailable")
		return
	}
	tasks, err := h.RunwayVideos.ListAccount(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, tasks)
}

func (h *AccountHandler) ReconcileRunwayTask(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	var req struct {
		Action            string `json:"action" binding:"required,oneof=attach release"`
		UpstreamID        string `json:"upstream_id"`
		ConfirmNotCreated bool   `json:"confirm_not_created"`
	}
	if err = c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid reconciliation request")
		return
	}
	if req.Action == "release" && !req.ConfirmNotCreated {
		response.BadRequest(c, "Confirm with the upstream that no task was created before releasing the hold")
		return
	}
	if h.RunwayVideos == nil {
		response.InternalError(c, "Runway task service unavailable")
		return
	}
	job, err := h.RunwayVideos.Reconcile(c.Request.Context(), accountID, c.Param("task_id"), req.Action, req.UpstreamID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"code": 0, "data": job.Public()})
}
