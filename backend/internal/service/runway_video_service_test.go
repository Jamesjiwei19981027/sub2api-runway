package service

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func runwayTestKey() *APIKey {
	groupID := int64(3)
	return &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, GroupID: &groupID, Quota: 10,
		Group: &Group{ID: groupID, Platform: PlatformRunway, RateMultiplier: 1,
			VideoModelPrices: map[string]map[string]float64{VideoPriceFamilyRunwaySeedance25: {"720p": 0.1}}}}
}

func TestRunwayAccountValidation(t *testing.T) {
	creds := map[string]any{"access_token": "test-only", "team_id": "test-team"}
	require.NoError(t, ValidateRunwayAccount(PlatformRunway, AccountTypeSession, creds))
	require.Error(t, ValidateRunwayAccount(PlatformRunway, AccountTypeAPIKey, creds))
	require.Error(t, ValidateRunwayAccount(PlatformOpenAI, AccountTypeSession, creds))
	require.Error(t, ValidateRunwayAccount(PlatformRunway, AccountTypeSession, map[string]any{"team_id": "test"}))
	require.Error(t, ValidateRunwayAccount(PlatformRunway, AccountTypeSession, map[string]any{"access_token": "test"}))
}

func TestRunwayDefaultResolutionAndIntegerDuration(t *testing.T) {
	req, err := ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"test"}`))
	require.NoError(t, err)
	require.Equal(t, "720p", req.Resolution)
	require.Equal(t, 5, req.DurationSeconds)
	_, err = ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"test","duration":5.8}`))
	require.Error(t, err)
	_, err = ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"test","resolution":"1080i"}`))
	require.Error(t, err)
	refReq, err := ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"@图片1 test","reference_images":["https://example.com/image.png"]}`))
	require.NoError(t, err)
	require.Len(t, refReq.ReferenceImages, 1)
	require.Equal(t, "https://example.com/image.png", refReq.ReferenceImages[0].URL)
	_, err = ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"test","reference_videos":["https://example.com/video.mp4"]}`))
	require.ErrorContains(t, err, "reference_videos")
	_, err = ParseRunwayRequest([]byte(`{"model":"seedance-2-5","prompt":"test","reference_audio":["https://example.com/audio.mp3"]}`))
	require.ErrorContains(t, err, "reference_audio")
}

func TestRunwayPriceUsesOverrideAndFallsBackToAutoCost(t *testing.T) {
	key := runwayTestKey()
	gateway := &OpenAIGatewayService{}
	req := RunwayCreateRequest{Model: RunwayModelSeedance25, DurationSeconds: 5, Resolution: "720p"}
	// 1. Explicit override in VideoModelPrices wins (flat 1.0x, no multiplier stacking).
	price, err := runwayPrice(gateway, context.Background(), key, req)
	require.NoError(t, err)
	require.InDelta(t, 0.5, price.TotalCost, 1e-9)
	require.InDelta(t, 0.5, price.ActualCost, 1e-9)
	require.InDelta(t, 1.0, price.Multiplier, 1e-9)

	// 2. Unconfigured valid resolution (1080p) automatically falls back to built-in auto-cost pricing
	// (default $100/10,000 credits * 1.30x = $1.30/100 credits; 68 credits/s * 5s = 340 credits => $4.42).
	req.Resolution = "1080p"
	priceAuto, err := runwayPrice(gateway, context.Background(), key, req)
	require.NoError(t, err)
	require.InDelta(t, 4.42, priceAuto.TotalCost, 1e-9)
	require.InDelta(t, 4.42, priceAuto.ActualCost, 1e-9)
	require.InDelta(t, 1.0, priceAuto.Multiplier, 1e-9)

	// 3. Invalid resolution still fails with ErrRunwayPricing.
	req.Resolution = "unsupported"
	_, err = runwayPrice(gateway, context.Background(), key, req)
	require.ErrorIs(t, err, ErrRunwayPricing)
}

func TestRunwaySeedance25FourKBilling(t *testing.T) {
	key := runwayTestKey()
	key.Group.VideoModelPrices = NormalizeVideoModelPrices(map[string]map[string]float64{
		VideoPriceFamilyRunwaySeedance25: {"480p": 0.05, "4K": 0.2},
	})
	req := RunwayCreateRequest{Model: RunwayModelSeedance25, DurationSeconds: 30, Resolution: "4k"}
	price, err := runwayPrice(&OpenAIGatewayService{}, context.Background(), key, req)
	require.NoError(t, err)
	require.InDelta(t, 6, price.ActualCost, 1e-9)
	req.Resolution = "unsupported"
	_, err = runwayPrice(&OpenAIGatewayService{}, context.Background(), key, req)
	require.ErrorIs(t, err, ErrRunwayPricing)
}

func TestRunwayKling4AutoCostOverrideAndAccountOptIn(t *testing.T) {
	key := runwayTestKey()
	gateway := &OpenAIGatewayService{}
	req := RunwayCreateRequest{Model: RunwayModelKling4, DurationSeconds: 3, Resolution: "720p"}
	// Without override: auto-cost calculates exact rounded integer credits first:
	// Kling 4.0 720p = 15.8 credits/s * 3s = 47.4 -> 47 credits * $1.30/100 = $0.611.
	autoPrice, err := runwayPrice(gateway, context.Background(), key, req)
	require.NoError(t, err)
	require.InDelta(t, 0.611, autoPrice.ActualCost, 1e-9)
	require.InDelta(t, 1.0, autoPrice.Multiplier, 1e-9)

	// With explicit override: flat per-second override wins immediately (3s * $0.20 = $0.60).
	key.Group.VideoModelPrices[VideoPriceFamilyRunwayKling4] = map[string]float64{"720p": 0.2}
	price, err := runwayPrice(gateway, context.Background(), key, req)
	require.NoError(t, err)
	require.InDelta(t, 0.6, price.ActualCost, 1e-9)

	account := &Account{Platform: PlatformRunway, Type: AccountTypeSession}
	require.False(t, account.IsModelSupported(RunwayModelKling4))
	account.Credentials = map[string]any{"model_mapping": map[string]any{RunwayModelKling4: RunwayModelKling4}}
	require.True(t, account.IsModelSupported(RunwayModelKling4))
	require.False(t, account.IsModelSupported(RunwayModelSeedance25))
}

func TestRunwaySafeSnapshotContainsNoCredentials(t *testing.T) {
	key := runwayTestKey()
	key.Key = "secret-client-key"
	key.User.Email = "private-user@example.com"
	key.Group.Description = "private-description"
	snapshot := runwaySafeKey(key)
	data, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.NotContains(t, string(data), "secret-client-key")
	require.NotContains(t, string(data), "private-user")
	require.NotContains(t, string(data), "private-description")
}

func TestRunwayTaskLookupAfterRestartScopesOwnership(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	key := runwayTestKey()
	job := &RunwayVideoJob{ID: "runway:one", UserID: 1, APIKeyID: 2, GroupID: 3, Status: "running"}
	payload, _ := json.Marshal(job)
	query := regexp.QuoteMeta("SELECT payload,lease_id FROM runway_video_tasks WHERE id=$1 AND user_id=$2 AND api_key_id=$3 AND group_id=$4")
	mock.ExpectQuery(query).WithArgs("runway:one", int64(1), int64(2), int64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"payload", "lease_id"}).AddRow(payload, "lease"))
	restarted := &RunwayVideoService{db: db}
	got, err := restarted.Find(context.Background(), key, "runway:one")
	require.NoError(t, err)
	require.Equal(t, job.ID, got.ID)
	key.UserID = 99
	mock.ExpectQuery(query).WithArgs("runway:one", int64(99), int64(2), int64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"payload", "lease_id"}))
	_, err = restarted.Find(context.Background(), key, "one")
	require.ErrorIs(t, err, ErrRunwayTaskNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRunwayIdempotencyReturnsOriginalTask(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	body := []byte(`{"model":"seedance-2-5","prompt":"test"}`)
	req, err := ParseRunwayRequest(body)
	require.NoError(t, err)
	canonical, _ := json.Marshal(req)
	job := &RunwayVideoJob{ID: "runway:original", GroupID: 3, RequestHash: HashUsageRequestPayload(canonical)}
	payload, _ := json.Marshal(job)
	mock.ExpectQuery("SELECT payload,lease_id").
		WithArgs(int64(1), int64(2), HashUsageRequestPayload([]byte("retry-key"))).
		WillReturnRows(sqlmock.NewRows([]string{"payload", "lease_id"}).AddRow(payload, "lease"))
	service := &RunwayVideoService{db: db}
	got, err := service.Create(context.Background(), runwayTestKey(), body, "retry-key")
	require.NoError(t, err)
	require.Equal(t, "runway:original", got.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRunwayPendingTasksCountAgainstKeyQuota(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT quota,quota_used").WithArgs(int64(2), int64(1)).WillReturnRows(
		sqlmock.NewRows([]string{"quota", "quota_used", "rl5", "rl1", "rl7", "u5", "u1", "u7", "w5", "w1", "w7", "group_id", "status"}).
			AddRow(1.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, nil, nil, nil, int64(3), "active"))
	mock.ExpectQuery("SELECT request_hash,group_id").WithArgs(int64(1), int64(2), "idem").WillReturnRows(sqlmock.NewRows([]string{"request_hash", "group_id"}))
	mock.ExpectQuery("SELECT COALESCE").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"pending"}).AddRow(0.8))
	mock.ExpectRollback()
	service := &RunwayVideoService{db: db}
	_, err = service.insert(context.Background(), &RunwayVideoJob{UserID: 1, APIKeyID: 2, GroupID: 3, Price: RunwayPriceSnapshot{ActualCost: 0.5}}, "idem")
	require.ErrorIs(t, err, ErrAPIKeyQuotaExhausted)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRunwayUncertainSubmissionDoesNotResubmit(t *testing.T) {
	service := &RunwayVideoService{}
	job := &RunwayVideoJob{Status: "submitting"}
	require.NoError(t, service.advance(context.Background(), job))
	require.Equal(t, "submission_unknown", job.Status)
	require.False(t, job.Settled)
}

func TestRunwayPrepaidUsageDoesNotDebitBalanceTwice(t *testing.T) {
	key := runwayTestKey()
	params := &postUsageBillingParams{BalancePrepaid: true, Cost: &CostBreakdown{TotalCost: 0.5, ActualCost: 0.5},
		User: key.User, APIKey: key, Account: &Account{ID: 4, Platform: PlatformRunway, Type: AccountTypeSession},
		APIKeyService: &APIKeyService{}}
	cmd := buildUsageBillingCommand("runway:one", nil, params)
	require.Zero(t, cmd.BalanceCost)
	require.InDelta(t, 0.5, cmd.APIKeyQuotaCost, 1e-9)
}

func TestRunwayPriceSnapshotSurvivesPricingChange(t *testing.T) {
	usage := &openAIRecordUsageLogRepoStub{inserted: true}
	billing := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: false}}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	key := runwayTestKey()
	key.Group.VideoModelPrices[VideoPriceFamilyRunwaySeedance25]["720p"] = 100
	account := &Account{ID: 4, Platform: PlatformRunway, Type: AccountTypeSession}
	err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		APIKey: key, User: key.User, Account: account, APIKeyService: &APIKeyService{},
		RunwaySettlement: &RunwayPriceSnapshot{TotalCost: 0.5, ActualCost: 0.25, Multiplier: 0.5},
		Result: &OpenAIForwardResult{RequestID: "runway:one", ResponseID: "runway:one", Model: RunwayModelSeedance25,
			BillingModel: RunwayModelSeedance25, VideoCount: 1, VideoResolution: "4k", VideoDurationSeconds: 30, Duration: time.Minute},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.25, usage.lastLog.ActualCost, 1e-9)
	require.NotNil(t, usage.lastLog.VideoResolution)
	require.Equal(t, "4k", *usage.lastLog.VideoResolution)
	require.NotNil(t, usage.lastLog.VideoDurationSeconds)
	require.Equal(t, 30, *usage.lastLog.VideoDurationSeconds)
	require.Zero(t, billing.lastCmd.BalanceCost)
	require.Equal(t, "runway:one", billing.lastCmd.RequestID)
	require.InDelta(t, 0.25, billing.lastCmd.APIKeyQuotaCost, 1e-9)
}

func TestRunwayOutputHiddenUntilSettlement(t *testing.T) {
	job := &RunwayVideoJob{Status: "succeeded", Task: RunwayTask{VideoURL: "https://example.com/video"}}
	_, visible := job.Public()["video_url"]
	require.False(t, visible)
	job.Settled = true
	require.Equal(t, job.Task.VideoURL, job.Public()["video_url"])
}

type runwayCreateBillingStub struct {
	UsageBillingRepository
	holds    []*BatchImageBalanceHoldCommand
	releases []*BatchImageBalanceHoldCommand
}

func (b *runwayCreateBillingStub) ReserveBatchImageBalance(_ context.Context, cmd *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	b.holds = append(b.holds, cmd)
	return &BatchImageBalanceHoldResult{Applied: true}, nil
}

func (b *runwayCreateBillingStub) ReleaseBatchImageBalance(_ context.Context, cmd *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	b.releases = append(b.releases, cmd)
	return &BatchImageBalanceHoldResult{Applied: true}, nil
}

type runwaySequenceAdapter struct {
	calls []string
	fn    func(session RunwaySession, req RunwayCreateRequest) (RunwayTask, error)
}

func (a *runwaySequenceAdapter) CreateTask(_ context.Context, session RunwaySession, req RunwayCreateRequest) (RunwayTask, error) {
	a.calls = append(a.calls, session.TeamID)
	return a.fn(session, req)
}
func (a *runwaySequenceAdapter) GetTask(_ context.Context, _ RunwaySession, _ string) (RunwayTask, error) {
	return RunwayTask{}, nil
}
func (a *runwaySequenceAdapter) DeleteTask(_ context.Context, _ RunwaySession, _ string) error {
	return nil
}
func (a *runwaySequenceAdapter) GetCredits(_ context.Context, _ RunwaySession) (int, error) {
	return 0, nil
}

func TestRunwayRound2CreditWatermarkNegativeCreditsAndFailoverPolicy(t *testing.T) {
	// 1. Negative cached credits clamp to 0 (found=true), never treated as unknown.
	negAcc := &Account{
		ID: 11,
		Extra: map[string]any{
			RunwayMetadataExtraKey: map[string]any{"credits_remaining": float64(-25)},
		},
	}
	credits, found := runwayAccountCachedCredits(negAcc)
	require.True(t, found)
	require.Equal(t, 0, credits)

	// 2. Failover predicate only triggers on non-ambiguous, non-policy account errors.
	_, isInsuff, ok := shouldFailoverRunwayAccount(&RunwayHTTPError{Stage: "submit_task", Status: http.StatusBadRequest, InsufficientCredits: true})
	require.True(t, ok)
	require.True(t, isInsuff)

	reason, _, ok := shouldFailoverRunwayAccount(&RunwayHTTPError{Stage: "workspace_cooldown", Status: http.StatusTooManyRequests})
	require.True(t, ok)
	require.Equal(t, "workspace_cooldown", reason)

	reason, _, ok = shouldFailoverRunwayAccount(&RunwayHTTPError{Stage: "create_session", Status: http.StatusUnauthorized})
	require.True(t, ok)
	require.Equal(t, "upstream_auth_failed", reason)

	_, _, ok = shouldFailoverRunwayAccount(&RunwayHTTPError{Stage: "submit_task", Status: http.StatusBadGateway, Ambiguous: true})
	require.False(t, ok)
	_, _, ok = shouldFailoverRunwayAccount(&RunwayHTTPError{Stage: "submit_task", Status: http.StatusBadRequest, PolicyViolation: true, InsufficientCredits: true})
	require.False(t, ok)
	_, _, ok = shouldFailoverRunwayAccount(&RunwayHTTPError{Stage: "submit_task", Status: http.StatusBadRequest, UpstreamCode: "validation_error"})
	require.False(t, ok)
	_, _, ok = shouldFailoverRunwayAccount(&RunwayHTTPError{Stage: "image_fetch", Status: http.StatusBadGateway})
	require.False(t, ok)

	// 3. Per-account insufficient-credit watermark blocks >= failedCredits, allows smaller tasks,
	// and invalidates immediately when metadata updated_at advances after the failure.
	svc := &RunwayVideoService{}
	acc := &Account{ID: 77}
	svc.recordAccountInsufficientCredits(77, 1020)
	require.True(t, svc.isAccountRecentlyInsufficientFor(acc, 1020))
	require.True(t, svc.isAccountRecentlyInsufficientFor(acc, 2040))
	require.False(t, svc.isAccountRecentlyInsufficientFor(acc, 150))

	refreshedAcc := &Account{
		ID: 77,
		Extra: map[string]any{
			RunwayMetadataExtraKey: map[string]any{
				"credits_remaining": 5000,
				"updated_at":        time.Now().UTC().Add(2 * time.Second).Unix(),
			},
		},
	}
	require.False(t, svc.isAccountRecentlyInsufficientFor(refreshedAcc, 1020))
}

func TestRunwayRound2CreateFailoverUpdatesAccountIDAndInlineReleasesOnReject(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)

	// Scenario A: Account 10 fails with insufficient_credits -> failover to Account 20,
	// persisting account_id=20 atomically with 300s lease and recording Account 10 watermark.
	t.Run("failover_updates_account_id_and_watermark", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		acc1 := runwaySchedulerFixture(3)
		acc1.ID = 10
		acc1.Credentials["team_id"] = "team-10"
		acc2 := runwaySchedulerFixture(3)
		acc2.ID = 20
		acc2.Credentials["team_id"] = "team-20"

		billingStub := &runwayCreateBillingStub{}
		gateway := &OpenAIGatewayService{
			cfg:                 &config.Config{},
			accountRepo:         schedulerTestOpenAIAccountRepo{accounts: []Account{acc1, acc2}},
			cache:               &schedulerTestGatewayCache{},
			concurrencyService:  NewConcurrencyService(schedulerTestConcurrencyCache{}),
			usageBillingRepo:    billingStub,
			billingCacheService: &BillingCacheService{},
		}
		svc := &RunwayVideoService{db: db, gateway: gateway}

		// Idempotency lookup miss
		mock.ExpectQuery("SELECT payload,lease_id").WillReturnRows(sqlmock.NewRows([]string{"payload", "lease_id"}))
		// insert() transaction
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT quota,quota_used").WillReturnRows(
			sqlmock.NewRows([]string{"quota", "quota_used", "rl5", "rl1", "rl7", "u5", "u1", "u7", "w5", "w1", "w7", "group_id", "status"}).
				AddRow(100.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, nil, nil, nil, int64(3), "active"))
		mock.ExpectQuery("SELECT request_hash,group_id").WillReturnRows(sqlmock.NewRows([]string{"request_hash", "group_id"}))
		mock.ExpectQuery("SELECT COALESCE").WillReturnRows(sqlmock.NewRows([]string{"pending"}).AddRow(0.0))
		mock.ExpectExec("INSERT INTO runway_video_tasks").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()

		// Initial submitting saveWithLease (account_id=10, lease=300s)
		mock.ExpectExec("UPDATE runway_video_tasks SET status=\\$2,settled=\\$3,account_id=\\$4,payload=\\$5").
			WithArgs(sqlmock.AnyArg(), "submitting", false, int64(10), sqlmock.AnyArg(), sqlmock.AnyArg(), int64(300), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		// Failover saveWithLease (account_id=20, lease=300s)
		mock.ExpectExec("UPDATE runway_video_tasks SET status=\\$2,settled=\\$3,account_id=\\$4,payload=\\$5").
			WithArgs(sqlmock.AnyArg(), "submitting", false, int64(20), sqlmock.AnyArg(), sqlmock.AnyArg(), int64(300), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		// Final queued save (account_id=20)
		mock.ExpectExec("UPDATE runway_video_tasks SET status=\\$2,settled=\\$3,account_id=\\$4,payload=\\$5").
			WithArgs(sqlmock.AnyArg(), "queued", false, int64(20), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))

		oldAdapter := defaultRunwayAdapter
		defer func() { defaultRunwayAdapter = oldAdapter }()
		seqAdapter := &runwaySequenceAdapter{
			fn: func(session RunwaySession, _ RunwayCreateRequest) (RunwayTask, error) {
				if session.TeamID == "team-10" {
					return RunwayTask{}, &RunwayHTTPError{
						Stage:               "submit_task",
						Status:              http.StatusBadRequest,
						InsufficientCredits: true,
						UpstreamCode:        "insufficient_credits",
						UpstreamMessage:     "Insufficient plan credits",
					}
				}
				return RunwayTask{ID: "up-20", Status: "queued", Model: RunwayModelSeedance25, DurationSeconds: 5}, nil
			},
		}
		SetRunwayAdapter(seqAdapter)

		job, err := svc.Create(context.Background(), runwayTestKey(), []byte(`{"model":"seedance-2-5","prompt":"waves","duration":5,"resolution":"720p"}`), "failover-test-1")
		require.NoError(t, err)
		require.Equal(t, int64(20), job.AccountID)
		require.Equal(t, "up-20", job.UpstreamID)
		require.Equal(t, "queued", job.Status)
		require.Equal(t, []string{"team-10", "team-20"}, seqAdapter.calls)
		require.Len(t, billingStub.holds, 1)
		require.Empty(t, billingStub.releases)
		require.True(t, svc.isAccountRecentlyInsufficientFor(&acc1, 150))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	// Scenario B: Non-ambiguous 400 validation error immediately releases balance hold and marks Settled=true.
	t.Run("validation_400_releases_hold_inline", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close()

		acc := runwaySchedulerFixture(3)
		acc.ID = 30
		billingStub := &runwayCreateBillingStub{}
		gateway := &OpenAIGatewayService{
			cfg:                 &config.Config{},
			accountRepo:         schedulerTestOpenAIAccountRepo{accounts: []Account{acc}},
			cache:               &schedulerTestGatewayCache{},
			concurrencyService:  NewConcurrencyService(schedulerTestConcurrencyCache{}),
			usageBillingRepo:    billingStub,
			billingCacheService: &BillingCacheService{},
		}
		svc := &RunwayVideoService{db: db, gateway: gateway}

		mock.ExpectQuery("SELECT payload,lease_id").WillReturnRows(sqlmock.NewRows([]string{"payload", "lease_id"}))
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT quota,quota_used").WillReturnRows(
			sqlmock.NewRows([]string{"quota", "quota_used", "rl5", "rl1", "rl7", "u5", "u1", "u7", "w5", "w1", "w7", "group_id", "status"}).
				AddRow(100.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, nil, nil, nil, int64(3), "active"))
		mock.ExpectQuery("SELECT request_hash,group_id").WillReturnRows(sqlmock.NewRows([]string{"request_hash", "group_id"}))
		mock.ExpectQuery("SELECT COALESCE").WillReturnRows(sqlmock.NewRows([]string{"pending"}).AddRow(0.0))
		mock.ExpectExec("INSERT INTO runway_video_tasks").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit()
		mock.ExpectExec("UPDATE runway_video_tasks SET status=\\$2,settled=\\$3,account_id=\\$4,payload=\\$5").
			WithArgs(sqlmock.AnyArg(), "submitting", false, int64(30), sqlmock.AnyArg(), sqlmock.AnyArg(), int64(300), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("UPDATE runway_video_tasks SET status=\\$2,settled=\\$3,account_id=\\$4,payload=\\$5").
			WithArgs(sqlmock.AnyArg(), "failed", true, int64(30), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))

		oldAdapter := defaultRunwayAdapter
		defer func() { defaultRunwayAdapter = oldAdapter }()
		SetRunwayAdapter(&runwaySequenceAdapter{
			fn: func(_ RunwaySession, _ RunwayCreateRequest) (RunwayTask, error) {
				return RunwayTask{}, &RunwayHTTPError{
					Stage:           "submit_task",
					Status:          http.StatusBadRequest,
					UpstreamCode:    "validation_error",
					UpstreamMessage: "options.duration: invalid",
				}
			},
		})

		job, err := svc.Create(context.Background(), runwayTestKey(), []byte(`{"model":"seedance-2-5","prompt":"waves","duration":5,"resolution":"720p"}`), "inline-release-1")
		require.NoError(t, err)
		require.Equal(t, "failed", job.Status)
		require.True(t, job.Settled, "non-ambiguous 400 rejection must release hold inline")
		require.Len(t, billingStub.holds, 1)
		require.Len(t, billingStub.releases, 1)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	// Scenario C: selectEligibleRunwayAccount skips low-credit + missing-token accounts and picks healthy sibling,
	// or returns ErrRunwayInsufficientCredits when all accounts have insufficient cached credits.
	t.Run("select_skips_bad_siblings_and_reports_insufficient_credits", func(t *testing.T) {
		lowCreditAcc := runwaySchedulerFixture(3)
		lowCreditAcc.ID = 41
		lowCreditAcc.Extra = map[string]any{RunwayMetadataExtraKey: map[string]any{"credits_remaining": 100}}

		expiredAcc := runwaySchedulerFixture(3)
		expiredAcc.ID = 42
		delete(expiredAcc.Credentials, "access_token")

		healthyAcc := runwaySchedulerFixture(3)
		healthyAcc.ID = 43
		healthyAcc.Extra = map[string]any{RunwayMetadataExtraKey: map[string]any{"credits_remaining": 5000}}

		gateway := &OpenAIGatewayService{
			cfg:                &config.Config{},
			accountRepo:        schedulerTestOpenAIAccountRepo{accounts: []Account{lowCreditAcc, expiredAcc, healthyAcc}},
			cache:              &schedulerTestGatewayCache{},
			concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
		}
		svc := &RunwayVideoService{gateway: gateway}
		key := runwayTestKey()
		req := RunwayCreateRequest{Model: RunwayModelSeedance25, DurationSeconds: 15, Resolution: "1080p"}

		sel, err := svc.selectEligibleRunwayAccount(context.Background(), key, req, 1020, map[int64]struct{}{})
		require.NoError(t, err)
		require.Equal(t, int64(43), sel.Account.ID)
		if sel.ReleaseFunc != nil {
			sel.ReleaseFunc()
		}

		// When only low-credit account exists -> ErrRunwayInsufficientCredits
		gatewayLowOnly := &OpenAIGatewayService{
			cfg:                &config.Config{},
			accountRepo:        schedulerTestOpenAIAccountRepo{accounts: []Account{lowCreditAcc}},
			cache:              &schedulerTestGatewayCache{},
			concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
		}
		svcLowOnly := &RunwayVideoService{gateway: gatewayLowOnly}
		_, err = svcLowOnly.selectEligibleRunwayAccount(context.Background(), key, req, 1020, map[int64]struct{}{})
		require.ErrorIs(t, err, ErrRunwayInsufficientCredits)
	})
}
