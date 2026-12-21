package repository

import (
	"context"
	"database/sql"
	"encoding/csv"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func TestUpstreamStatementPostgresCostsOnly(t *testing.T) {
	for _, format := range []string{"csv", "xlsx"} {
		t.Run(format, func(t *testing.T) { testUpstreamStatementPostgresCostsOnly(t, format) })
	}
}

func testUpstreamStatementPostgresCostsOnly(t *testing.T, format string) {
	dsn := os.Getenv("UPSTREAM_COST_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set UPSTREAM_COST_TEST_DATABASE_URL for real PostgreSQL cost reconciliation test")
	}
	ctx := context.Background()
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer admin.Close()
	schema := "upstream_cost_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	defer admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer db.Close()
	_, err = db.ExecContext(ctx, `CREATE TABLE accounts(id BIGINT PRIMARY KEY,name TEXT,platform TEXT,rate_multiplier NUMERIC);
	CREATE TABLE users(id BIGINT PRIMARY KEY,balance NUMERIC);
	CREATE TABLE usage_logs(id BIGINT PRIMARY KEY,account_id BIGINT,created_at TIMESTAMPTZ,model TEXT,upstream_model TEXT,
	upstream_request_id TEXT,service_tier TEXT,input_tokens BIGINT,output_tokens BIGINT,cache_read_tokens BIGINT,cache_creation_tokens BIGINT,
	total_cost NUMERIC,actual_cost NUMERIC,account_stats_cost NUMERIC,account_rate_multiplier NUMERIC);
	INSERT INTO accounts VALUES(14,'test-upstream','openai',0.15);
	INSERT INTO users VALUES(1,99.99);`)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("255_upstream_cost_reconciliation.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	// The migration must be idempotent.
	_, err = db.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO usage_logs(id,account_id,created_at,model,service_tier,input_tokens,output_tokens,cache_read_tokens,cache_creation_tokens,total_cost,actual_cost,account_stats_cost,account_rate_multiplier)
	VALUES(100,14,'2026-12-20T11:17:23+08:00','gpt-6.2-astra','ultrafast',112316,374,0,0,0.913488,0.21010224,2.740464,0.15);`)
	require.NoError(t, err)
	stmt, err := service.ParseUpstreamStatement("Time,Model,Input Tokens,Output Tokens,Cache Read Tokens,Cache Creation Tokens,Billed Cost\n2026-12-20T11:17:23+08:00,gpt-6.2-astra,112316,374,0,0,0.13702320\n", "Asia/Shanghai", "USD")
	require.NoError(t, err)
	if format == "xlsx" {
		book := excelize.NewFile()
		defer book.Close()
		records, err := csv.NewReader(strings.NewReader("Time,Model,Input Tokens,Output Tokens,Cache Read Tokens,Cache Creation Tokens,Billed Cost\n2026-12-20T11:17:23+08:00,gpt-6.2-astra,112316,374,0,0,0.13702320\n")).ReadAll()
		require.NoError(t, err)
		for i, row := range records {
			cell, err := excelize.CoordinatesToCellName(1, i+1)
			require.NoError(t, err)
			require.NoError(t, book.SetSheetRow("Sheet1", cell, &row))
		}
		buffer, err := book.WriteToBuffer()
		require.NoError(t, err)
		stmt, err = service.ParseUpstreamStatementXLSX(buffer.Bytes(), "", "Asia/Shanghai", "USD")
		require.NoError(t, err)
	}
	repo := newUsageLogRepositoryWithSQL(nil, db)
	preview, err := repo.ReconcileUpstreamStatement(ctx, 14, 1, stmt, "", false)
	require.NoError(t, err)
	require.Equal(t, 1, preview.Matched)
	require.Equal(t, "0.41106960", preview.Before)
	_, err = repo.ReconcileUpstreamStatement(ctx, 14, 1, stmt, "stale", true)
	require.Error(t, err)
	applied, err := repo.ReconcileUpstreamStatement(ctx, 14, 1, stmt, preview.PreviewToken, true)
	require.NoError(t, err)
	require.True(t, applied.Applied)
	again, err := repo.ReconcileUpstreamStatement(ctx, 14, 1, stmt, "", true)
	require.NoError(t, err)
	require.True(t, again.AlreadyImported)
	require.Equal(t, applied.ImportID, again.ImportID)
	sources, err := repo.AccountCostSources(ctx, []int64{100})
	require.NoError(t, err)
	require.Equal(t, "statement", sources[100])
	// Existing historical estimation must skip a settled statement even when account rates change.
	_, err = db.ExecContext(ctx, `UPDATE accounts SET rate_multiplier=0.9 WHERE id=14`)
	require.NoError(t, err)
	recalculated, err := repo.RecalculateAccountCost(ctx, service.RecalculateAccountCostOptions{StartTime: stmt.Start.Add(-time.Hour), EndTime: stmt.End.Add(time.Hour), DryRun: false})
	require.NoError(t, err)
	require.Zero(t, recalculated.AffectedRows)
	var cost, paid, total, wallet, original string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT account_stats_cost::text,actual_cost::text,total_cost::text,
	(SELECT balance::text FROM users WHERE id=1),account_cost_snapshot->>'estimated_cost' FROM usage_logs WHERE id=100`).Scan(&cost, &paid, &total, &wallet, &original))
	require.Equal(t, "0.13702320", cost)
	require.Equal(t, "0.21010224", paid)
	require.Equal(t, "0.913488", total)
	require.Equal(t, "99.99", wallet)
	require.Equal(t, "0.41106960", original)
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM upstream_cost_imports`).Scan(&count))
	require.Equal(t, 1, count)
	// A failure halfway through applying a second file must roll back every cost.
	_, err = db.ExecContext(ctx, `INSERT INTO usage_logs(id,account_id,created_at,model,input_tokens,output_tokens,cache_read_tokens,cache_creation_tokens,total_cost,actual_cost,account_stats_cost,account_rate_multiplier)
	VALUES(101,14,'2026-12-20T12:00:00+08:00','model',1,2,0,0,1,0.2,3,0.15),
	(102,14,'2026-12-20T12:01:00+08:00','model',3,4,0,0,1,0.2,3,0.15);
	CREATE FUNCTION reject_second_cost_update() RETURNS trigger AS $$ BEGIN
	IF NEW.id = 102 THEN RAISE EXCEPTION 'simulated write failure'; END IF; RETURN NEW; END; $$ LANGUAGE plpgsql;
	CREATE TRIGGER reject_second_cost_update BEFORE UPDATE ON usage_logs FOR EACH ROW EXECUTE FUNCTION reject_second_cost_update();`)
	require.NoError(t, err)
	twoRows, err := service.ParseUpstreamStatement("Time,Model,Input Tokens,Output Tokens,Cache Read Tokens,Cache Creation Tokens,Billed Cost\n2026-12-20T12:00:00+08:00,model,1,2,0,0,0.1\n2026-12-20T12:01:00+08:00,model,3,4,0,0,0.2\n", "Asia/Shanghai", "USD")
	require.NoError(t, err)
	secondPreview, err := repo.ReconcileUpstreamStatement(ctx, 14, 1, twoRows, "", false)
	require.NoError(t, err)
	require.Equal(t, 2, secondPreview.Matched)
	_, err = repo.ReconcileUpstreamStatement(ctx, 14, 1, twoRows, secondPreview.PreviewToken, true)
	require.Error(t, err)
	var source string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT account_cost_source FROM usage_logs WHERE id=101`).Scan(&source))
	require.Equal(t, "estimate", source)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM upstream_cost_imports`).Scan(&count))
	require.Equal(t, 1, count)
}
