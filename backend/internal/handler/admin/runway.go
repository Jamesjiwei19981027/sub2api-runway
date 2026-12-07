package admin

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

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
