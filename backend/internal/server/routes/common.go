package routes

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterCommonRoutes 注册通用路由（健康检查、状态等）
func RegisterCommonRoutes(r *gin.Engine) {
	// 健康检查
	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// Runway 官方页登录自动同步油猴脚本（.user.js 公开托管，免鉴权以便 Tampermonkey/Violentmonkey 一键拦截安装）
	r.GET("/api/v1/runway/helper.user.js", handler.ServeRunwayHelperUserScript)

	// 开发者文档与 AI Agent 直读接口（公开免鉴权）
	r.GET("/llms.txt", handler.ServeLLMsTxt)
	r.GET("/api/v1/docs/agent.md", handler.ServeAgentDocsMarkdown)
	r.GET("/api/v1/docs/catalog", handler.ServeDocsCatalog)

	// Claude Code 遥测日志（忽略，直接返回200）
	r.POST("/api/event_logging/batch", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	// Setup status endpoint (always returns needs_setup: false in normal mode)
	// This is used by the frontend to detect when the service has restarted after setup
	r.GET("/setup/status", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"code": 0,
			"data": gin.H{
				"needs_setup": false,
				"step":        "completed",
			},
		})
	})
}
