package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// SetUpstreamMonitorSync attaches the upstream V4 monitor sync/cache service.
func (h *ChannelMonitorV2Handler) SetUpstreamMonitorSync(syncSvc *service.UpstreamMonitorSyncService) {
	if h == nil {
		return
	}
	h.upstreamMonitorSync = syncSvc
}

// UpstreamMonitorSync returns the attached upstream V4 monitor sync/cache service.
func (h *ChannelMonitorV2Handler) UpstreamMonitorSync() *service.UpstreamMonitorSyncService {
	if h == nil {
		return nil
	}
	return h.upstreamMonitorSync
}

// V4Matrix returns the cached upstream V4 channel monitor matrix (or local fallback when unconfigured) for users.
func (h *ChannelMonitorV2Handler) V4Matrix(c *gin.Context) {
	h.v4Matrix(c, false)
}

// V4AdminMatrix returns the V4 channel monitor matrix for admins.
func (h *ChannelMonitorV2Handler) V4AdminMatrix(c *gin.Context) {
	h.v4Matrix(c, true)
}

func (h *ChannelMonitorV2Handler) v4Matrix(c *gin.Context, admin bool) {
	if h == nil || h.upstreamMonitorSync == nil {
		response.Success(c, &service.ChannelMonitorV4MatrixResponse{
			Items: []service.ChannelMonitorV4Item{},
			SyncMeta: service.ChannelMonitorV4SyncMeta{
				Source:          "unconfigured",
				SyncIntervalMin: service.DefaultUpstreamMonitorSyncIntervalMin,
				SyncOffsetMin:   service.DefaultUpstreamMonitorSyncOffsetMin,
			},
		})
		return
	}
	var filter service.ChannelMonitorV2Filter
	if !admin && h.apiKeyService != nil && !h.upstreamMonitorSync.HasActiveUpstreamCache(c.Request.Context()) {
		if !h.scopeFilter(c, &filter, false) {
			return
		}
	}
	result, err := h.upstreamMonitorSync.GetViewerMatrix(c.Request.Context(), filter, admin)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// V4AccountPoolAccess reports whether the cached upstream account pool should be displayed.
func (h *ChannelMonitorV2Handler) V4AccountPoolAccess(c *gin.Context) {
	visible := false
	if h != nil && h.upstreamMonitorSync != nil {
		visible = h.upstreamMonitorSync.GetAccountPoolVisible(c.Request.Context())
	}
	response.Success(c, gin.H{"visible": visible})
}

// V4ClaudePool serves the cached upstream Claude account pool table.
func (h *ChannelMonitorV2Handler) V4ClaudePool(c *gin.Context) {
	if h == nil || h.upstreamMonitorSync == nil {
		response.Success(c, &service.ClaudeMonitorPoolResponse{
			Columns:  service.ClaudeMonitorPoolColumns{Name: true, Platform: true, Status: true, Usage: true},
			Accounts: []service.ClaudeMonitorPoolAccount{},
		})
		return
	}
	response.Success(c, h.upstreamMonitorSync.GetClaudePool(c.Request.Context()))
}

// V4GroupAccountPool serves the cached upstream group account pool table for a specific group_id.
func (h *ChannelMonitorV2Handler) V4GroupAccountPool(c *gin.Context) {
	groupID, err := service.ParseMonitorGroupID(c.Param("group_id"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if h == nil || h.upstreamMonitorSync == nil {
		response.Success(c, &service.GroupAccountPoolResponse{
			Configured: false,
			Accounts:   []service.GroupAccountPoolAccount{},
		})
		return
	}
	response.Success(c, h.upstreamMonitorSync.GetGroupPool(c.Request.Context(), groupID))
}
