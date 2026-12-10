package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// UpstreamMonitorSyncHandler manages upstream V4 channel monitor sync settings and manual sync triggers.
type UpstreamMonitorSyncHandler struct {
	syncService *service.UpstreamMonitorSyncService
}

func NewUpstreamMonitorSyncHandler(syncService *service.UpstreamMonitorSyncService) *UpstreamMonitorSyncHandler {
	return &UpstreamMonitorSyncHandler{syncService: syncService}
}

func (h *UpstreamMonitorSyncHandler) GetConfig(c *gin.Context) {
	if h == nil || h.syncService == nil {
		response.Success(c, service.DefaultUpstreamMonitorSyncConfig().ToView())
		return
	}
	response.Success(c, h.syncService.GetConfigView(c.Request.Context()))
}

func (h *UpstreamMonitorSyncHandler) UpdateConfig(c *gin.Context) {
	if h == nil || h.syncService == nil {
		response.Error(c, 503, "upstream monitor sync service is unavailable")
		return
	}
	var input service.UpstreamMonitorSyncConfigInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "invalid upstream monitor sync config payload")
		return
	}
	updated, err := h.syncService.UpdateConfig(c.Request.Context(), input)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

func (h *UpstreamMonitorSyncHandler) GetStatus(c *gin.Context) {
	if h == nil || h.syncService == nil {
		response.Success(c, service.UpstreamMonitorSyncStatus{
			SyncScheduleSummary: service.FormatSyncScheduleSummary(
				service.DefaultUpstreamMonitorSyncIntervalMin,
				service.DefaultUpstreamMonitorSyncOffsetMin,
			),
		})
		return
	}
	response.Success(c, h.syncService.GetStatus(c.Request.Context()))
}

func (h *UpstreamMonitorSyncHandler) TriggerSync(c *gin.Context) {
	if h == nil || h.syncService == nil {
		response.Error(c, 503, "upstream monitor sync service is unavailable")
		return
	}
	status, err := h.syncService.SyncNow(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}
