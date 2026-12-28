package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ReconcileUpstreamStatement accepts no upstream secrets and never submits model requests.
func (h *DashboardHandler) ReconcileUpstreamStatement(c *gin.Context) {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Error(c, http.StatusForbidden, "仅完整管理员可导入上游账单")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}
	if h == nil || h.dashboardService == nil {
		response.Error(c, http.StatusServiceUnavailable, "统计服务不可用")
		return
	}
	// JSON/base64 may roughly double the raw statement size.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxUpstreamStatementBytes*2+(1<<20))
	var req struct {
		AccountID    int64  `json:"account_id"`
		CSV          string `json:"csv"`
		XLSX         []byte `json:"xlsx"`
		Worksheet    string `json:"worksheet"`
		Timezone     string `json:"timezone"`
		Currency     string `json:"currency"`
		Apply        bool   `json:"apply"`
		PreviewToken string `json:"preview_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.AccountID <= 0 {
		response.BadRequest(c, "请求格式或上游账号无效")
		return
	}
	if (req.CSV == "") == (len(req.XLSX) == 0) {
		response.BadRequest(c, "请提供一份 CSV 或 XLSX 账单，不能同时提供两种格式")
		return
	}
	var stmt *service.UpstreamStatement
	var err error
	if len(req.XLSX) > 0 {
		stmt, err = service.ParseUpstreamStatementXLSX(req.XLSX, req.Worksheet, req.Timezone, req.Currency)
	} else {
		stmt, err = service.ParseUpstreamStatement(req.CSV, req.Timezone, req.Currency)
	}
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	result, err := h.dashboardService.ReconcileUpstreamStatement(ctx, req.AccountID, subject.UserID, stmt, req.PreviewToken, req.Apply)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	// Keep the response bounded for month-sized imports. Matching, totals and
	// apply have already processed every row; only the browser detail list is
	// truncated for display.
	const previewItemsLimit = 500
	if len(result.Items) > previewItemsLimit {
		result.Items = result.Items[:previewItemsLimit]
	}
	response.Success(c, result)
}

func (h *UsageHandler) AccountCostSources(c *gin.Context) {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Error(c, http.StatusForbidden, "仅完整管理员可查询成本来源")
		return
	}
	ids := []int64{}
	for _, v := range strings.Split(c.Query("ids"), ",") {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 || len(ids) >= 1000 {
			response.BadRequest(c, "账单 ID 无效")
			return
		}
		ids = append(ids, id)
	}
	result, err := h.usageService.AccountCostSourceMap(c.Request.Context(), ids)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
