package service

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Opt-in integration test; each invocation owns an isolated temporary schema.
func TestRunwayPostgresAdmissionAndRecovery(t *testing.T) {
	dsn := os.Getenv("RUNWAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set RUNWAY_TEST_DATABASE_URL for PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer admin.Close()
	schema := "runway_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	_, err = db.ExecContext(ctx, `CREATE TABLE api_keys (
 id BIGINT PRIMARY KEY,user_id BIGINT,group_id BIGINT,status TEXT,deleted_at TIMESTAMPTZ,
 quota NUMERIC NOT NULL DEFAULT 0,quota_used NUMERIC NOT NULL DEFAULT 0,
 rate_limit_5h NUMERIC NOT NULL DEFAULT 0,rate_limit_1d NUMERIC NOT NULL DEFAULT 0,rate_limit_7d NUMERIC NOT NULL DEFAULT 0,
 usage_5h NUMERIC NOT NULL DEFAULT 0,usage_1d NUMERIC NOT NULL DEFAULT 0,usage_7d NUMERIC NOT NULL DEFAULT 0,
 window_5h_start TIMESTAMPTZ,window_1d_start TIMESTAMPTZ,window_7d_start TIMESTAMPTZ);
 INSERT INTO api_keys (id,user_id,group_id,status,quota) VALUES (2,1,3,'active',1);`)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/253_runway_video_tasks.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	svc := &RunwayVideoService{db: db}
	var winners atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job := &RunwayVideoJob{ID: RunwayTaskKey(uuid.NewString()), UserID: 1, APIKeyID: 2, GroupID: 3,
				AccountID: 4, Status: "preparing", RequestHash: "same-request", Lease: uuid.NewString(),
				CreatedAt: time.Now().UTC(), Price: RunwayPriceSnapshot{ActualCost: 0.6}}
			created, insertErr := svc.insert(ctx, job, "same-idempotency-key")
			if created {
				winners.Add(1)
			}
			errs <- insertErr
		}()
	}
	wg.Wait()
	close(errs)
	for insertErr := range errs {
		require.NoError(t, insertErr)
	}
	require.Equal(t, int32(1), winners.Load(), "concurrent retries must admit one task")
	job, err := svc.load(ctx, "user_id=$1 AND api_key_id=$2 AND idempotency_hash=$3", int64(1), int64(2), "same-idempotency-key")
	require.NoError(t, err)
	require.InDelta(t, 0.6, job.Price.ActualCost, 1e-9)
	wrongKey := runwayTestKey()
	wrongKey.UserID = 99
	_, err = svc.Find(ctx, wrongKey, job.ID)
	require.ErrorIs(t, err, ErrRunwayTaskNotFound)
	conflict := *job
	conflict.ID = RunwayTaskKey(uuid.NewString())
	conflict.RequestHash = "changed"
	_, err = svc.insert(ctx, &conflict, "same-idempotency-key")
	require.ErrorIs(t, err, ErrUsageBillingRequestConflict)
	extra := *job
	extra.ID = RunwayTaskKey(uuid.NewString())
	_, err = svc.insert(ctx, &extra, "new-key")
	require.ErrorIs(t, err, ErrAPIKeyQuotaExhausted)
	// Simulate restart after a POST began: recover exactly once into manual
	// reconciliation, without issuing another upstream create or refund.
	job.Status = "submitting"
	require.NoError(t, svc.save(ctx, job, -time.Second))
	restarted := &RunwayVideoService{db: db}
	require.True(t, restarted.processNext(ctx))
	recovered, err := restarted.load(ctx, "id=$1", job.ID)
	require.NoError(t, err)
	require.Equal(t, "submission_unknown", recovered.Status)
	require.False(t, recovered.Settled)
	require.False(t, restarted.processNext(ctx))
	_, err = restarted.Reconcile(ctx, 4, job.ID, "attach", "upstream-task-1")
	require.NoError(t, err)
	recovered, err = restarted.load(ctx, "id=$1", job.ID)
	require.NoError(t, err)
	require.Equal(t, "running", recovered.Status)
	require.Equal(t, "upstream-task-1", recovered.UpstreamID)

	// The worker completes and bills without any client GET. Losing the final
	// task save and replaying settlement must not debit the wallet again.
	usage := &openAIRecordUsageLogRepoStub{inserted: true}
	billing := &runwayWorkerBillingStub{seen: map[string]bool{}}
	gateway := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	gateway.accountRepo = &openAIRecordUsageAccountRepoStub{account: &Account{ID: 4, Platform: PlatformRunway, Type: AccountTypeSession}}
	restarted.gateway = gateway
	restarted.keys = &APIKeyService{}
	oldAdapter := defaultRunwayAdapter
	defer func() { defaultRunwayAdapter = oldAdapter }()
	SetRunwayAdapter(&fakeRunwayAdapter{task: RunwayTask{ID: "upstream-task-1", Status: "succeeded", DurationSeconds: 5, VideoURL: "https://example.com/local-test.mp4"}})
	recovered.KeySnapshot = runwaySafeKey(runwayTestKey())
	recovered.Duration = 5
	recovered.Model = RunwayModelSeedance25
	recovered.Resolution = "720p"
	recovered.Price.TotalCost = 0.6
	recovered.Price.Multiplier = 1
	require.NoError(t, restarted.save(ctx, recovered, -time.Second))
	require.True(t, restarted.processNext(ctx))
	settled, err := restarted.load(ctx, "id=$1", job.ID)
	require.NoError(t, err)
	require.True(t, settled.Settled)
	require.Equal(t, "succeeded", settled.Status)
	require.InDelta(t, 0.6, usage.lastLog.ActualCost, 1e-9)
	require.Len(t, billing.captures, 1)
	require.Zero(t, billing.commands[0].BalanceCost)
	require.False(t, restarted.processNext(ctx))
	// Simulate a crash after idempotent billing but before saving settled=true.
	settled.Settled = false
	require.NoError(t, restarted.save(ctx, settled, -time.Second))
	require.True(t, restarted.processNext(ctx))
	require.Len(t, billing.seen, 2, "capture and usage must each have only one durable identity")
	// A job interrupted before submission safely refunds in the background.
	_, err = db.ExecContext(ctx, "UPDATE api_keys SET quota=10 WHERE id=2")
	require.NoError(t, err)
	unsubmitted := *recovered
	unsubmitted.ID = RunwayTaskKey(uuid.NewString())
	unsubmitted.Status = "preparing"
	unsubmitted.UpstreamID = ""
	unsubmitted.Settled = false
	unsubmitted.Lease = uuid.NewString()
	created, err := restarted.insert(ctx, &unsubmitted, "interrupted-before-submit")
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, restarted.save(ctx, &unsubmitted, -time.Second))
	require.True(t, restarted.processNext(ctx))
	refunded, err := restarted.load(ctx, "id=$1", unsubmitted.ID)
	require.NoError(t, err)
	require.True(t, refunded.Settled)
	require.Equal(t, "failed", refunded.Status)
	require.Len(t, billing.releases, 1)
	t.Log("PostgreSQL: concurrent admission, JSONB persistence, ownership, quotas, restart and reconciliation passed")
}

type runwayWorkerBillingStub struct {
	UsageBillingRepository
	seen               map[string]bool
	captures, releases []*BatchImageBalanceHoldCommand
	commands           []*UsageBillingCommand
}

func (b *runwayWorkerBillingStub) Apply(_ context.Context, cmd *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	b.commands = append(b.commands, cmd)
	applied := !b.seen[cmd.RequestID]
	b.seen[cmd.RequestID] = true
	return &UsageBillingApplyResult{Applied: applied}, nil
}

func (b *runwayWorkerBillingStub) CaptureBatchImageBalance(_ context.Context, cmd *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	b.captures = append(b.captures, cmd)
	applied := !b.seen[cmd.RequestID]
	b.seen[cmd.RequestID] = true
	return &BatchImageBalanceHoldResult{Applied: applied}, nil
}

func (b *runwayWorkerBillingStub) ReleaseBatchImageBalance(_ context.Context, cmd *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	b.releases = append(b.releases, cmd)
	applied := !b.seen[cmd.RequestID]
	b.seen[cmd.RequestID] = true
	return &BatchImageBalanceHoldResult{Applied: applied}, nil
}
