package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

type newAPIProbeUsageStatsStub struct {
	mu    sync.Mutex
	stats *usagestats.UsageStats
	err   error
	calls int
}

func (s *newAPIProbeUsageStatsStub) GetAccountStatsAggregated(_ context.Context, _ int64, _, _ time.Time) (*usagestats.UsageStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	if s.stats == nil {
		return &usagestats.UsageStats{}, nil
	}
	cp := *s.stats
	return &cp, nil
}

type routedProbeHTTPStub struct {
	mu      sync.Mutex
	handler func(req *http.Request) (*http.Response, error)
	urls    []string
	uas     []string
}

func (u *routedProbeHTTPStub) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.mu.Lock()
	u.urls = append(u.urls, req.URL.String())
	u.uas = append(u.uas, req.Header.Get("User-Agent"))
	h := u.handler
	u.mu.Unlock()
	return h(req)
}

func (u *routedProbeHTTPStub) DoWithTLS(req *http.Request, proxyURL string, accountID int64, accountConcurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, accountConcurrency)
}

func jsonHTTPResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestUpstreamBillingProbe_NewAPIUsageDelta_AnchorThenSyncsAndFiresCallback(t *testing.T) {
	repo := &upstreamBillingProbeAccountRepo{}
	initialRate := 0.052
	acc := &Account{
		ID:             101,
		Name:           "juxing-plus3",
		Platform:       PlatformOpenAI,
		Type:           AccountTypeAPIKey,
		Status:         StatusActive,
		Schedulable:    true,
		RateMultiplier: &initialRate,
		Credentials: map[string]any{
			"api_key":  "sk-test-newapi",
			"base_url": "https://token.stellaisle.com/v1",
		},
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
		},
	}
	require.NoError(t, repo.Create(context.Background(), acc))

	usedQuota := 500000.0 // $1.00 initial
	httpStub := &routedProbeHTTPStub{
		handler: func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/v1/sub2api/billing":
				return jsonHTTPResp(http.StatusNotFound, `{"error":{"message":"Invalid URL"}}`), nil
			case "/api/usage/token":
				require.NotEmpty(t, req.Header.Get("User-Agent"))
				return jsonHTTPResp(http.StatusOK, fmt.Sprintf(
					`{"code":true,"data":{"name":"plus3 测试","total_used":%.0f,"unlimited_quota":true,"user_quota":{"total_available":100000000,"total_used":1000000}},"message":"ok"}`,
					usedQuota,
				)), nil
			default:
				return jsonHTTPResp(http.StatusNotFound, `{}`), nil
			}
		},
	}
	usageStub := &newAPIProbeUsageStatsStub{}

	testSvc := NewAccountTestService(repo, nil, nil, nil, nil, httpStub, &config.Config{}, nil)
	svc := NewUpstreamBillingProbeService(repo, testSvc, nil)
	svc.SetUsageLogRepo(usageStub)

	now := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	var callbackAccounts []int64
	svc.SetOnAccountRateUpdated(func(_ context.Context, accountID int64) {
		callbackAccounts = append(callbackAccounts, accountID)
	})

	// 1st probe: establishes baseline anchor without mutating rate_multiplier.
	snap1, err := svc.ProbeAccount(context.Background(), acc.ID)
	require.NoError(t, err)
	require.Equal(t, UpstreamBillingProbeStatusOK, snap1.Status)
	require.Equal(t, UpstreamBillingProbeSourceNewAPI, snap1.Data["probe_source"])
	require.Equal(t, true, snap1.Data["newapi_awaiting_traffic"])
	require.Nil(t, snap1.SyncedRateMultiplier)
	require.InDelta(t, 200.0, snap1.Data["upstream_balance_usd"], 1e-6)
	require.Empty(t, callbackAccounts)
	// ResolveUpstreamProbeResolvedRate MUST reject awaiting-traffic placeholder snapshots!
	_, hasResolved := ResolveUpstreamProbeResolvedRate(snap1)
	require.False(t, hasResolved)

	// 2nd probe: 2 minutes later, local standard cost = $1.00, upstream charged $0.130 (65000 quota units).
	now = now.Add(2 * time.Minute)
	usedQuota += 65000.0 // +$0.130
	usageStub.stats = &usagestats.UsageStats{
		TotalRequests: 5,
		TotalCost:     1.0,
	}

	snap2, err := svc.ProbeAccount(context.Background(), acc.ID)
	require.NoError(t, err)
	require.Equal(t, UpstreamBillingProbeStatusOK, snap2.Status)
	require.Equal(t, false, snap2.Data["newapi_awaiting_traffic"])
	require.InDelta(t, 0.13, snap2.Data["resolved_rate_multiplier"], 1e-6)
	require.NotNil(t, snap2.SyncedRateMultiplier)
	require.InDelta(t, 0.13, *snap2.SyncedRateMultiplier, 1e-6)
	require.Equal(t, []int64{acc.ID}, callbackAccounts)

	stored, err := repo.GetByID(context.Background(), acc.ID)
	require.NoError(t, err)
	require.InDelta(t, 0.13, stored.BillingRateMultiplier(), 1e-6)

	// 3rd probe: idle / tiny traffic ($0.01 < $0.05) keeps anchor and preserves 0.13 without firing callback again.
	now = now.Add(2 * time.Minute)
	usedQuota += 500.0
	usageStub.stats = &usagestats.UsageStats{
		TotalRequests: 1,
		TotalCost:     0.01,
	}
	snap3, err := svc.ProbeAccount(context.Background(), acc.ID)
	require.NoError(t, err)
	require.Equal(t, UpstreamBillingProbeStatusOK, snap3.Status)
	require.Nil(t, snap3.SyncedRateMultiplier)
	require.InDelta(t, 0.13, snap3.Data["resolved_rate_multiplier"], 1e-6)
	require.Len(t, callbackAccounts, 1)
}

