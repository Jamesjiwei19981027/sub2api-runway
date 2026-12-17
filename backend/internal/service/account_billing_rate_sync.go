package service

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"go.uber.org/zap"
)

// ResolveUpstreamProbeResolvedRate 从已持久化的上游倍率探测快照中提取合法的基准倍率（4 位小数）。
func ResolveUpstreamProbeResolvedRate(snapshot *UpstreamBillingProbeSnapshot) (float64, bool) {
	if snapshot == nil || snapshot.Status != UpstreamBillingProbeStatusOK || snapshot.Data == nil {
		return 0, false
	}
	if awaiting, ok := snapshot.Data["newapi_awaiting_traffic"].(bool); ok && awaiting {
		return 0, false
	}
	return upstreamBillingProbeSyncRate(snapshot.Data)
}

// EffectiveAccountBillingRateMultiplier 计算本次请求在 at 时刻实际生效的上游账号计费倍率。
//
// 修正背景：
// 1. 当账号未开启「上游倍率自动同步」时，完整尊重管理员手工设置的 accounts.rate_multiplier；
// 2. 当账号已开启「上游倍率自动同步」且探测快照包含上游高峰时段配置（peak_rate_enabled=true）时，
//    accounts.rate_multiplier 仅持久化了平峰基准倍率（resolved_rate_multiplier），记账时必须
//    按请求时刻 at 动态叠加 upstreamBillingPeakMultiplierAt，确保高峰时段上游成本与上游真实扣费一致。
func EffectiveAccountBillingRateMultiplier(account *Account, at time.Time) float64 {
	if account == nil {
		return 1.0
	}
	base := account.BillingRateMultiplier()
	if !upstreamBillingRateSyncEnabled(account) {
		return base
	}
	snapshot := decodeUpstreamBillingProbeSnapshot(account.Extra)
	if snapshot == nil || snapshot.Status != UpstreamBillingProbeStatusOK || snapshot.Data == nil {
		return base
	}
	if at.IsZero() {
		at = time.Now()
	}
	peakMult, ok := upstreamBillingPeakMultiplierAt(snapshot.Data, at)
	if !ok || peakMult <= 0 || equalBillingMultiplier(peakMult, 1) {
		return base
	}
	effective := math.Round(base*peakMult*upstreamBillingProbeAccountRateScale) / upstreamBillingProbeAccountRateScale
	if math.IsNaN(effective) || math.IsInf(effective, 0) || effective < 0 {
		return base
	}
	if effective > upstreamBillingRateSyncMaxMultiplier {
		return upstreamBillingRateSyncMaxMultiplier
	}
	return effective
}

// RecalculateAccountCostOptions 描述管理员对历史 usage_logs 上游成本口径的预览或校准重算条件。
// 严格只调整上游成本统计字段（account_rate_multiplier 与 Runway 的 account_stats_cost），
// 绝不修改任何用户实付（actual_cost）或用户钱包余额。
type RecalculateAccountCostOptions struct {
	StartTime                    time.Time
	EndTime                      time.Time
	AccountIDs                   []int64
	SyncRunwayCostBasis          bool
	DefaultRunwayCostPerCredit   float64
	RunwayCostPerCreditByAccount map[int64]float64
	DryRun                       bool
}

// RecalculateAccountCostAccountDelta 汇总单个账号在本次校准前后的上游成本与毛利变化。
type RecalculateAccountCostAccountDelta struct {
	AccountID             int64   `json:"account_id"`
	AccountName           string  `json:"account_name"`
	Platform              string  `json:"platform"`
	CurrentRateMultiplier float64 `json:"current_rate_multiplier"`
	RunwayCostPerCredit   float64 `json:"runway_cost_per_credit,omitempty"`
	AffectedRows          int64   `json:"affected_rows"`
	TotalActualCost       float64 `json:"total_actual_cost"`
	BeforeAccountCost     float64 `json:"before_account_cost"`
	AfterAccountCost      float64 `json:"after_account_cost"`
	BeforeNetRevenue      float64 `json:"before_net_revenue"`
	AfterNetRevenue       float64 `json:"after_net_revenue"`
}

// RecalculateAccountCostResult 是预览或执行历史账单上游成本重算后的汇总回报。
type RecalculateAccountCostResult struct {
	DryRun            bool                                 `json:"dry_run"`
	StartDate         string                               `json:"start_date"`
	EndDate           string                               `json:"end_date"`
	AffectedRows      int64                                `json:"affected_rows"`
	TotalActualCost   float64                              `json:"total_actual_cost"`
	BeforeAccountCost float64                              `json:"before_account_cost"`
	AfterAccountCost  float64                              `json:"after_account_cost"`
	BeforeNetRevenue  float64                              `json:"before_net_revenue"`
	AfterNetRevenue   float64                              `json:"after_net_revenue"`
	Reaggregated      bool                                 `json:"reaggregated"`
	Accounts          []RecalculateAccountCostAccountDelta `json:"accounts"`
}

// UsageAccountCostRecalculator 是可选仓储能力接口，由 usageLogRepository 实现，避免改动 Wire 与旧 mock。
type UsageAccountCostRecalculator interface {
	RecalculateAccountCost(ctx context.Context, opts RecalculateAccountCostOptions) (*RecalculateAccountCostResult, error)
}

// InvalidateStatsCache 主动清理仪表盘总览统计缓存，保证校准历史成本后立刻展示最新毛利。
func (s *DashboardService) InvalidateStatsCache(ctx context.Context) {
	if s == nil || s.cache == nil {
		return
	}
	_ = s.cache.DeleteDashboardStats(ctx)
}

// RecalculateAccountCost 预览或执行指定时间范围内历史 usage_logs 的上游成本校准，
// 并在正式执行后同步重算小时/天聚合表与刷新仪表盘缓存。
func (s *DashboardService) RecalculateAccountCost(ctx context.Context, opts RecalculateAccountCostOptions) (*RecalculateAccountCostResult, error) {
	if s == nil || s.usageRepo == nil {
		return nil, fmt.Errorf("dashboard usage repository unavailable")
	}
	recalc, ok := s.usageRepo.(UsageAccountCostRecalculator)
	if !ok {
		return nil, fmt.Errorf("usage repository does not support account cost recalculation")
	}
	res, err := recalc.RecalculateAccountCost(ctx, opts)
	if err != nil {
		return nil, err
	}
	if !opts.DryRun && res != nil && res.AffectedRows > 0 {
		if s.aggRepo != nil {
			recompCtx, cancel := context.WithTimeout(ctx, defaultDashboardAggregationTimeout)
			defer cancel()
			if err := s.aggRepo.RecomputeRange(recompCtx, opts.StartTime, opts.EndTime); err == nil {
				res.Reaggregated = true
			} else {
				logger.L().Warn("recalculate_account_cost.recompute_range_failed",
					zap.Time("start_time", opts.StartTime),
					zap.Time("end_time", opts.EndTime),
					zap.Error(err),
				)
			}
		}
		s.InvalidateStatsCache(ctx)
	}
	return res, nil
}
