package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

func (r *usageLogRepository) AccountCostSources(ctx context.Context, ids []int64) (map[int64]string, error) {
	result := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	if len(ids) > 1000 {
		return nil, fmt.Errorf("每次最多查询 1000 条成本来源")
	}
	rows, err := r.sql.QueryContext(ctx, `SELECT id, account_cost_source FROM usage_logs WHERE id = ANY($1::bigint[])`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var source string
		if err := rows.Scan(&id, &source); err != nil {
			return nil, err
		}
		result[id] = source
	}
	return result, rows.Err()
}

func (r *usageLogRepository) ReconcileUpstreamStatement(ctx context.Context, accountID, operatorID int64, stmt *service.UpstreamStatement, token string, apply bool) (*service.UpstreamCostStatementResult, error) {
	if r == nil || r.db == nil || accountID <= 0 || operatorID <= 0 || stmt == nil || len(stmt.Rows) == 0 {
		return nil, fmt.Errorf("无效的账号或账单")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Serialize imports per upstream account; no user wallet/account table is updated.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('upstream-cost:' || $1::text, 0))`, accountID); err != nil {
		return nil, err
	}
	var old []byte
	err = tx.QueryRowContext(ctx, `SELECT result FROM upstream_cost_imports WHERE account_id = $1 AND file_digest = $2`, accountID, stmt.Digest).Scan(&old)
	if err == nil {
		var result service.UpstreamCostStatementResult
		if err = json.Unmarshal(old, &result); err != nil {
			return nil, err
		}
		result.AlreadyImported = true
		return &result, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE id = $1)`, accountID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("上游账号不存在")
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, created_at,
		COALESCE(NULLIF(BTRIM(upstream_model), ''), model), COALESCE(upstream_request_id, ''),
		input_tokens, output_tokens, cache_read_tokens, cache_creation_tokens,
		(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1))::text,
		actual_cost::text, account_cost_source
		FROM usage_logs WHERE account_id = $1 AND created_at >= $2 AND created_at <= $3
		ORDER BY id, created_at LIMIT 100001`, accountID, stmt.Start.Add(-2*time.Second), stmt.End.Add(2*time.Second))
	if err != nil {
		return nil, err
	}
	candidates := make([]service.UpstreamCostCandidate, 0)
	for rows.Next() {
		var c service.UpstreamCostCandidate
		if err = rows.Scan(&c.ID, &c.Time, &c.Model, &c.RequestID, &c.Tokens[0], &c.Tokens[1], &c.Tokens[2], &c.Tokens[3], &c.Cost, &c.Paid, &c.Source); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, c)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(candidates) > 100000 {
		return nil, fmt.Errorf("候选账单过多，请拆分时间范围后导入")
	}
	result, err := service.MatchUpstreamStatement(accountID, stmt, candidates)
	if err != nil || !apply {
		return result, err
	}
	if token == "" || token != result.PreviewToken {
		return nil, fmt.Errorf("账单状态已变化，请重新预览后应用")
	}
	if result.Matched == 0 {
		return nil, fmt.Errorf("没有可校准的唯一匹配记录")
	}
	result.ImportID, result.Applied = uuid.NewString(), true
	for _, item := range result.Items {
		if item.Status != "matched" {
			continue
		}
		// Preserve original estimate and multiplier even for rows predating the snapshot migration.
		res, updateErr := tx.ExecContext(ctx, `UPDATE usage_logs SET
			account_cost_snapshot = COALESCE(account_cost_snapshot, jsonb_build_object(
				'version', 1, 'source', 'estimate', 'currency', 'USD',
				'estimated_cost', COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1),
				'base_cost', COALESCE(account_stats_cost, total_cost), 'account_rate_multiplier', COALESCE(account_rate_multiplier, 1)))
				|| jsonb_build_object('statement_cost', $4::numeric, 'import_id', $5::text, 'reconciled_at', NOW()),
			account_stats_cost = $4::numeric, account_rate_multiplier = 1, account_cost_source = 'statement'
			WHERE id = $1 AND account_id = $2 AND created_at = $3 AND account_cost_source <> 'statement'
			AND ROUND(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1), 8) = $6::numeric
			AND ROUND(actual_cost, 8) = $7::numeric`, item.UsageID, accountID, item.UsageTime, item.After, result.ImportID, item.Before, item.Paid)
		if updateErr != nil {
			return nil, updateErr
		}
		n, countErr := res.RowsAffected()
		if countErr != nil {
			return nil, countErr
		}
		if n != 1 {
			return nil, fmt.Errorf("账单已变化，未应用任何修正，请重新预览")
		}
	}
	data, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO upstream_cost_imports (id, account_id, file_digest, operator_id, result) VALUES ($1, $2, $3, $4, $5::jsonb)`, result.ImportID, accountID, stmt.Digest, operatorID, string(data)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
