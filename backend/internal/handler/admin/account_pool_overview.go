package admin

import (
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// AccountPoolGroupRef is a lightweight group summary attached to an account pool row.
type AccountPoolGroupRef struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Platform       string  `json:"platform"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

// AccountPoolOverviewItem combines per-account traffic stats with routing pool
// metadata and persisted upstream billing rate snapshots for the admin dashboard.
type AccountPoolOverviewItem struct {
	AccountID                      int64                                 `json:"account_id"`
	Name                           string                                `json:"name"`
	Platform                       string                                `json:"platform"`
	Type                           string                                `json:"type"`
	Status                         string                                `json:"status"`
	Schedulable                    bool                                  `json:"schedulable"`
	Priority                       int                                   `json:"priority"`
	RateMultiplier                 float64                               `json:"rate_multiplier"`
	ErrorMessage                   string                                `json:"error_message,omitempty"`
	Groups                         []AccountPoolGroupRef                 `json:"groups"`
	Requests                       int64                                 `json:"requests"`
	TotalTokens                    int64                                 `json:"total_tokens"`
	Cost                           float64                               `json:"cost"`
	ActualCost                     float64                               `json:"actual_cost"`
	AccountCost                    float64                               `json:"account_cost"`
	UpstreamBillingProbeEnabled     bool                                  `json:"upstream_billing_probe_enabled"`
	UpstreamBillingRateSyncEnabled  bool                                  `json:"upstream_billing_rate_sync_enabled"`
	UpstreamBillingProbe            *service.UpstreamBillingProbeSnapshot `json:"upstream_billing_probe,omitempty"`
	ProbeResolvedRate               *float64                              `json:"probe_resolved_rate,omitempty"`
	RateMismatch                    bool                                  `json:"rate_mismatch"`
	OpenAILongContextBillingEnabled *bool                                 `json:"openai_long_context_billing_enabled,omitempty"`
	RunwayMetadata                  map[string]any                        `json:"runway_metadata,omitempty"`
	RunwayCostBasis                 *service.RunwayCostBasis              `json:"runway_cost_basis,omitempty"`
}

// AccountPoolOverviewSummary aggregates top-level health and billing counts.
type AccountPoolOverviewSummary struct {
	TotalAccounts                    int     `json:"total_accounts"`
	ActiveAccounts                   int     `json:"active_accounts"`
	APIKeyAccounts                   int     `json:"api_key_accounts"`
	ProbedAPIKeyAccounts             int     `json:"probed_api_key_accounts"`
	RateMismatchAccounts             int     `json:"rate_mismatch_accounts"`
	TotalRequests                    int64   `json:"total_requests"`
	TotalTokens                      int64   `json:"total_tokens"`
	TotalActualCost                  float64 `json:"total_actual_cost"`
	TotalAccountCost                 float64 `json:"total_account_cost"`
	GlobalUpstreamBillingProbeActive bool    `json:"global_upstream_billing_probe_enabled"`
}

type accountPoolOverviewResponse struct {
	Items     []AccountPoolOverviewItem  `json:"items"`
	Summary   AccountPoolOverviewSummary `json:"summary"`
	StartDate string                     `json:"start_date"`
	EndDate   string                     `json:"end_date"`
}

// GetPoolOverview returns an operations view combining every non-deleted upstream
// account's pool routing stats, bound groups, local billing multiplier, and
// persisted upstream billing rate probe snapshots.
//
// GET /api/v1/admin/dashboard/account-pool
func (h *AccountHandler) GetPoolOverview(c *gin.Context) {
	if h.adminService == nil {
		response.Error(c, http.StatusServiceUnavailable, "account service unavailable")
		return
	}

	ctx := c.Request.Context()
	startTime, endTime := parseTimeRange(c)
	platform := strings.TrimSpace(c.Query("platform"))
	status := strings.TrimSpace(c.Query("status"))
	billingMode, bmErr := parseOptionalBillingModeFilter(c)
	if bmErr != nil {
		response.BadRequest(c, bmErr.Error())
		return
	}

	accounts, err := h.adminService.ListAccountsForSchedulerScoreFilter(ctx, platform, "", status, "", 0, "")
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	groupMap := make(map[int64]service.Group)
	if groups, groupErr := h.adminService.GetAllGroupsIncludingInactive(ctx); groupErr == nil {
		for _, g := range groups {
			groupMap[g.ID] = g
		}
	}

	statsByAccount := make(map[int64]usagestats.AccountPoolStat)
	if h.accountUsageService != nil {
		poolStats, statsErr := h.accountUsageService.GetAccountPoolStatsWithBillingMode(ctx, startTime, endTime, billingMode)
		if statsErr != nil {
			response.ErrorFrom(c, statsErr)
			return
		}
		for _, st := range poolStats {
			statsByAccount[st.AccountID] = st
		}
	}

	// Decode persisted upstream billing snapshots via the canonical service helper
	// so malformed legacy extra payloads behave identically to /upstream-billing-rates.
	snapshotItems := service.BuildUpstreamBillingRateSnapshotItems(accounts)
	snapshotByAccount := make(map[int64]*service.UpstreamBillingProbeSnapshot, len(snapshotItems))
	for _, item := range snapshotItems {
		snapshotByAccount[item.AccountID] = item.Snapshot
	}

	globalProbeEnabled := true
	if h.upstreamBillingProbe != nil {
		if settings, settingsErr := h.upstreamBillingProbe.GetSettings(ctx); settingsErr == nil && settings != nil {
			globalProbeEnabled = settings.Enabled
		}
	}

	summary := AccountPoolOverviewSummary{
		TotalAccounts:                    len(accounts),
		GlobalUpstreamBillingProbeActive: globalProbeEnabled,
	}

	items := make([]AccountPoolOverviewItem, 0, len(accounts))
	for _, acc := range accounts {
		st := statsByAccount[acc.ID]
		if acc.Status == service.StatusActive && acc.Schedulable {
			summary.ActiveAccounts++
		}
		snapshot := snapshotByAccount[acc.ID]
		if acc.Type == service.AccountTypeAPIKey {
			summary.APIKeyAccounts++
			if snapshot != nil && snapshot.Status == service.UpstreamBillingProbeStatusOK {
				summary.ProbedAPIKeyAccounts++
			}
		}
		summary.TotalRequests += st.Requests
		summary.TotalTokens += st.TotalTokens
		summary.TotalActualCost += st.ActualCost
		summary.TotalAccountCost += st.AccountCost

		probeEnabled := false
		rateSyncEnabled := false
		var openAILongCtx *bool
		var runwayMeta map[string]any
		var runwayCostBasis *service.RunwayCostBasis
		if acc.Extra != nil {
			if v, ok := acc.Extra[service.UpstreamBillingProbeEnabledExtraKey].(bool); ok {
				probeEnabled = v
			}
			if v, ok := acc.Extra[service.UpstreamBillingRateSyncEnabledExtraKey].(bool); ok {
				rateSyncEnabled = v
			}
			if acc.Platform == service.PlatformOpenAI && acc.Type == service.AccountTypeAPIKey {
				v := acc.IsOpenAILongContextBillingEnabled()
				openAILongCtx = &v
			}
			if acc.Platform == service.PlatformRunway {
				if rawMeta, ok := acc.Extra["runway_metadata"].(map[string]any); ok && len(rawMeta) > 0 {
					runwayMeta = make(map[string]any, len(rawMeta))
					for k, v := range rawMeta {
						runwayMeta[k] = v
					}
				}
				runwayCostBasis = service.ParseRunwayCostBasisFromExtra(acc.Extra)
			}
		} else if acc.Platform == service.PlatformOpenAI && acc.Type == service.AccountTypeAPIKey {
			v := acc.IsOpenAILongContextBillingEnabled()
			openAILongCtx = &v
		}

		localRate := acc.BillingRateMultiplier()
		var probeResolvedRate *float64
		rateMismatch := false
		if acc.Type == service.AccountTypeAPIKey {
			if resolvedRate, ok := service.ResolveUpstreamProbeResolvedRate(snapshot); ok {
				r := resolvedRate
				probeResolvedRate = &r
				if math.Abs(localRate-resolvedRate) > 0.0001 {
					rateMismatch = true
					summary.RateMismatchAccounts++
				}
			}
		}

		items = append(items, AccountPoolOverviewItem{
			AccountID:                       acc.ID,
			Name:                            acc.Name,
			Platform:                        acc.Platform,
			Type:                            acc.Type,
			Status:                          acc.Status,
			Schedulable:                     acc.Schedulable,
			Priority:                        acc.Priority,
			RateMultiplier:                  localRate,
			ErrorMessage:                    strings.TrimSpace(acc.ErrorMessage),
			Groups:                          resolveAccountPoolGroups(acc, groupMap),
			Requests:                        st.Requests,
			TotalTokens:                     st.TotalTokens,
			Cost:                            st.Cost,
			ActualCost:                      st.ActualCost,
			AccountCost:                     st.AccountCost,
			UpstreamBillingProbeEnabled:     probeEnabled,
			UpstreamBillingRateSyncEnabled:  rateSyncEnabled,
			UpstreamBillingProbe:            snapshot,
			ProbeResolvedRate:               probeResolvedRate,
			RateMismatch:                    rateMismatch,
			OpenAILongContextBillingEnabled: openAILongCtx,
			RunwayMetadata:                  runwayMeta,
			RunwayCostBasis:                 runwayCostBasis,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].ActualCost != items[j].ActualCost {
			return items[i].ActualCost > items[j].ActualCost
		}
		if items[i].Requests != items[j].Requests {
			return items[i].Requests > items[j].Requests
		}
		if items[i].TotalTokens != items[j].TotalTokens {
			return items[i].TotalTokens > items[j].TotalTokens
		}
		return items[i].AccountID < items[j].AccountID
	})

	c.Header("Cache-Control", "private, no-cache")
	response.Success(c, accountPoolOverviewResponse{
		Items:     items,
		Summary:   summary,
		StartDate: startTime.Format("2006-01-02"),
		EndDate:   endTime.Add(-24 * time.Hour).Format("2006-01-02"),
	})
}

func resolveAccountPoolGroups(acc service.Account, groupMap map[int64]service.Group) []AccountPoolGroupRef {
	seen := make(map[int64]struct{})
	refs := make([]AccountPoolGroupRef, 0)

	appendGroup := func(id int64, fallbackName, fallbackPlatform string, fallbackRate float64) {
		if id <= 0 {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		if g, ok := groupMap[id]; ok {
			refs = append(refs, AccountPoolGroupRef{
				ID:             g.ID,
				Name:           g.Name,
				Platform:       g.Platform,
				RateMultiplier: g.RateMultiplier,
			})
			return
		}
		refs = append(refs, AccountPoolGroupRef{
			ID:             id,
			Name:           fallbackName,
			Platform:       fallbackPlatform,
			RateMultiplier: fallbackRate,
		})
	}

	for _, g := range acc.Groups {
		if g != nil {
			appendGroup(g.ID, g.Name, g.Platform, g.RateMultiplier)
		}
	}
	for _, gid := range acc.GroupIDs {
		appendGroup(gid, "", acc.Platform, 1)
	}
	for _, ag := range acc.AccountGroups {
		appendGroup(ag.GroupID, "", acc.Platform, 1)
	}

	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Name != refs[j].Name {
			return refs[i].Name < refs[j].Name
		}
		return refs[i].ID < refs[j].ID
	})
	return refs
}
