//go:build unit

package repository

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func TestUsageLogRepository_RecalculateAccountCost_DryRunAndExecute(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	repo := newUsageLogRepositoryWithSQL(nil, db)
	start := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

	// 1. DryRun 预览（模拟用户实测案例：下游 0.15x 收 $0.9078，上游 0.06/0.08 实扣 $0.3540，旧记账 1.0x 错算 $4.6199）
	mock.ExpectQuery(`FROM usage_logs ul\s+INNER JOIN accounts a`).
		WithArgs(start, end, nil).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "current_rate_multiplier",
			"affected_rows", "total_actual_cost", "before_account_cost", "after_account_cost",
		}).AddRow(10, "gpt-promax", "openai", 0.08, int64(17), 0.509698, 3.226691, 0.258135).
			AddRow(11, "pro1", "openai", 0.06, int64(8), 0.398101, 1.393224, 0.083593))

	preview, err := repo.RecalculateAccountCost(context.Background(), service.RecalculateAccountCostOptions{
		StartTime:           start,
		EndTime:             end,
		SyncRunwayCostBasis: false,
		DryRun:              true,
	})
	if err != nil {
		t.Fatalf("dry_run failed: %v", err)
	}
	if !preview.DryRun || preview.AffectedRows != 25 {
		t.Fatalf("unexpected dry_run preview: %+v", preview)
	}
	if preview.BeforeNetRevenue >= 0 || preview.AfterNetRevenue <= 0 {
		t.Fatalf("expected revenue flip from negative to positive: before=%v after=%v", preview.BeforeNetRevenue, preview.AfterNetRevenue)
	}

	// 2. 正式执行（含 Runway 校准）
	mock.ExpectQuery(`FROM usage_logs ul\s+INNER JOIN accounts a`).
		WithArgs(start, end, nil).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "platform", "current_rate_multiplier",
			"affected_rows", "total_actual_cost", "before_account_cost", "after_account_cost",
		}).AddRow(10, "gpt-promax", "openai", 0.08, int64(17), 0.509698, 3.226691, 0.258135))

	mock.ExpectQuery(`SELECT DISTINCT a\.id, a\.name`).
		WithArgs(start, end, nil).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(20, "runway-main"))

	mock.ExpectQuery(`FROM usage_logs ul\s+WHERE ul\.account_id = \$1`).
		WithArgs(int64(20), start, end, 0.01).
		WillReturnRows(sqlmock.NewRows([]string{
			"affected_rows", "total_actual_cost", "before_account_cost", "after_account_cost",
		}).AddRow(int64(3), 12.0, 12.0, 3.0))

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE usage_logs ul\s+SET account_rate_multiplier`).
		WithArgs(start, end, nil).
		WillReturnResult(sqlmock.NewResult(0, 17))
	mock.ExpectExec(`UPDATE usage_logs ul\s+SET account_stats_cost`).
		WithArgs(int64(20), start, end, 0.01).
		WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectCommit()

	res, err := repo.RecalculateAccountCost(context.Background(), service.RecalculateAccountCostOptions{
		StartTime:                    start,
		EndTime:                      end,
		SyncRunwayCostBasis:          true,
		DefaultRunwayCostPerCredit:   0.01,
		RunwayCostPerCreditByAccount: map[int64]float64{20: 0.01},
		DryRun:                       false,
	})
	if err != nil {
		t.Fatalf("execute recalculate failed: %v", err)
	}
	if res.DryRun || res.AffectedRows != 20 {
		t.Fatalf("unexpected execute result: %+v", res)
	}
	if math.Abs(res.AfterNetRevenue-(12.509698-3.258135)) > 1e-4 {
		t.Fatalf("unexpected after net revenue: %v", res.AfterNetRevenue)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}
