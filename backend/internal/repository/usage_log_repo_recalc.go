package repository

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// RecalculateAccountCost 预览或校准指定时间范围内历史 usage_logs 的上游成本统计字段。
//
// 规则：
//  1. 非 Runway 账号：将 account_rate_multiplier 对齐到账号当前生效的 accounts.rate_multiplier；
//  2. Runway 账号（当 opts.SyncRunwayCostBasis=true）：按账号自有或全局默认单积分成本重算
//     account_stats_cost = output_tokens * costPerCredit，并将 account_rate_multiplier 设为 1.0；
//  3. 严格只更新上游统计字段，绝不触碰 actual_cost、total_cost 或任何用户钱包余额。
func (r *usageLogRepository) RecalculateAccountCost(ctx context.Context, opts service.RecalculateAccountCostOptions) (*service.RecalculateAccountCostResult, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("sql db unavailable for account cost recalculation")
	}
	if !opts.EndTime.After(opts.StartTime) {
		return nil, fmt.Errorf("end_time must be after start_time")
	}

	result := &service.RecalculateAccountCostResult{
		DryRun:   opts.DryRun,
		Accounts: make([]service.RecalculateAccountCostAccountDelta, 0),
	}

	var accountIDsParam any
	if len(opts.AccountIDs) > 0 {
		accountIDsParam = pq.Array(opts.AccountIDs)
	}

	// 1. 查询非 Runway 账号在时间范围内存在倍率偏差的记录汇总
	nonRunwayQuery := `
		SELECT
			a.id,
			a.name,
			a.platform,
			GREATEST(COALESCE(a.rate_multiplier, 1.0), 0) AS current_rate_multiplier,
			COUNT(*)::bigint AS affected_rows,
			COALESCE(SUM(ul.actual_cost), 0) AS total_actual_cost,
			COALESCE(SUM(COALESCE(ul.account_stats_cost, ul.total_cost) * COALESCE(ul.account_rate_multiplier, 1.0)), 0) AS before_account_cost,
			COALESCE(SUM(COALESCE(ul.account_stats_cost, ul.total_cost) * GREATEST(COALESCE(a.rate_multiplier, 1.0), 0)), 0) AS after_account_cost
		FROM usage_logs ul
		INNER JOIN accounts a ON a.id = ul.account_id
		WHERE a.platform <> 'runway'
		  AND ul.account_cost_source <> 'statement'
		  AND ul.created_at >= $1
		  AND ul.created_at < $2
		  AND ($3::bigint[] IS NULL OR ul.account_id = ANY($3))
		  AND ABS(COALESCE(ul.account_rate_multiplier, 1.0) - GREATEST(COALESCE(a.rate_multiplier, 1.0), 0)) > 0.000001
		GROUP BY a.id, a.name, a.platform, GREATEST(COALESCE(a.rate_multiplier, 1.0), 0)
		ORDER BY a.id ASC
	`

	rows, err := r.db.QueryContext(ctx, nonRunwayQuery, opts.StartTime, opts.EndTime, accountIDsParam)
	if err != nil {
		return nil, fmt.Errorf("query non-runway recalculation preview: %w", err)
	}
	for rows.Next() {
		var item service.RecalculateAccountCostAccountDelta
		if scanErr := rows.Scan(
			&item.AccountID,
			&item.AccountName,
			&item.Platform,
			&item.CurrentRateMultiplier,
			&item.AffectedRows,
			&item.TotalActualCost,
			&item.BeforeAccountCost,
			&item.AfterAccountCost,
		); scanErr != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan non-runway recalculation preview: %w", scanErr)
		}
		item.BeforeNetRevenue = item.TotalActualCost - item.BeforeAccountCost
		item.AfterNetRevenue = item.TotalActualCost - item.AfterAccountCost
		result.Accounts = append(result.Accounts, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate non-runway recalculation preview: %w", err)
	}
	_ = rows.Close()

	// 2. 如启用 Runway 自有号成本校准，统计 Runway 账号需要校准的记录
	type runwayRecalcTarget struct {
		accountID     int64
		costPerCredit float64
	}
	runwayTargets := make([]runwayRecalcTarget, 0)
	if opts.SyncRunwayCostBasis {
		runwayAccQuery := `
			SELECT DISTINCT a.id, a.name
			FROM usage_logs ul
			INNER JOIN accounts a ON a.id = ul.account_id
			WHERE a.platform = 'runway'
			  AND ul.account_cost_source <> 'statement'
			  AND ul.created_at >= $1
			  AND ul.created_at < $2
			  AND ($3::bigint[] IS NULL OR ul.account_id = ANY($3))
			ORDER BY a.id ASC
		`
		rwRows, rwErr := r.db.QueryContext(ctx, runwayAccQuery, opts.StartTime, opts.EndTime, accountIDsParam)
		if rwErr != nil {
			return nil, fmt.Errorf("query runway accounts for recalculation: %w", rwErr)
		}
		type rwInfo struct {
			id   int64
			name string
		}
		rwList := make([]rwInfo, 0)
		for rwRows.Next() {
			var info rwInfo
			if scanErr := rwRows.Scan(&info.id, &info.name); scanErr != nil {
				_ = rwRows.Close()
				return nil, fmt.Errorf("scan runway account info: %w", scanErr)
			}
			rwList = append(rwList, info)
		}
		if err := rwRows.Err(); err != nil {
			_ = rwRows.Close()
			return nil, err
		}
		_ = rwRows.Close()

		for _, info := range rwList {
			costPerCredit := opts.DefaultRunwayCostPerCredit
			if v, exists := opts.RunwayCostPerCreditByAccount[info.id]; exists && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
				costPerCredit = v
			}
			var delta service.RecalculateAccountCostAccountDelta
			delta.AccountID = info.id
			delta.AccountName = info.name
			delta.Platform = service.PlatformRunway
			delta.CurrentRateMultiplier = 1.0
			delta.RunwayCostPerCredit = costPerCredit

			previewSQL := `
				SELECT
					COUNT(*)::bigint AS affected_rows,
					COALESCE(SUM(ul.actual_cost), 0) AS total_actual_cost,
					COALESCE(SUM(COALESCE(ul.account_stats_cost, ul.total_cost) * COALESCE(ul.account_rate_multiplier, 1.0)), 0) AS before_account_cost,
					COALESCE(SUM(ROUND((GREATEST(ul.output_tokens, 0) * $4::numeric), 8)), 0) AS after_account_cost
				FROM usage_logs ul
				WHERE ul.account_id = $1
				  AND ul.account_cost_source <> 'statement'
				  AND ul.created_at >= $2
				  AND ul.created_at < $3
				  AND ul.output_tokens > 0
				  AND (
					ABS(COALESCE(ul.account_stats_cost, ul.total_cost) * COALESCE(ul.account_rate_multiplier, 1.0) - ROUND((GREATEST(ul.output_tokens, 0) * $4::numeric), 8)) > 0.000001
					OR ABS(COALESCE(ul.account_rate_multiplier, 1.0) - 1.0) > 0.000001
				  )
			`
			if err := r.db.QueryRowContext(ctx, previewSQL, info.id, opts.StartTime, opts.EndTime, costPerCredit).Scan(
				&delta.AffectedRows,
				&delta.TotalActualCost,
				&delta.BeforeAccountCost,
				&delta.AfterAccountCost,
			); err != nil && err != sql.ErrNoRows {
				return nil, fmt.Errorf("preview runway account %d recalculation: %w", info.id, err)
			}
			if delta.AffectedRows > 0 {
				delta.BeforeNetRevenue = delta.TotalActualCost - delta.BeforeAccountCost
				delta.AfterNetRevenue = delta.TotalActualCost - delta.AfterAccountCost
				result.Accounts = append(result.Accounts, delta)
				runwayTargets = append(runwayTargets, runwayRecalcTarget{
					accountID:     info.id,
					costPerCredit: costPerCredit,
				})
			}
		}
	}

	sort.Slice(result.Accounts, func(i, j int) bool {
		if result.Accounts[i].AffectedRows != result.Accounts[j].AffectedRows {
			return result.Accounts[i].AffectedRows > result.Accounts[j].AffectedRows
		}
		return result.Accounts[i].AccountID < result.Accounts[j].AccountID
	})

	for _, item := range result.Accounts {
		result.AffectedRows += item.AffectedRows
		result.TotalActualCost += item.TotalActualCost
		result.BeforeAccountCost += item.BeforeAccountCost
		result.AfterAccountCost += item.AfterAccountCost
	}
	result.BeforeNetRevenue = result.TotalActualCost - result.BeforeAccountCost
	result.AfterNetRevenue = result.TotalActualCost - result.AfterAccountCost

	if opts.DryRun || result.AffectedRows == 0 {
		return result, nil
	}

	// 3. 正式执行：事务内原子更新历史 usage_logs 上游成本字段
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin account cost recalculation tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	updateNonRunwaySQL := `
		UPDATE usage_logs ul
		SET account_rate_multiplier = GREATEST(COALESCE(a.rate_multiplier, 1.0), 0)
		FROM accounts a
		WHERE ul.account_id = a.id
		  AND a.platform <> 'runway'
		  AND ul.account_cost_source <> 'statement'
		  AND ul.created_at >= $1
		  AND ul.created_at < $2
		  AND ($3::bigint[] IS NULL OR ul.account_id = ANY($3))
		  AND ABS(COALESCE(ul.account_rate_multiplier, 1.0) - GREATEST(COALESCE(a.rate_multiplier, 1.0), 0)) > 0.000001
	`
	if _, err := tx.ExecContext(ctx, updateNonRunwaySQL, opts.StartTime, opts.EndTime, accountIDsParam); err != nil {
		return nil, fmt.Errorf("update non-runway account_rate_multiplier: %w", err)
	}

	updateRunwaySQL := `
		UPDATE usage_logs ul
		SET account_stats_cost = ROUND((GREATEST(ul.output_tokens, 0) * $4::numeric), 8),
		    account_rate_multiplier = 1.0
		WHERE ul.account_id = $1
		  AND ul.account_cost_source <> 'statement'
		  AND ul.created_at >= $2
		  AND ul.created_at < $3
		  AND ul.output_tokens > 0
		  AND (
			ABS(COALESCE(ul.account_stats_cost, ul.total_cost) * COALESCE(ul.account_rate_multiplier, 1.0) - ROUND((GREATEST(ul.output_tokens, 0) * $4::numeric), 8)) > 0.000001
			OR ABS(COALESCE(ul.account_rate_multiplier, 1.0) - 1.0) > 0.000001
		  )
	`
	for _, target := range runwayTargets {
		if _, err := tx.ExecContext(ctx, updateRunwaySQL, target.accountID, opts.StartTime, opts.EndTime, target.costPerCredit); err != nil {
			return nil, fmt.Errorf("update runway account %d stats cost: %w", target.accountID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit account cost recalculation tx: %w", err)
	}

	return result, nil
}
