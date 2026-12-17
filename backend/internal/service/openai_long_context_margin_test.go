//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Exercise the actual usage/debit path with the operator's 0.14 buy / 0.18 sell
// rates. The in-memory catalog supplies a 272K threshold, 2x input/cache rates
// and 1.5x output rates; it does not assert any supplier's actual billing policy.
func TestOpenAIGatewayServiceRecordUsage_LongContextMargin014Buy018Sell(t *testing.T) {
	const (
		buyRate  = 0.14
		sellRate = 0.18
		model    = "gpt-5.4"
	)
	for _, usageCase := range []struct {
		name  string
		usage OpenAIUsage
		long  bool
	}{
		{name: "below_272k", usage: OpenAIUsage{InputTokens: 271999, OutputTokens: 2000}},
		{name: "exactly_272k", usage: OpenAIUsage{InputTokens: 272000, OutputTokens: 2000}},
		{name: "above_272k", usage: OpenAIUsage{InputTokens: 272001, OutputTokens: 2000}, long: true},
		{
			name: "cached_input_crosses_272k",
			usage: OpenAIUsage{
				InputTokens: 300000, OutputTokens: 2000,
				CacheReadInputTokens: 80000, CacheCreationInputTokens: 20000,
			},
			long: true,
		},
	} {
		t.Run(usageCase.name, func(t *testing.T) {
			for _, gates := range []struct {
				name    string
				account bool
				group   bool
			}{
				{name: "both_off"},
				{name: "account_only", account: true},
				{name: "group_only", group: true},
				{name: "both_on", account: true, group: true},
			} {
				t.Run(gates.name, func(t *testing.T) {
					usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
					userRepo := &openAIRecordUsageUserRepoStub{}
					svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
					swapInOpenAILadderCatalog(t, svc)
					svc.channelService = newTestChannelServiceForStats(t, &Channel{
						ID: 1, Status: StatusActive,
					}, 1, PlatformOpenAI)
					apiKey := openAIRecordUsageAPIKeyWithGroup(svc, 18, gates.group)
					apiKey.GroupID = i64p(1)
					apiKey.Group.Platform = PlatformOpenAI
					apiKey.Group.RateMultiplier = sellRate
					upstreamRate := buyRate
					account := &Account{
						ID: 9, Name: "upstream-account", Platform: PlatformOpenAI,
						Type: AccountTypeAPIKey, RateMultiplier: &upstreamRate,
						Extra: map[string]any{openAILongContextBillingEnabledKey: gates.account},
					}

					err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
						Result: &OpenAIForwardResult{
							RequestID: t.Name(), Model: model, UpstreamModel: model,
							Usage: usageCase.usage, Duration: time.Second,
						},
						APIKey: apiKey, User: &User{ID: 5}, Account: account,
					})
					require.NoError(t, err)
					require.Equal(t, 1, usageRepo.calls)
					log := usageRepo.lastLog
					require.NotNil(t, log)

					// OpenAI input_tokens includes the mutually exclusive cache
					// buckets. Count caches toward the threshold, not twice as input.
					u := usageCase.usage
					inputBase := float64(u.InputTokens-u.CacheReadInputTokens-u.CacheCreationInputTokens) * 2.5e-6
					readBase := float64(u.CacheReadInputTokens) * 0.25e-6
					writeBase := float64(u.CacheCreationInputTokens) * 2.5e-6
					outputBase := float64(u.OutputTokens) * 15e-6
					saleInputFactor, saleOutputFactor := 1.0, 1.0
					costInputFactor, costOutputFactor := 1.0, 1.0
					saleLong := usageCase.long && (gates.account || gates.group)
					if saleLong {
						saleInputFactor, saleOutputFactor = 2, 1.5
					}
					if usageCase.long && gates.account {
						costInputFactor, costOutputFactor = 2, 1.5
					}
					wantSaleBase := (inputBase+readBase+writeBase)*saleInputFactor + outputBase*saleOutputFactor
					wantCostBase := (inputBase+readBase+writeBase)*costInputFactor + outputBase*costOutputFactor
					wantRevenue, wantCost := wantSaleBase*sellRate, wantCostBase*buyRate

					require.Equal(t, saleLong, log.LongContextBillingApplied)
					require.InDelta(t, inputBase*saleInputFactor, log.InputCost, 1e-12)
					require.InDelta(t, readBase*saleInputFactor, log.CacheReadCost, 1e-12)
					require.InDelta(t, writeBase*saleInputFactor, log.CacheCreationCost, 1e-12)
					require.InDelta(t, outputBase*saleOutputFactor, log.OutputCost, 1e-12)
					require.InDelta(t, sellRate, log.RateMultiplier, 1e-12)
					require.InDelta(t, wantSaleBase, log.TotalCost, 1e-12)
					require.InDelta(t, wantRevenue, log.ActualCost, 1e-12)
					require.Equal(t, 1, userRepo.deductCalls)
					require.InDelta(t, wantRevenue, userRepo.lastAmount, 1e-12)
					require.NotNil(t, log.AccountRateMultiplier)
					require.InDelta(t, buyRate, *log.AccountRateMultiplier, 1e-12)
					require.NotNil(t, log.AccountStatsCost)
					require.InDelta(t, wantCostBase, *log.AccountStatsCost, 1e-12)
					// The dashboard applies the buy-rate snapshot to the account
					// stats base, not to the downstream charge.
					recordedCost := *log.AccountStatsCost * *log.AccountRateMultiplier
					require.InDelta(t, wantCost, recordedCost, 1e-12)
					require.InDelta(t, wantRevenue-wantCost, userRepo.lastAmount-recordedCost, 1e-12)
					t.Logf("revenue=$%.9f cost=$%.9f gross_profit=$%.9f", log.ActualCost, recordedCost, log.ActualCost-recordedCost)
				})
			}
		})
	}
}

