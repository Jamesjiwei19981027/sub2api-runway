//go:build unit

package service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const statementTestHeader = "Time,Model,Input Tokens,Output Tokens,Cache Read Tokens,Cache Creation Tokens,Billed Cost\n"

func TestUpstreamStatementParsing(t *testing.T) {
	valid := statementTestHeader + "2026-12-20T11:17:23+08:00,gpt-6.2-astra,112316,374,0,0,0.13702320\n"
	stmt, err := ParseUpstreamStatement("\ufeff"+valid, "Asia/Shanghai", "USD")
	require.NoError(t, err)
	require.Len(t, stmt.Rows, 1)
	require.Equal(t, "0.13702320", stmt.Rows[0].Cost)
	require.Equal(t, int64(112316), stmt.Rows[0].Tokens[0])
	for _, tt := range []struct{ name, content, zone, currency string }{
		{"not USD", valid, "UTC", "CNY"},
		{"bad zone", valid, "unknown", "USD"},
		{"wrong header", strings.ReplaceAll(valid, "Billed Cost", "Original Cost"), "UTC", "USD"},
		{"negative", strings.ReplaceAll(valid, "0.13702320", "-1"), "UTC", "USD"},
		{"exponent abuse", strings.ReplaceAll(valid, "0.13702320", "1e999999999"), "UTC", "USD"},
		{"nine decimals", strings.ReplaceAll(valid, "0.13702320", "0.137023201"), "UTC", "USD"},
		{"negative tokens", strings.ReplaceAll(valid, "112316", "-1"), "UTC", "USD"},
		{"bad date", strings.ReplaceAll(valid, "2026-12-20T11:17:23+08:00", "yesterday"), "UTC", "USD"},
		{"empty", statementTestHeader, "UTC", "USD"},
		{"too large", strings.Repeat("x", MaxUpstreamStatementBytes+1), "UTC", "USD"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseUpstreamStatement(tt.content, tt.zone, tt.currency)
			require.Error(t, err)
		})
	}
}

func TestUpstreamStatementMatchesConservatively(t *testing.T) {
	stmt, err := ParseUpstreamStatement(statementTestHeader+"2026-12-20T11:17:23+08:00,gpt-6.2-astra,112316,374,0,0,0.13702320\n", "Asia/Shanghai", "USD")
	require.NoError(t, err)
	c := UpstreamCostCandidate{ID: 1, Time: stmt.Start.Add(time.Second), Model: "gpt-6.2-astra", Tokens: [4]int64{112316, 374, 0, 0}, Cost: "0.4110696", Paid: "0.21010224", Source: "estimate"}
	result, err := MatchUpstreamStatement(14, stmt, []UpstreamCostCandidate{c})
	require.NoError(t, err)
	require.Equal(t, 1, result.Matched)
	require.Equal(t, "0.13702320", result.After) // final debit; 0.15 must not be multiplied again.
	require.Equal(t, "0.07307904", result.Profit)
	firstToken := result.PreviewToken
	c.Cost = "0.50000000"
	changed, err := MatchUpstreamStatement(14, stmt, []UpstreamCostCandidate{c})
	require.NoError(t, err)
	require.NotEqual(t, firstToken, changed.PreviewToken)
	for _, tt := range []struct {
		name       string
		candidates []UpstreamCostCandidate
		want       string
	}{
		{"no record", nil, "unmatched"},
		{"ambiguous", []UpstreamCostCandidate{c, c}, "ambiguous"},
		{"too far", []UpstreamCostCandidate{{ID: 1, Time: stmt.Start.Add(3 * time.Second), Model: c.Model, Tokens: c.Tokens}}, "unmatched"},
		{"wrong model", []UpstreamCostCandidate{{ID: 1, Time: stmt.Start, Model: "other", Tokens: c.Tokens}}, "unmatched"},
		{"settled", []UpstreamCostCandidate{{ID: 1, Time: stmt.Start, Model: c.Model, Tokens: c.Tokens, Cost: "0.13702320", Paid: "0.21", Source: "statement"}}, "settled"},
		{"statement conflict", []UpstreamCostCandidate{{ID: 1, Time: stmt.Start, Model: c.Model, Tokens: c.Tokens, Cost: "0.9", Paid: "0.21", Source: "statement"}}, "conflict"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MatchUpstreamStatement(14, stmt, tt.candidates)
			require.NoError(t, err)
			require.Equal(t, tt.want, got.Items[0].Status)
			require.Zero(t, got.Matched)
		})
	}
	stmt.Rows = append(stmt.Rows, stmt.Rows[0])
	duplicate, err := MatchUpstreamStatement(14, stmt, []UpstreamCostCandidate{c})
	require.NoError(t, err)
	require.Equal(t, 2, duplicate.Conflicts)
	require.Zero(t, duplicate.Matched)
}

