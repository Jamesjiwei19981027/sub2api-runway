package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type runwayLoginRequest struct {
	Email            string `json:"email"`
	Username         string `json:"username"`
	Identifier       string `json:"identifier"`
	Password         string `json:"password" binding:"required"`
	ProxyID          *int64 `json:"proxy_id"`
	ExcludeAccountID *int64 `json:"exclude_account_id"`
}

type runwayInspectRequest struct {
	RawInput         string `json:"raw_input"`
	Token            string `json:"token"`
	ProxyID          *int64 `json:"proxy_id"`
	ExcludeAccountID *int64 `json:"exclude_account_id"`
}

type runwayAccountInspectRequest struct {
	ProxyID *int64 `json:"proxy_id"`
}

// runwayAccountInspectResponse never exposes access_token to the frontend.
type runwayAccountInspectResponse struct {
	ExpiresAt          *int64                        `json:"expires_at,omitempty"`
	UserID             string                        `json:"user_id,omitempty"`
	Email              string                        `json:"email,omitempty"`
	Username           string                        `json:"username,omitempty"`
	CurrentTeamID      string                        `json:"current_team_id,omitempty"`
	Teams              []service.RunwayWorkspaceInfo `json:"teams"`
	Warnings           []string                      `json:"warnings,omitempty"`
	UnsettledTaskCount int                           `json:"unsettled_task_count"`
	UpdatedAt          int64                         `json:"updated_at"`
	Metadata           map[string]any                `json:"metadata,omitempty"`
}

func (h *AccountHandler) resolveRunwayProxyURL(ctx context.Context, proxyID *int64) (string, error) {
	if proxyID == nil || *proxyID <= 0 || h.adminService == nil {
		return "", nil
	}
	proxy, err := h.adminService.GetProxy(ctx, *proxyID)
	if err != nil {
		return "", err
	}
	if proxy == nil {
		return "", nil
	}
	return proxy.URL(), nil
}

func (h *AccountHandler) annotateBoundRunwayWorkspaces(ctx context.Context, result *service.RunwayLoginResult, excludeAccountID int64) {
	if result == nil || len(result.Teams) == 0 || h.adminService == nil {
		return
	}
	existingAccounts, err := h.adminService.ListAccountsForSchedulerScoreFilter(ctx, service.PlatformRunway, "", "", "", 0, "")
	if err != nil || len(existingAccounts) == 0 {
		return
	}
	type boundInfo struct {
		id   int64
		name string
	}
	boundByTeam := make(map[string]boundInfo, len(existingAccounts))
	for i := range existingAccounts {
		acc := existingAccounts[i]
		if excludeAccountID > 0 && acc.ID == excludeAccountID {
			continue
		}
		if teamID := service.RunwayWorkspaceIDFromCredentials(acc.Credentials); teamID != "" {
			boundByTeam[teamID] = boundInfo{id: acc.ID, name: acc.Name}
		}
	}
	for i := range result.Teams {
		if info, ok := boundByTeam[result.Teams[i].ID]; ok {
			result.Teams[i].BoundAccountID = info.id
			result.Teams[i].BoundAccountName = info.name
		}
	}
}

func writeRunwayAuthError(c *gin.Context, err error, fallback string) {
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
	response.Error(c, http.StatusBadGateway, fallback)
}

func buildRunwayMetadataMap(result *service.RunwayLoginResult, teamID string, updatedAt int64) map[string]any {
	if result == nil {
		return nil
	}
	meta := map[string]any{
		"updated_at": updatedAt,
	}
	if result.UserID != "" {
		meta["user_id"] = result.UserID
	}
	if result.Email != "" {
		meta["email"] = result.Email
	}
	if result.Username != "" {
		meta["username"] = result.Username
	}
	var selected *service.RunwayWorkspaceInfo
	trimmedTeamID := strings.TrimSpace(teamID)
	for i := range result.Teams {
		if result.Teams[i].ID == trimmedTeamID {
			selected = &result.Teams[i]
			break
		}
	}
	// Only fall back to Teams[0] when no explicit teamID was requested; never overwrite
	// a bound workspace's metadata with another workspace's plan/credits.
	if selected == nil && trimmedTeamID == "" && len(result.Teams) > 0 {
		selected = &result.Teams[0]
	}
	if selected != nil {
		meta["team_id"] = selected.ID
		if selected.TeamName != "" {
			meta["team_name"] = selected.TeamName
		}
		if selected.CurrentPlan != "" {
			meta["current_plan"] = selected.CurrentPlan
		}
		if selected.PlanExpiration != "" {
			meta["plan_expiration"] = selected.PlanExpiration
		}
		if selected.CreditsRemaining != nil {
			meta["credits_remaining"] = *selected.CreditsRemaining
		}
		if selected.CreditsPermitted != nil {
			meta["credits_permitted"] = *selected.CreditsPermitted
		}
	} else if trimmedTeamID != "" {
		meta["team_id"] = trimmedTeamID
	}
	return meta
}

