//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestRunwaySchedulerMetadataAndHydration(t *testing.T) {
	account := service.Account{
		ID: 5, Name: "runway-fixture", Platform: service.PlatformRunway,
		Type: service.AccountTypeSession, Status: service.StatusActive,
		Schedulable: true, Concurrency: 1, GroupIDs: []int64{4},
		Credentials: map[string]any{
			"access_token":        "fixture-runway-token-do-not-project",
			"team_id":             "fixture-workspace",
			"openai_capabilities": []any{"runway"},
			"model_mapping":       map[string]any{"seedance-2-5": "seedance-2-5"},
		},
	}
	require.True(t, account.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityRunway))
	projected := buildSchedulerMetadataAccount(account)
	require.NotContains(t, projected.Credentials, "access_token")
	require.True(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityRunway),
		"candidate metadata must remain eligible after secret credentials are stripped")
	payload, err := json.Marshal(projected)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "fixture-runway-token-do-not-project")

	ctx := context.Background()
	cache := newSchedulerCacheUnit(t)
	bucket := service.SchedulerBucket{GroupID: 4, Platform: service.PlatformRunway, Mode: service.SchedulerModeSingle}
	writeToken, err := cache.CaptureBucketWriteToken(ctx, bucket)
	require.NoError(t, err)
	require.NoError(t, cache.SetSnapshot(ctx, bucket, writeToken, []service.Account{account}))
	accounts, hit, err := cache.GetSnapshot(ctx, bucket)
	require.NoError(t, err)
	require.True(t, hit)
	require.Len(t, accounts, 1)
	require.True(t, accounts[0].SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityRunway))
	require.Empty(t, accounts[0].GetCredential("access_token"))
	full, err := cache.GetAccount(ctx, account.ID)
	require.NoError(t, err)
	require.NotNil(t, full)
	require.Equal(t, account.GetCredential("access_token"), full.GetCredential("access_token"),
		"selected account hydration must still retrieve the real credential")
}