func TestUpstreamStatementRequestIDNeverFallsBack(t *testing.T) {
	stmt, err := ParseUpstreamStatement("Time,Model,Request ID,Billed Cost\n2026-12-20 12:00:00,model,up-1,0.01\n", "Asia/Shanghai", "USD")
	require.NoError(t, err)
	c := UpstreamCostCandidate{ID: 2, Time: stmt.Start, Model: "model", RequestID: "up-other", Cost: "1", Paid: "2"}
	result, err := MatchUpstreamStatement(1, stmt, []UpstreamCostCandidate{c})
	require.NoError(t, err)
	require.Equal(t, 1, result.Unmatched)
	c.RequestID = "up-1"
	result, err = MatchUpstreamStatement(1, stmt, []UpstreamCostCandidate{c})
	require.NoError(t, err)
	require.Equal(t, 1, result.Matched)
}

func TestAccountCostExplicitTiersDoNotCopySellingLadder(t *testing.T) {
	bs := newTestBillingService()
	at := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	for _, model := range []string{"gpt-6.2-astra", "gpt-6.1-sol"} {
		for _, pattern := range []string{model, "gpt-*"} {
			t.Run(fmt.Sprintf("%s/%s", model, pattern), func(t *testing.T) {
				card := ChannelModelPricing{Platform: PlatformOpenAI, Models: []string{pattern}, BillingMode: BillingModeToken, UltrafastMultiplier: testPtrFloat64(1), InputPrice: testPtrFloat64(99),
					Intervals: []PricingInterval{{MinTokens: 256000, InputMultiplier: testPtrFloat64(2), OutputMultiplier: testPtrFloat64(2), CacheReadMultiplier: testPtrFloat64(2)}}}
				cs := newTestChannelServiceForStats(t, &Channel{ID: 1, Status: StatusActive, ModelPricing: []ChannelModelPricing{card}}, 10, PlatformOpenAI)
				// Populate the pricing lookup cache as a real ChannelService build does.
				cache := cs.cache.Load().(*channelCache)
				expandPricingToCache(cache, &Channel{ModelPricing: []ChannelModelPricing{card}}, 10, PlatformOpenAI)
				for _, count := range []int{250000, 262000, 280000} {
					tokens := UsageTokens{InputTokens: count, OutputTokens: 100}
					standard := tryModelFilePricing(bs, model, tokens, "", at, false)
					cost := resolveAccountStatsCost(context.Background(), cs, bs, 1, 10, model, tokens, 1, 999, "ultrafast", at, false, 1)
					require.NotNil(t, cost)
					require.NotNil(t, standard)
					require.InDelta(t, *standard, *cost, 1e-9)
				}
				// A subsequent account without an override must still use its original default.
				tokens := UsageTokens{InputTokens: 1000}
				standard := tryModelFilePricing(bs, model, tokens, "", at, false)
				defaultTier := tryModelFilePricing(bs, model, tokens, "ultrafast", at, false)
				require.NotNil(t, defaultTier)
				require.InDelta(t, *standard*openAIUltrafastMultiplier(model, at), *defaultTier, 1e-12)
			})
		}
	}
}

func TestCustomerSellingLadderBoundaryAt256K(t *testing.T) {
	bs, resolver := newTokenCostTestEnv(t, PlatformGemini, []ChannelModelPricing{{
		Platform: PlatformGemini, Models: []string{"gemini-2.5-pro"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(10e-6), OutputPrice: testPtrFloat64(40e-6),
		Intervals: []PricingInterval{{MinTokens: 256000, InputMultiplier: testPtrFloat64(2), OutputMultiplier: testPtrFloat64(2)}},
	}}, geminiCatalogStub())
	group := &Group{ID: 100, Platform: PlatformGemini, LongContextPricingEnabled: true}
	gid := group.ID
	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "gemini-2.5-pro", GroupID: &gid, Group: group})
	for _, tc := range []struct {
		name      string
		input     int
		wantInput float64
		wantLong  bool
	}{
		{name: "below 256K", input: 255999, wantInput: 255999 * 10e-6},
		{name: "exactly 256K stays first tier", input: 256000, wantInput: 256000 * 10e-6},
		{name: "one token above enters second tier", input: 256001, wantInput: 256001 * 10e-6 * 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := bs.CalculateCostUnified(CostInput{Ctx: context.Background(), Model: "gemini-2.5-pro", GroupID: &gid, Group: group,
				Tokens: UsageTokens{InputTokens: tc.input, OutputTokens: 100}, RateMultiplier: 1, Resolver: resolver, Resolved: resolved})
			require.NoError(t, err)
			require.InDelta(t, tc.wantInput, got.InputCost, 1e-12)
			require.Equal(t, tc.wantLong, got.LongContextBillingApplied)
		})
	}
}