// validateRunwayUpdateSafety prevents mutating a Runway account's workspace or
// switching it to a different Runway user while unsettled video tasks exist.
func (h *AccountHandler) validateRunwayUpdateSafety(ctx context.Context, accountID int64, incomingCreds map[string]any) error {
	if len(incomingCreds) == 0 || h.adminService == nil || h.RunwayVideos == nil {
		return nil
	}
	existing, err := h.adminService.GetAccount(ctx, accountID)
	if err != nil || existing == nil || existing.Platform != service.PlatformRunway {
		return nil
	}
	merged := service.MergePreservingSensitiveCreds(existing.Credentials, incomingCreds)
	oldTeamID := service.RunwayWorkspaceIDFromCredentials(existing.Credentials)
	newTeamID := service.RunwayWorkspaceIDFromCredentials(merged)

	workspaceChanged := oldTeamID != "" && newTeamID != "" && oldTeamID != newTeamID

	userChanged := false
	if rawNewToken, ok := incomingCreds["access_token"].(string); ok && strings.TrimSpace(rawNewToken) != "" {
		oldUserID, _, _ := service.ParseRunwayJWTClaims(existing.GetCredential("access_token"))
		newUserID, _, _ := service.ParseRunwayJWTClaims(rawNewToken)
		if oldUserID != "" && newUserID != "" && oldUserID != newUserID {
			userChanged = true
		}
	}

	if !workspaceChanged && !userChanged {
		return nil
	}
	unsettled, err := h.RunwayVideos.CountUnsettledTasks(ctx, accountID)
	if err != nil {
		return err
	}
	if unsettled > 0 {
		return infraerrors.Conflict(
			"RUNWAY_UNSETTLED_TASKS_LOCK",
			fmt.Sprintf("Cannot change Runway Workspace ID or switch Runway user while %d video task(s) are still unsettled; wait for settlement or reconcile tasks first", unsettled),
		)
	}
	return nil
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

	proxyURL, err := h.resolveRunwayProxyURL(c.Request.Context(), req.ProxyID)
	if err != nil {
		response.BadRequest(c, "Invalid proxy_id")
		return
	}

	var result *service.RunwayLoginResult
	if h.RunwayVideos != nil {
		result, err = h.RunwayVideos.Login(c.Request.Context(), proxyURL, identifier, req.Password)
	} else {
		result, err = service.LoginRunwayWeb(c.Request.Context(), nil, proxyURL, identifier, req.Password)
	}
	if err != nil {
		writeRunwayAuthError(c, err, "Runway login failed")
		return
	}

	var excludeID int64
	if req.ExcludeAccountID != nil && *req.ExcludeAccountID > 0 {
		excludeID = *req.ExcludeAccountID
	}
	h.annotateBoundRunwayWorkspaces(c.Request.Context(), result, excludeID)
	response.Success(c, result)
}

// RunwayInspect extracts a Runway JWT from raw input (plain JWT, Bearer header,
// Copy as cURL, or JSON) and fetches available workspaces, plans and credits.
// POST /api/v1/admin/runway/inspect
func (h *AccountHandler) RunwayInspect(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req runwayInspectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Please provide a Runway Access Token or Copy as cURL snippet")
		return
	}
	rawInput := strings.TrimSpace(req.RawInput)
	if rawInput == "" {
		rawInput = strings.TrimSpace(req.Token)
	}
	if rawInput == "" {
		response.BadRequest(c, "Please provide a Runway Access Token or Copy as cURL snippet")
		return
	}

	proxyURL, err := h.resolveRunwayProxyURL(c.Request.Context(), req.ProxyID)
	if err != nil {
		response.BadRequest(c, "Invalid proxy_id")
		return
	}

	var result *service.RunwayLoginResult
	if h.RunwayVideos != nil {
		result, err = h.RunwayVideos.InspectToken(c.Request.Context(), proxyURL, rawInput)
	} else {
		result, err = service.InspectRunwayWebToken(c.Request.Context(), nil, proxyURL, rawInput)
	}
	if err != nil {
		writeRunwayAuthError(c, err, "Runway session verification failed")
		return
	}

	var excludeID int64
	if req.ExcludeAccountID != nil && *req.ExcludeAccountID > 0 {
		excludeID = *req.ExcludeAccountID
	}
	h.annotateBoundRunwayWorkspaces(c.Request.Context(), result, excludeID)
	response.Success(c, result)
}

