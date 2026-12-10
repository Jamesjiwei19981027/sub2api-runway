package service

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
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

func TestRunwayPriceRequiresExplicitResolution(t *testing.T) {
	key := runwayTestKey()
	gateway := &OpenAIGatewayService{}
	req := RunwayCreateRequest{Model: RunwayModelSeedance25, DurationSeconds: 5, Resolution: "720p"}
	price, err := runwayPrice(gateway, context.Background(), key, req)
	require.NoError(t, err)
	require.InDelta(t, 0.5, price.TotalCost, 1e-9)
	req.Resolution = "1080p"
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

func TestRunwayKling4RequiresItsOwnPriceAndAccountOptIn(t *testing.T) {
	key := runwayTestKey()
	gateway := &OpenAIGatewayService{}
	req := RunwayCreateRequest{Model: RunwayModelKling4, DurationSeconds: 3, Resolution: "720p"}
	_, err := runwayPrice(gateway, context.Background(), key, req)
	require.ErrorIs(t, err, ErrRunwayPricing)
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