// Exercise the production RecordUsage path, including wallet debit command and
// separate upstream cost resolution, without calling a paid external model.
func TestOpenAIUsage256KCustomerAndCostBoundary(t *testing.T) {
	allModels := []string{"codex-auto-review", "gpt-6-astra", "gpt-6-sol", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.3-astra"}
	// Rates captured from the existing local deployment's model_pricing.json;
	// a fixture, not a new production pricing override or an upstream price claim.
	catalog, err := os.ReadFile("testdata/ultrafast_cost_catalog.json")
	require.NoError(t, err)
	pricingService := newStubPricingServiceFromJSON(t, string(catalog))
	for _, model := range allModels {
		prices := pricingService.GetIdentifiedModelPricing(model)
		require.NotNil(t, prices, "every model in this group's catalog must have an explicit test price")
		for _, n := range []int{250000, 255999, 256000, 256001, 262000, 272001} {
			for _, cached := range []int{0, 1000} {
				t.Run(fmt.Sprintf("%s/context_%d/cache_%d", model, n, cached), func(t *testing.T) {
					usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
					userRepo := &openAIRecordUsageUserRepoStub{}
					svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
					svc.billingService = NewBillingService(svc.cfg, pricingService)
					channel := &Channel{ID: 1, Status: StatusActive, ModelPricing: []ChannelModelPricing{{
						Platform: PlatformOpenAI, Models: allModels, BillingMode: BillingModeToken, UltrafastMultiplier: testPtrFloat64(1),
						Intervals: []PricingInterval{{MinTokens: 256000, InputMultiplier: testPtrFloat64(2), OutputMultiplier: testPtrFloat64(2), CacheReadMultiplier: testPtrFloat64(2), CacheWriteMultiplier: testPtrFloat64(2)}},
					}}}
					cs := newTestChannelServiceForStats(t, channel, 1, PlatformOpenAI)
					expandPricingToCache(cs.cache.Load().(*channelCache), channel, 1, PlatformOpenAI)
					svc.channelService = cs
					svc.resolver = NewModelPricingResolver(cs, svc.billingService)
					tier := "ultrafast"
					err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
						Result: &OpenAIForwardResult{RequestID: fmt.Sprintf("boundary-%s-%d-%d", model, n, cached), Model: model,
							Usage: OpenAIUsage{InputTokens: n, OutputTokens: 100, CacheReadInputTokens: cached}, ServiceTier: &tier, Duration: time.Second},
						APIKey: &APIKey{ID: 10, GroupID: i64p(1), Group: &Group{ID: 1, Platform: PlatformOpenAI, RateMultiplier: 0.23, LongContextPricingEnabled: true}},
						User:   &User{ID: 20}, Account: &Account{ID: 14, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, RateMultiplier: testPtrFloat64(0.15)},
						PricingAt: time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC),
					})
					require.NoError(t, err)
					log := usageRepo.lastLog
					require.NotNil(t, log)
					require.NotNil(t, log.AccountStatsCost)
					require.NotNil(t, log.AccountRateMultiplier)
					base := float64(n-cached)*prices.InputCostPerToken + float64(cached)*prices.CacheReadInputTokenCost + 100*prices.OutputCostPerToken
					ladder := 1.0
					if n > 256000 {
						ladder = 2
					}
					require.InDelta(t, base*ladder*0.23, log.ActualCost, 1e-9)
					require.InDelta(t, base*0.15, *log.AccountStatsCost**log.AccountRateMultiplier, 1e-9)
					require.Equal(t, 1, userRepo.deductCalls)
					require.InDelta(t, log.ActualCost, userRepo.lastAmount, 1e-9)
					t.Logf("context=%d cache=%d customer=$%.8f upstream_estimate=$%.8f profit=$%.8f", n, cached, log.ActualCost, base*0.15, log.ActualCost-base*0.15)
				})
			}
		}
	}
}
