package service

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func runwaySchedulerFixture(groupID int64) Account {
	return Account{
		ID: 5, Platform: PlatformRunway, Type: AccountTypeSession,
		Status: StatusActive, Schedulable: true, Concurrency: 1,
		GroupIDs: []int64{groupID},
		Credentials: map[string]any{
			"access_token":        "fixture-full-runway-token",
			"team_id":             "fixture-workspace",
			"openai_capabilities": []any{"runway"},
			"model_mapping":       map[string]any{RunwayModelSeedance25: RunwayModelSeedance25},
		},
	}
}

func TestRunwaySchedulerMetadataSelection(t *testing.T) {
	for _, mode := range []struct {
		name                string
		advanced, loadBatch bool
	}{
		{name: "legacy"}, {name: "legacy_batch", loadBatch: true}, {name: "advanced", advanced: true, loadBatch: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			resetOpenAIAdvancedSchedulerSettingCacheForTest()
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			groupID := int64(4)
			full := runwaySchedulerFixture(groupID)
			metadata := full
			metadata.Credentials = map[string]any{
				"openai_capabilities": []any{"runway"},
				"model_mapping":       map[string]any{RunwayModelSeedance25: RunwayModelSeedance25},
			}
			cfg := &config.Config{}
			cfg.Gateway.Scheduling.LoadBatchEnabled = mode.loadBatch
			snapshot := &SchedulerSnapshotService{cfg: cfg, cache: &openAISnapshotCacheStub{
				snapshotAccounts: []*Account{&metadata}, accountsByID: map[int64]*Account{full.ID: &full},
			}}
			gateway := &OpenAIGatewayService{cfg: cfg, schedulerSnapshot: snapshot,
				accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{full}},
				cache:       &schedulerTestGatewayCache{}, concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
			}
			if mode.advanced {
				gateway.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService("true")
			}
			selection, _, err := gateway.SelectAccountWithSchedulerForCapability(context.Background(), &groupID, "", "", RunwayModelSeedance25, nil,
				OpenAIUpstreamTransportHTTPSSE, OpenAIEndpointCapabilityRunway, false, false, false, PlatformRunway)
			require.NoError(t, err)
			require.NotNil(t, selection)
			require.True(t, selection.Acquired)
			require.Equal(t, full.ID, selection.Account.ID)
			require.Equal(t, "fixture-full-runway-token", selection.Account.GetCredential("access_token"), "credentials must be hydrated only after admission")
			if selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
		})
	}
}

func TestRunwayCreateRejectsMissingHydratedTokenBeforeHold(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery("SELECT payload,lease_id").WillReturnRows(sqlmock.NewRows([]string{"payload", "lease_id"}))
	account := runwaySchedulerFixture(3)
	delete(account.Credentials, "access_token")
	cfg := &config.Config{}
	gateway := &OpenAIGatewayService{cfg: cfg, accountRepo: schedulerTestOpenAIAccountRepo{accounts: []Account{account}},
		cache: &schedulerTestGatewayCache{}, concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{}),
	}
	service := &RunwayVideoService{db: db, gateway: gateway}
	_, err = service.Create(context.Background(), runwayTestKey(), []byte(`{"model":"seedance-2-5","prompt":"fixture","duration":5,"resolution":"720p"}`), "missing-token-fixture")
	require.ErrorContains(t, err, "Runway access_token is required")
	require.NoError(t, mock.ExpectationsWereMet(), "invalid credentials must be rejected before inserting a task or reserving money")
}