// A group can enable context tiers while its channel sets a >256K 2x tier and
// the account disables upstream long-context cost estimation. The 272K catalog
// tier must not stack on top.
func TestOpenAIGatewayServiceRecordUsage_Channel256KDoesNotStackCatalogTier(t *testing.T) {
	const model = "gpt-6.1-sol"
	for _, tc := range []struct {
		name   string
		total  int
		cached int
		factor float64
	}{
		{name: "250k", total: 250000, factor: 1},
		{name: "exactly_256k", total: 256000, factor: 1},
		{name: "262k", total: 262000, factor: 2},
		{name: "above_272k_no_stacking", total: 280000, factor: 2},
		{name: "cached_input_crosses_256k", total: 262000, cached: 100000, factor: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &openAIRecordUsageLogRepoStub{inserted: true}
			users := &openAIRecordUsageUserRepoStub{}
			svc := newOpenAIRecordUsageServiceForTest(repo, users, &openAIRecordUsageSubRepoStub{}, nil)
			svc.billingService = NewBillingService(svc.cfg, newStubPricingServiceFromJSON(t, `{
				"gpt-6.1-sol": {"litellm_provider":"openai", "mode":"chat",
					"input_cost_per_token":2e-6, "output_cost_per_token":10e-6,
					"cache_read_input_token_cost":0.1e-6,
					"input_cost_per_token_above_272k_tokens":4e-6,
					"output_cost_per_token_above_272k_tokens":15e-6}
			}`))
			channel := &Channel{
				ID: 60, Status: StatusActive,
				ModelPricing: []ChannelModelPricing{{
					Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
					Intervals: []PricingInterval{{
						MinTokens: 256000, InputMultiplier: pricingMultiplier(2),
						OutputMultiplier: pricingMultiplier(2), CacheWriteMultiplier: pricingMultiplier(2),
						CacheReadMultiplier: pricingMultiplier(2),
					}},
				}},
			}
			svc.channelService = newTestChannelServiceForStats(t, channel, 120, PlatformOpenAI)
			expandPricingToCache(svc.channelService.cache.Load().(*channelCache), channel, 120, PlatformOpenAI)
			svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)
			require.NotNil(t, svc.channelService.GetChannelModelPricing(context.Background(), 120, model),
				"the test must populate the same pricing lookup cache as production")
			group := &Group{ID: 120, Platform: PlatformOpenAI, RateMultiplier: 0.18, LongContextPricingEnabled: true}
			buy := 0.14
			err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
				Result: &OpenAIForwardResult{
					RequestID: t.Name(), Model: model, UpstreamModel: model, Duration: time.Second,
					Usage: OpenAIUsage{InputTokens: tc.total, CacheReadInputTokens: tc.cached, OutputTokens: 32},
				},
				APIKey: &APIKey{ID: 330, GroupID: i64p(120), Group: group}, User: &User{ID: 10},
				Account: &Account{
					ID: 210, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, RateMultiplier: &buy,
					Extra: map[string]any{openAILongContextBillingEnabledKey: false},
				},
			})
			require.NoError(t, err)
			log := repo.lastLog
			require.NotNil(t, log)
			inputBase := float64(tc.total-tc.cached) * 2e-6
			cacheBase := float64(tc.cached) * 0.1e-6
			outputBase := 32 * 10e-6
			base := inputBase + cacheBase + outputBase
			require.InDelta(t, inputBase*tc.factor, log.InputCost, 1e-12)
			require.InDelta(t, cacheBase*tc.factor, log.CacheReadCost, 1e-12)
			require.InDelta(t, outputBase*tc.factor, log.OutputCost, 1e-12)
			require.InDelta(t, base*tc.factor*0.18, log.ActualCost, 1e-12)
			require.InDelta(t, log.ActualCost, users.lastAmount, 1e-12)
			require.Equal(t, 1, users.deductCalls)
			require.NotNil(t, log.AccountStatsCost)
			require.NotNil(t, log.AccountRateMultiplier)
			recordedCost := (*log.AccountStatsCost) * (*log.AccountRateMultiplier)
			require.InDelta(t, base*buy, recordedCost, 1e-12)
			t.Logf("input_tokens=%d cache_tokens=%d sale_factor=%.2f revenue=$%.9f estimated_cost=$%.9f",
				tc.total, tc.cached, 0.18*tc.factor, log.ActualCost, base*buy)
		})
	}
}