func TestUpstreamBillingProbe_NewAPIFallbackToDashboardBillingUsage(t *testing.T) {
	repo := &upstreamBillingProbeAccountRepo{}
	acc := &Account{
		ID:       102,
		Name:     "oneapi-relay",
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key":  "sk-oneapi",
			"base_url": "https://relay.example.com/v1",
		},
		Extra: map[string]any{
			UpstreamBillingProbeEnabledExtraKey:    true,
			UpstreamBillingRateSyncEnabledExtraKey: true,
		},
	}
	require.NoError(t, repo.Create(context.Background(), acc))

	centsUsed := 100.0 // $1.00
	httpStub := &routedProbeHTTPStub{
		handler: func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/v1/sub2api/billing", "/api/usage/token":
				return jsonHTTPResp(http.StatusNotFound, `{"error":"not found"}`), nil
			case "/v1/dashboard/billing/usage":
				return jsonHTTPResp(http.StatusOK, fmt.Sprintf(`{"object":"list","total_usage":%.4f}`, centsUsed)), nil
			default:
				return jsonHTTPResp(http.StatusNotFound, `{}`), nil
			}
		},
	}
	usageStub := &newAPIProbeUsageStatsStub{}
	testSvc := NewAccountTestService(repo, nil, nil, nil, nil, httpStub, &config.Config{}, nil)
	svc := NewUpstreamBillingProbeService(repo, testSvc, nil)
	svc.SetUsageLogRepo(usageStub)

	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	snap1, err := svc.ProbeAccount(context.Background(), acc.ID)
	require.NoError(t, err)
	require.Equal(t, UpstreamBillingProbeStatusOK, snap1.Status)
	require.Equal(t, "/v1/dashboard/billing/usage", snap1.Data["probe_endpoint"])

	now = now.Add(5 * time.Minute)
	centsUsed += 20.0 // +$0.20
	usageStub.stats = &usagestats.UsageStats{TotalRequests: 3, TotalCost: 1.0}
	snap2, err := svc.ProbeAccount(context.Background(), acc.ID)
	require.NoError(t, err)
	require.NotNil(t, snap2.SyncedRateMultiplier)
	require.InDelta(t, 0.20, *snap2.SyncedRateMultiplier, 1e-6)
}

func TestOpenAITokenInflationTracker_FlagsNon128MultipleAndClearsAfterCleanStreak(t *testing.T) {
	resetOpenAITokenInflationTrackerForTest()
	acc := &Account{ID: 777, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	oauthAcc := &Account{ID: 778, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	now := time.Now().UTC()

	// OAuth accounts are ignored; clean 128-multiple (4096) does not flag.
	RecordOpenAICachedTokensObservation(oauthAcc, 6963, now)
	require.Nil(t, GetAccountTokenInflationAnomaly(oauthAcc.ID))
	RecordOpenAICachedTokensObservation(acc, 4096, now)
	require.Nil(t, GetAccountTokenInflationAnomaly(acc.ID))

	// 6963 (= 4096 * 1.7) is not divisible by 128 -> immediately flagged!
	RecordOpenAICachedTokensObservation(acc, 6963, now)
	anomaly := GetAccountTokenInflationAnomaly(acc.ID)
	require.NotNil(t, anomaly)
	require.True(t, anomaly.Suspect)
	require.Equal(t, int64(1), anomaly.AnomalyCount)
	require.Equal(t, 6963, anomaly.LastAnomalousCachedTokens)

	// Surfaced in BuildUpstreamBillingRateSnapshotItems without mutating account.Extra.
	items := BuildUpstreamBillingRateSnapshotItems([]Account{*acc})
	require.Len(t, items, 1)
	require.NotNil(t, items[0].TokenInflationAnomaly)
	require.True(t, items[0].TokenInflationAnomaly.Suspect)

	// 9 clean observations still keep suspect; 10th clears it.
	for i := 0; i < 9; i++ {
		RecordOpenAICachedTokensObservation(acc, 4096, now.Add(time.Duration(i+1)*time.Second))
		require.NotNil(t, GetAccountTokenInflationAnomaly(acc.ID))
	}
	RecordOpenAICachedTokensObservation(acc, 4096, now.Add(10*time.Second))
	require.Nil(t, GetAccountTokenInflationAnomaly(acc.ID))
}
