package admin

import (
	"fmt"
	"maps"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const maxRecalculateAccountCostDays = 366

// SyncUpstreamRatesRequest 控制将已探测出的上游真实倍率批量写回账号计费倍率。
type SyncUpstreamRatesRequest struct {
	AccountIDs              []int64 `json:"account_ids"`
	EnableAutoSync          *bool   `json:"enable_auto_sync"`
	EnableOpenAILongContext bool    `json:"enable_openai_long_context"`
	ProbeMissing            bool    `json:"probe_missing"`
}

// SyncUpstreamRateItem 记录单个账号同步前后的倍率变更明细。
type SyncUpstreamRateItem struct {
	AccountID           int64   `json:"account_id"`
	AccountName         string  `json:"account_name"`
	Platform            string  `json:"platform"`
	OldRateMultiplier   float64 `json:"old_rate_multiplier"`
	NewRateMultiplier   float64 `json:"new_rate_multiplier"`
	AutoSyncEnabled     bool    `json:"auto_sync_enabled"`
	LongContextEnabled  *bool   `json:"long_context_enabled,omitempty"`
	Status              string  `json:"status"` // "synced" | "unchanged" | "skipped" | "failed"
	Reason              string  `json:"reason,omitempty"`
}

// SyncUpstreamRatesResponse 返回本次批量同步汇总与明细。
type SyncUpstreamRatesResponse struct {
	SyncedCount    int                    `json:"synced_count"`
	UnchangedCount int                    `json:"unchanged_count"`
	SkippedCount   int                    `json:"skipped_count"`
	FailedCount    int                    `json:"failed_count"`
	Items          []SyncUpstreamRateItem `json:"items"`
}

// SyncUpstreamRates 将已探测到的上游真实倍率一键写回 accounts.rate_multiplier，
// 并按需开启自动探测/自动同步（以及可选开启 OpenAI 长上下文上游计费开关）。
// POST /api/v1/admin/accounts/sync-upstream-rates
func (h *AccountHandler) SyncUpstreamRates(c *gin.Context) {
	if h.adminService == nil {
		response.Error(c, http.StatusServiceUnavailable, "account service unavailable")
		return
	}

	var req SyncUpstreamRatesRequest
	if err := c.ShouldBindJSON(&req); err != nil && err.Error() != "EOF" {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	enableAutoSync := true
	if req.EnableAutoSync != nil {
		enableAutoSync = *req.EnableAutoSync
	}

	ctx := c.Request.Context()
	accounts, err := h.adminService.ListAccountsForSchedulerScoreFilter(ctx, "", "", "", "", 0, "")
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	filterSet := make(map[int64]struct{}, len(req.AccountIDs))
	for _, id := range req.AccountIDs {
		if id > 0 {
			filterSet[id] = struct{}{}
		}
	}

	snapshotItems := service.BuildUpstreamBillingRateSnapshotItems(accounts)
	snapshotByID := make(map[int64]*service.UpstreamBillingProbeSnapshot, len(snapshotItems))
	for _, item := range snapshotItems {
		snapshotByID[item.AccountID] = item.Snapshot
	}

	resp := SyncUpstreamRatesResponse{
		Items: make([]SyncUpstreamRateItem, 0),
	}

	for _, acc := range accounts {
		if len(filterSet) > 0 {
			if _, ok := filterSet[acc.ID]; !ok {
				continue
			}
		}
		if acc.Type != service.AccountTypeAPIKey {
			if len(filterSet) > 0 {
				resp.SkippedCount++
				resp.Items = append(resp.Items, SyncUpstreamRateItem{
					AccountID:         acc.ID,
					AccountName:       acc.Name,
					Platform:          acc.Platform,
					OldRateMultiplier: acc.BillingRateMultiplier(),
					NewRateMultiplier: acc.BillingRateMultiplier(),
					Status:            "skipped",
					Reason:            "非 API Key 账号不支持上游倍率同步",
				})
			}
			continue
		}

		snap := snapshotByID[acc.ID]
		resolvedRate, hasRate := service.ResolveUpstreamProbeResolvedRate(snap)
		if !hasRate && req.ProbeMissing && h.upstreamBillingProbe != nil {
			if probed, probeErr := h.upstreamBillingProbe.ProbeAccount(ctx, acc.ID); probeErr == nil && probed != nil {
				snap = probed
				resolvedRate, hasRate = service.ResolveUpstreamProbeResolvedRate(snap)
			}
		}

		oldRate := acc.BillingRateMultiplier()
		if !hasRate {
			if len(filterSet) > 0 {
				resp.SkippedCount++
				resp.Items = append(resp.Items, SyncUpstreamRateItem{
					AccountID:         acc.ID,
					AccountName:       acc.Name,
					Platform:          acc.Platform,
					OldRateMultiplier: oldRate,
					NewRateMultiplier: oldRate,
					Status:            "skipped",
					Reason:            "尚未探测到有效上游倍率，请先执行上游倍率探测",
				})
			}
			continue
		}

		currentAutoSync, _ := acc.Extra[service.UpstreamBillingRateSyncEnabledExtraKey].(bool)
		currentProbeEnabled, _ := acc.Extra[service.UpstreamBillingProbeEnabledExtraKey].(bool)
		needRateChange := math.Abs(oldRate-resolvedRate) > 0.0001
		needAutoSyncChange := enableAutoSync && (!currentAutoSync || !currentProbeEnabled)
		needLongCtxChange := req.EnableOpenAILongContext && acc.Platform == service.PlatformOpenAI && !acc.IsOpenAILongContextBillingEnabled()

		if !needRateChange && !needAutoSyncChange && !needLongCtxChange {
			resp.UnchangedCount++
			item := SyncUpstreamRateItem{
				AccountID:         acc.ID,
				AccountName:       acc.Name,
				Platform:          acc.Platform,
				OldRateMultiplier: oldRate,
				NewRateMultiplier: oldRate,
				AutoSyncEnabled:   currentAutoSync,
				Status:            "unchanged",
			}
			if acc.Platform == service.PlatformOpenAI {
				v := acc.IsOpenAILongContextBillingEnabled()
				item.LongContextEnabled = &v
			}
			resp.Items = append(resp.Items, item)
			continue
		}

		// 第一步：如需要修改 rate_multiplier 或长上下文开关，先安全写回
		// 注意：UpdateAccount 会剥离 input.Extra 中的 upstream_billing_rate_sync_enabled，
		// 必须通过 UpdateAccountInput.ProbeEnabled / RateSyncEnabled 专用字段受控修改。
		if needRateChange || needLongCtxChange {
			step1Input := &service.UpdateAccountInput{}
			if needRateChange {
				falseVal := false
				rateCopy := resolvedRate
				step1Input.RateSyncEnabled = &falseVal
				step1Input.RateMultiplier = &rateCopy
			}
			if needLongCtxChange {
				step1Extra := maps.Clone(acc.Extra)
				if step1Extra == nil {
					step1Extra = make(map[string]any)
				}
				step1Extra["openai_long_context_billing_enabled"] = true
				step1Input.Extra = step1Extra
			}
			if _, updErr := h.adminService.UpdateAccount(ctx, acc.ID, step1Input); updErr != nil {
				resp.FailedCount++
				resp.Items = append(resp.Items, SyncUpstreamRateItem{
					AccountID:         acc.ID,
					AccountName:       acc.Name,
					Platform:          acc.Platform,
					OldRateMultiplier: oldRate,
					NewRateMultiplier: oldRate,
					Status:            "failed",
					Reason:            updErr.Error(),
				})
				continue
			}
		}

		// 第二步：按需通过专用字段原子开启上游倍率自动探测与自动同步
		finalAutoSync := currentAutoSync
		if needRateChange {
			finalAutoSync = false
		}
		if enableAutoSync && (!finalAutoSync || !currentProbeEnabled) {
			trueVal := true
			if _, updErr := h.adminService.UpdateAccount(ctx, acc.ID, &service.UpdateAccountInput{
				ProbeEnabled:    &trueVal,
				RateSyncEnabled: &trueVal,
			}); updErr != nil {
				resp.FailedCount++
				resp.Items = append(resp.Items, SyncUpstreamRateItem{
					AccountID:         acc.ID,
					AccountName:       acc.Name,
					Platform:          acc.Platform,
					OldRateMultiplier: oldRate,
					NewRateMultiplier: resolvedRate,
					Status:            "failed",
					Reason:            "倍率已写回，但开启自动同步失败: " + updErr.Error(),
				})
				continue
			}
			finalAutoSync = true
		}

		resp.SyncedCount++
		item := SyncUpstreamRateItem{
			AccountID:         acc.ID,
			AccountName:       acc.Name,
			Platform:          acc.Platform,
			OldRateMultiplier: oldRate,
			NewRateMultiplier: resolvedRate,
			AutoSyncEnabled:   finalAutoSync,
			Status:            "synced",
		}
		if acc.Platform == service.PlatformOpenAI {
			v := acc.IsOpenAILongContextBillingEnabled() || needLongCtxChange
			item.LongContextEnabled = &v
		}
		resp.Items = append(resp.Items, item)
	}

	response.Success(c, resp)
}

// RecalculateAccountCostRequest 管理员历史账单上游成本预览/校准入参。
type RecalculateAccountCostRequest struct {
	StartDate           string  `json:"start_date"`
	EndDate             string  `json:"end_date"`
	Timezone            string  `json:"timezone"`
	AccountIDs          []int64 `json:"account_ids"`
	SyncRunwayCostBasis *bool   `json:"sync_runway_cost_basis"`
	DryRun              *bool   `json:"dry_run"`
}

// RecalculateAccountCostWithDeps 返回用于 POST /api/v1/admin/usage/recalculate-account-cost 的处理器。
func (h *DashboardHandler) RecalculateAccountCostWithDeps(adminService service.AdminService, settingService *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h == nil || h.dashboardService == nil {
			response.Error(c, http.StatusServiceUnavailable, "dashboard service unavailable")
			return
		}

		var req RecalculateAccountCostRequest
		if err := c.ShouldBindJSON(&req); err != nil && err.Error() != "EOF" {
			response.BadRequest(c, "Invalid request: "+err.Error())
			return
		}

		userTZ := strings.TrimSpace(req.Timezone)
		now := timezone.NowInUserLocation(userTZ)

		var startTime, endTime time.Time
		if strings.TrimSpace(req.StartDate) != "" {
			parsed, err := timezone.ParseInUserLocation("2006-01-02", strings.TrimSpace(req.StartDate), userTZ)
			if err != nil {
				response.BadRequest(c, "Invalid start_date, expected YYYY-MM-DD")
				return
			}
			startTime = parsed
		} else {
			startTime = timezone.StartOfDayInUserLocation(now.AddDate(0, 0, -30), userTZ)
		}

		if strings.TrimSpace(req.EndDate) != "" {
			parsed, err := timezone.ParseInUserLocation("2006-01-02", strings.TrimSpace(req.EndDate), userTZ)
			if err != nil {
				response.BadRequest(c, "Invalid end_date, expected YYYY-MM-DD")
				return
			}
			endTime = parsed.Add(24 * time.Hour)
		} else {
			endTime = timezone.StartOfDayInUserLocation(now.AddDate(0, 0, 1), userTZ)
		}

		if !endTime.After(startTime) {
			response.BadRequest(c, "end_date must be on or after start_date")
			return
		}
		if endTime.Sub(startTime) > time.Duration(maxRecalculateAccountCostDays)*24*time.Hour {
			response.BadRequest(c, fmt.Sprintf("date range cannot exceed %d days", maxRecalculateAccountCostDays))
			return
		}

		syncRunway := true
		if req.SyncRunwayCostBasis != nil {
			syncRunway = *req.SyncRunwayCostBasis
		}
		dryRun := true
		if req.DryRun != nil {
			dryRun = *req.DryRun
		}

		filteredIDs := make([]int64, 0, len(req.AccountIDs))
		for _, id := range req.AccountIDs {
			if id > 0 {
				filteredIDs = append(filteredIDs, id)
			}
		}

		defaultRunwayPerCredit, _ := service.ResolveRunwayCostPerCredit(nil, service.RunwayGlobalCostConfig{})
		opts := service.RecalculateAccountCostOptions{
			StartTime:                    startTime,
			EndTime:                      endTime,
			AccountIDs:                   filteredIDs,
			SyncRunwayCostBasis:          syncRunway,
			DefaultRunwayCostPerCredit:   defaultRunwayPerCredit,
			RunwayCostPerCreditByAccount: make(map[int64]float64),
			DryRun:                       dryRun,
		}

		ctx := c.Request.Context()
		if syncRunway {
			var globalCostCfg service.RunwayGlobalCostConfig
			if settingService != nil {
				globalCostCfg = settingService.GetRunwayGlobalCostConfig(ctx)
			}
			opts.DefaultRunwayCostPerCredit, _ = service.ResolveRunwayCostPerCredit(nil, globalCostCfg)
			if adminService != nil {
				if rwAccounts, err := adminService.ListAccountsForSchedulerScoreFilter(ctx, service.PlatformRunway, "", "", "", 0, ""); err == nil {
					for i := range rwAccounts {
						rate, _ := service.ResolveRunwayCostPerCredit(&rwAccounts[i], globalCostCfg)
						opts.RunwayCostPerCreditByAccount[rwAccounts[i].ID] = rate
					}
				}
			}
		}

		res, err := h.dashboardService.RecalculateAccountCost(ctx, opts)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		res.StartDate = startTime.Format("2006-01-02")
		res.EndDate = endTime.Add(-24 * time.Hour).Format("2006-01-02")

		response.Success(c, res)
	}
}