// InspectAccountRunway probes live workspaces, plan and credits for an existing
// Runway account using its stored token (without returning the token), and
// persists the refreshed metadata into Account.Extra.
// POST /api/v1/admin/accounts/:id/runway/inspect
func (h *AccountHandler) InspectAccountRunway(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	if h.adminService == nil {
		response.InternalError(c, "Account service unavailable")
		return
	}

	var req runwayAccountInspectRequest
	if c.Request.ContentLength > 0 {
		_ = c.ShouldBindJSON(&req)
	}

	account, err := h.adminService.GetAccount(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if account.Platform != service.PlatformRunway {
		response.BadRequest(c, "Account is not a Runway account")
		return
	}
	storedToken := strings.TrimSpace(account.GetCredential("access_token"))
	if storedToken == "" {
		response.BadRequest(c, "Runway account is missing access_token")
		return
	}

	proxyID := account.ProxyID
	if req.ProxyID != nil {
		if *req.ProxyID > 0 {
			proxyID = req.ProxyID
		} else {
			proxyID = nil
		}
	}
	proxyURL, err := h.resolveRunwayProxyURL(c.Request.Context(), proxyID)
	if err != nil {
		response.BadRequest(c, "Invalid proxy_id")
		return
	}

	currentTeamID := service.RunwayWorkspaceIDFromCredentials(account.Credentials)
	var result *service.RunwayLoginResult
	if h.RunwayVideos != nil {
		result, err = h.RunwayVideos.InspectTokenForWorkspace(c.Request.Context(), proxyURL, storedToken, currentTeamID)
	} else {
		result, err = service.InspectRunwayWebTokenForWorkspace(c.Request.Context(), nil, proxyURL, storedToken, currentTeamID)
	}
	if err != nil {
		writeRunwayAuthError(c, err, "Failed to refresh Runway workspace and credits")
		return
	}

	h.annotateBoundRunwayWorkspaces(c.Request.Context(), result, accountID)
	updatedAt := time.Now().Unix()
	meta := buildRunwayMetadataMap(result, currentTeamID, updatedAt)

	unsettledCount := 0
	if h.RunwayVideos != nil {
		if n, countErr := h.RunwayVideos.CountUnsettledTasks(c.Request.Context(), accountID); countErr == nil {
			unsettledCount = n
		}
	}

	// Persist refreshed non-sensitive metadata (and synced expires_at) onto the account.
	nextExtra := make(map[string]any, len(account.Extra)+1)
	for k, v := range account.Extra {
		nextExtra[k] = v
	}
	nextExtra[service.RunwayMetadataExtraKey] = meta

	updateInput := &service.UpdateAccountInput{Extra: nextExtra}
	if result.ExpiresAt != nil && *result.ExpiresAt > 0 {
		nextCreds := make(map[string]any, len(account.Credentials)+1)
		for k, v := range account.Credentials {
			nextCreds[k] = v
		}
		nextCreds["expires_at"] = *result.ExpiresAt
		updateInput.Credentials = nextCreds
	}
	if _, saveErr := h.adminService.UpdateAccount(c.Request.Context(), accountID, updateInput); saveErr != nil {
		slog.Warn("runway_account_inspect_persist_failed", "account_id", accountID, "error", saveErr)
		result.Warnings = append(result.Warnings, "Live Runway credits were fetched, but saving the snapshot to the database failed")
	} else if h.runwayAutoPricing != nil {
		h.runwayAutoPricing.InvalidateAll()
	}

	response.Success(c, &runwayAccountInspectResponse{
		ExpiresAt:          result.ExpiresAt,
		UserID:             result.UserID,
		Email:              result.Email,
		Username:           result.Username,
		CurrentTeamID:      currentTeamID,
		Teams:              result.Teams,
		Warnings:           result.Warnings,
		UnsettledTaskCount: unsettledCount,
		UpdatedAt:          updatedAt,
		Metadata:           meta,
	})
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
