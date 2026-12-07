package repository

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestRunwayPostgresBalanceHolds(t *testing.T) {
	dsn := os.Getenv("RUNWAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set RUNWAY_TEST_DATABASE_URL for PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer admin.Close()
	schema := "runway_billing_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	_, err = db.ExecContext(ctx, `CREATE TABLE users (id BIGINT PRIMARY KEY,balance NUMERIC NOT NULL,
 frozen_balance NUMERIC NOT NULL DEFAULT 0,updated_at TIMESTAMPTZ DEFAULT NOW(),deleted_at TIMESTAMPTZ);
 INSERT INTO users (id,balance) VALUES (1,10);`)
	require.NoError(t, err)
	for _, path := range []string{"../../migrations/071_add_usage_billing_dedup.sql", "../../migrations/073_add_usage_billing_dedup_archive.sql"} {
		sqlBytes, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		_, err = db.ExecContext(ctx, string(sqlBytes))
		require.NoError(t, err)
	}
	repo := NewUsageBillingRepository(nil, db)
	command := func(batch, action string) *service.BatchImageBalanceHoldCommand {
		id := service.BatchImageHoldRequestID(batch)
		if action == "capture" {
			id = service.BatchImageCaptureRequestID(batch)
		}
		if action == "release" {
			id = service.BatchImageReleaseRequestID(batch)
		}
		return &service.BatchImageBalanceHoldCommand{RequestID: id, APIKeyID: 2, UserID: 1, BatchID: batch,
			HoldAmount: 2, ActualAmount: 2, RequestPayloadHash: "test-request"}
	}
	check := func(balance, frozen float64) {
		t.Helper()
		var gotBalance, gotFrozen float64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT balance,frozen_balance FROM users WHERE id=1").Scan(&gotBalance, &gotFrozen))
		require.InDelta(t, balance, gotBalance, 1e-9)
		require.InDelta(t, frozen, gotFrozen, 1e-9)
	}
	// Retry each transition concurrently, using exactly the identifiers used by
	// the Runway coordinator. Only one transaction may alter funds.
	for _, action := range []string{"hold", "capture"} {
		var wg sync.WaitGroup
		var applied atomic.Int32
		errs := make(chan error, 6)
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var result *service.BatchImageBalanceHoldResult
				var callErr error
				if action == "hold" {
					result, callErr = repo.ReserveBatchImageBalance(ctx, command("runway-video:success", action))
				} else {
					result, callErr = repo.CaptureBatchImageBalance(ctx, command("runway-video:success", action))
				}
				if result != nil && result.Applied {
					applied.Add(1)
				}
				errs <- callErr
			}()
		}
		wg.Wait()
		close(errs)
		for callErr := range errs {
			require.NoError(t, callErr)
		}
		require.Equal(t, int32(1), applied.Load())
		if action == "hold" {
			check(8, 2)
		} else {
			check(8, 0)
		}
	}
	_, err = repo.ReserveBatchImageBalance(ctx, command("runway-video:failed", "hold"))
	require.NoError(t, err)
	check(6, 2)
	for i := 0; i < 2; i++ {
		_, err = repo.ReleaseBatchImageBalance(ctx, command("runway-video:failed", "release"))
		require.NoError(t, err)
	}
	check(8, 0)
	_, err = repo.ReleaseBatchImageBalance(ctx, command("runway-video:never-reserved", "release"))
	require.NoError(t, err)
	check(8, 0)
	t.Log("PostgreSQL: parallel idempotent hold/capture, failure refund and phantom-refund prevention passed")
}
