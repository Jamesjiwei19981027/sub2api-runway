/**
 * Admin Dashboard API endpoints
 * Provides system-wide statistics and metrics
 */

import { apiClient } from '../client'
import type {
  DashboardStats,
  TrendDataPoint,
  ModelStat,
  GroupStat,
  ApiKeyUsageTrendPoint,
  UserUsageTrendPoint,
  UserSpendingRankingResponse,
  UserBreakdownItem,
  UsageRequestType,
  UpstreamBillingProbeSnapshot
} from '@/types'

/**
 * Get dashboard statistics
 * @returns Dashboard statistics including users, keys, accounts, and token usage
 */
export async function getStats(): Promise<DashboardStats> {
  const { data } = await apiClient.get<DashboardStats>('/admin/dashboard/stats')
  return data
}

/**
 * Get real-time metrics
 * @returns Real-time system metrics
 */
export async function getRealtimeMetrics(): Promise<{
  active_requests: number
  requests_per_minute: number
  average_response_time: number
  error_rate: number
}> {
  const { data } = await apiClient.get<{
    active_requests: number
    requests_per_minute: number
    average_response_time: number
    error_rate: number
  }>('/admin/dashboard/realtime')
  return data
}

export interface TrendParams {
  start_date?: string
  end_date?: string
  granularity?: 'day' | 'hour'
  user_id?: number
  api_key_id?: number
  model?: string
  account_id?: number
  group_id?: number
  request_type?: UsageRequestType
  stream?: boolean
  native_compaction_v2?: boolean | null
  billing_type?: number | null
  billing_mode?: string
  upstream_model_mismatch?: boolean
}

export interface TrendResponse {
  trend: TrendDataPoint[]
  start_date: string
  end_date: string
  granularity: string
}

/**
 * Get usage trend data
 * @param params - Query parameters for filtering
 * @returns Usage trend data
 */
export async function getUsageTrend(params?: TrendParams): Promise<TrendResponse> {
  const { data } = await apiClient.get<TrendResponse>('/admin/dashboard/trend', { params })
  return data
}

export interface ModelStatsParams {
  start_date?: string
  end_date?: string
  user_id?: number
  api_key_id?: number
  model?: string
  model_source?: 'requested' | 'upstream' | 'mapping'
  account_id?: number
  group_id?: number
  request_type?: UsageRequestType
  stream?: boolean
  native_compaction_v2?: boolean | null
  billing_type?: number | null
  billing_mode?: string
  upstream_model_mismatch?: boolean
}

export interface ModelStatsResponse {
  models: ModelStat[]
  start_date: string
  end_date: string
}

/**
 * Get model usage statistics
 * @param params - Query parameters for filtering
 * @returns Model usage statistics
 */
export async function getModelStats(params?: ModelStatsParams): Promise<ModelStatsResponse> {
  const { data } = await apiClient.get<ModelStatsResponse>('/admin/dashboard/models', { params })
  return data
}

export interface GroupStatsParams {
  start_date?: string
  end_date?: string
  user_id?: number
  api_key_id?: number
  account_id?: number
  group_id?: number
  request_type?: UsageRequestType
  stream?: boolean
  native_compaction_v2?: boolean | null
  billing_type?: number | null
  billing_mode?: string
  upstream_model_mismatch?: boolean
}

export interface GroupStatsResponse {
  groups: GroupStat[]
  start_date: string
  end_date: string
}

export interface DashboardSnapshotV2Params extends TrendParams {
  include_stats?: boolean
  include_trend?: boolean
  include_model_stats?: boolean
  include_group_stats?: boolean
  include_users_trend?: boolean
  users_trend_limit?: number
}

export interface DashboardSnapshotV2Stats extends DashboardStats {
  uptime: number
}

export interface DashboardSnapshotV2Response {
  generated_at: string
  start_date: string
  end_date: string
  granularity: string
  stats?: DashboardSnapshotV2Stats
  trend?: TrendDataPoint[]
  models?: ModelStat[]
  groups?: GroupStat[]
  users_trend?: UserUsageTrendPoint[]
}

/**
 * Get group usage statistics
 * @param params - Query parameters for filtering
 * @returns Group usage statistics
 */
export async function getGroupStats(params?: GroupStatsParams): Promise<GroupStatsResponse> {
  const { data } = await apiClient.get<GroupStatsResponse>('/admin/dashboard/groups', { params })
  return data
}

export interface UserBreakdownParams {
  start_date?: string
  end_date?: string
  group_id?: number
  model?: string
  model_source?: 'requested' | 'upstream' | 'mapping'
  endpoint?: string
  endpoint_type?: 'inbound' | 'upstream' | 'path'
  limit?: number
  // Sort column for the ranking (allowlisted server-side; falls back to actual_cost)
  sort_by?: 'total_tokens' | 'input_tokens' | 'output_tokens' | 'cache_tokens' | 'requests' | 'cost' | 'actual_cost'
  // Additional filter conditions
  user_id?: number
  api_key_id?: number
  account_id?: number
  request_type?: UsageRequestType
  stream?: boolean
  native_compaction_v2?: boolean | null
  billing_type?: number | null
  billing_mode?: string
}

export interface UserBreakdownResponse {
  users: UserBreakdownItem[]
  start_date: string
  end_date: string
}

export async function getUserBreakdown(params: UserBreakdownParams): Promise<UserBreakdownResponse> {
  const { data } = await apiClient.get<UserBreakdownResponse>('/admin/dashboard/user-breakdown', {
    params
  })
  return data
}

/**
 * Get dashboard snapshot v2 (aggregated response for heavy admin pages).
 */
export async function getSnapshotV2(params?: DashboardSnapshotV2Params): Promise<DashboardSnapshotV2Response> {
  const { data } = await apiClient.get<DashboardSnapshotV2Response>('/admin/dashboard/snapshot-v2', {
    params
  })
  return data
}

export interface ApiKeyTrendParams extends TrendParams {
  limit?: number
}

export interface ApiKeyTrendResponse {
  trend: ApiKeyUsageTrendPoint[]
  start_date: string
  end_date: string
  granularity: string
}

/**
 * Get API key usage trend data
 * @param params - Query parameters for filtering
 * @returns API key usage trend data
 */
export async function getApiKeyUsageTrend(
  params?: ApiKeyTrendParams
): Promise<ApiKeyTrendResponse> {
  const { data } = await apiClient.get<ApiKeyTrendResponse>('/admin/dashboard/api-keys-trend', {
    params
  })
  return data
}

export interface UserTrendParams extends TrendParams {
  limit?: number
  metric?: 'tokens' | 'actual_cost'
}

export interface UserTrendResponse {
  trend: UserUsageTrendPoint[]
  start_date: string
  end_date: string
  granularity: string
}

export interface UserSpendingRankingParams
  extends Pick<TrendParams, 'start_date' | 'end_date' | 'billing_mode'> {
  limit?: number
}

/**
 * Get user usage trend data
 * @param params - Query parameters for filtering
 * @returns User usage trend data
 */
export async function getUserUsageTrend(params?: UserTrendParams): Promise<UserTrendResponse> {
  const { data } = await apiClient.get<UserTrendResponse>('/admin/dashboard/users-trend', {
    params
  })
  return data
}

/**
 * Get user spending ranking data
 * @param params - Query parameters for filtering
 * @returns User spending ranking data
 */
export async function getUserSpendingRanking(
  params?: UserSpendingRankingParams
): Promise<UserSpendingRankingResponse> {
  const { data } = await apiClient.get<UserSpendingRankingResponse>('/admin/dashboard/users-ranking', {
    params
  })
  return data
}

export interface PlatformUsage {
  platform: string
  today_actual_cost: number
  total_actual_cost: number
}

export interface BatchUserUsageStats {
  user_id: number
  today_actual_cost: number
  total_actual_cost: number
  by_platform?: PlatformUsage[]
}

export interface BatchUsersUsageResponse {
  stats: Record<string, BatchUserUsageStats>
}

/**
 * Get batch usage stats for multiple users
 * @param userIds - Array of user IDs
 * @returns Usage stats map keyed by user ID
 */
export async function getBatchUsersUsage(userIds: number[]): Promise<BatchUsersUsageResponse> {
  const { data } = await apiClient.post<BatchUsersUsageResponse>('/admin/dashboard/users-usage', {
    user_ids: userIds
  })
  return data
}

export interface BatchApiKeyUsageStats {
  api_key_id: number
  today_actual_cost: number
  total_actual_cost: number
}

export interface BatchApiKeysUsageResponse {
  stats: Record<string, BatchApiKeyUsageStats>
}

/**
 * Get batch usage stats for multiple API keys
 * @param apiKeyIds - Array of API key IDs
 * @returns Usage stats map keyed by API key ID
 */
export async function getBatchApiKeysUsage(
  apiKeyIds: number[]
): Promise<BatchApiKeysUsageResponse> {
  const { data } = await apiClient.post<BatchApiKeysUsageResponse>(
    '/admin/dashboard/api-keys-usage',
    {
      api_key_ids: apiKeyIds
    }
  )
  return data
}

export interface AccountPoolGroupRef {
  id: number
  name: string
  platform: string
  rate_multiplier: number
}

export interface AccountPoolOverviewItem {
  account_id: number
  name: string
  platform: string
  type: string
  status: string
  schedulable: boolean
  priority: number
  rate_multiplier: number
  error_message?: string
  groups: AccountPoolGroupRef[]
  requests: number
  total_tokens: number
  cost: number
  actual_cost: number
  account_cost: number
  upstream_billing_probe_enabled: boolean
  upstream_billing_rate_sync_enabled: boolean
  upstream_billing_probe?: UpstreamBillingProbeSnapshot | null
  probe_resolved_rate?: number | null
  rate_mismatch?: boolean
  openai_long_context_billing_enabled?: boolean | null
  runway_metadata?: Record<string, any> | null
  runway_cost_basis?: RunwayCostBasis | null
}

export interface RunwayCostBasis {
  account_cost_usd: number
  total_credits: number
  cost_per_credit_usd: number
}

export interface RunwayGlobalCostConfig {
  default_account_cost_usd: number
  default_total_credits: number
  default_cost_per_credit_usd: number
}

export type RunwayPricingMode = 'inherit' | 'auto_cost' | 'fixed_credit'
export type RunwayCostAggregation = 'max' | 'avg'

export interface RunwayPricingRule {
  mode: RunwayPricingMode
  markup_multiplier?: number
  cost_aggregation?: RunwayCostAggregation
  rounding_step_usd_100?: number
  fixed_usd_per_100_credits?: number
  min_usd_per_100_credits?: number
  max_usd_per_100_credits?: number
}

export interface RunwayModelPreviewItem {
  model: string
  display_name: string
  provider: string
  default_resolution: string
  default_duration: number
  resolutions: string[]
  credits_per_second: Record<string, number>
  prices_per_second_usd: Record<string, number>
  pricing_sources: Record<string, string>
  default_duration_cost_usd: number
  default_duration_credits: number
  default_duration_own_cost_usd: number
  default_margin_percent: number
  has_override: boolean
}

export interface RunwayGlobalPricingSummary {
  cost_config: RunwayGlobalCostConfig
  global_rule: RunwayPricingRule
  base_cost_per_100_credits_usd: number
  effective_usd_per_100_credits: number
  estimated_margin_percent: number
  is_below_cost: boolean
  sample_models: RunwayModelPreviewItem[]
}

export interface BillingSplitCategoryStat {
  category: 'token' | 'image' | 'video'
  requests: number
  input_tokens: number
  output_tokens: number
  cache_tokens: number
  total_tokens: number
  image_count: number
  video_count: number
  video_duration_seconds: number
  cost: number
  actual_cost: number
  account_cost: number
  net_revenue: number
}

export interface BillingSplitResponse {
  token: BillingSplitCategoryStat
  image: BillingSplitCategoryStat
  video: BillingSplitCategoryStat
  start_date: string
  end_date: string
}

export interface AccountPoolOverviewSummary {
  total_accounts: number
  active_accounts: number
  api_key_accounts: number
  probed_api_key_accounts: number
  rate_mismatch_accounts?: number
  total_requests: number
  total_tokens: number
  total_actual_cost: number
  total_account_cost: number
  global_upstream_billing_probe_enabled: boolean
}

export interface AccountPoolOverviewResponse {
  items: AccountPoolOverviewItem[]
  summary: AccountPoolOverviewSummary
  start_date: string
  end_date: string
}

export interface AccountPoolOverviewParams {
  start_date?: string
  end_date?: string
  timezone?: string
  platform?: string
  status?: string
  billing_mode?: string
}

/**
 * Get per-account pool routing stats combined with upstream billing rate snapshots
 */
export async function getAccountPoolOverview(
  params?: AccountPoolOverviewParams
): Promise<AccountPoolOverviewResponse> {
  const { data } = await apiClient.get<AccountPoolOverviewResponse>('/admin/dashboard/account-pool', {
    params
  })
  return data
}

/**
 * Get independent text/image/video billing ledgers for the admin dashboard
 */
export async function getBillingSplit(params?: {
  start_date?: string
  end_date?: string
  timezone?: string
}): Promise<BillingSplitResponse> {
  const { data } = await apiClient.get<BillingSplitResponse>('/admin/dashboard/billing-split', {
    params
  })
  return data
}

/**
 * Get system-wide default Runway own-account acquisition cost configuration
 */
export async function getRunwayCostConfig(): Promise<RunwayGlobalCostConfig> {
  const { data } = await apiClient.get<RunwayGlobalCostConfig>('/admin/runway/cost-config')
  return data
}

/**
 * Update system-wide default Runway own-account acquisition cost configuration
 */
export async function updateRunwayCostConfig(payload: {
  default_account_cost_usd: number
  default_total_credits: number
}): Promise<RunwayGlobalCostConfig> {
  const { data } = await apiClient.put<RunwayGlobalCostConfig>('/admin/runway/cost-config', payload)
  return data
}

/**
 * Get global default Runway auto-cost pricing policy and sample model prices
 */
export async function getRunwayPricingConfig(): Promise<RunwayGlobalPricingSummary> {
  const { data } = await apiClient.get<RunwayGlobalPricingSummary>('/admin/runway/pricing-config')
  return data
}

/**
 * Update global default Runway auto-cost pricing policy (and optionally global cost basis)
 */
export async function updateRunwayPricingConfig(
  payload: RunwayPricingRule & {
    default_account_cost_usd?: number
    default_total_credits?: number
  }
): Promise<RunwayGlobalPricingSummary> {
  const { data } = await apiClient.put<RunwayGlobalPricingSummary>('/admin/runway/pricing-config', payload)
  return data
}

export const dashboardAPI = {
  getStats,
  getRealtimeMetrics,
  getUsageTrend,
  getModelStats,
  getGroupStats,
  getAccountPoolOverview,
  getBillingSplit,
  getRunwayCostConfig,
  updateRunwayCostConfig,
  getRunwayPricingConfig,
  updateRunwayPricingConfig,
  getSnapshotV2,
  getApiKeyUsageTrend,
  getUserUsageTrend,
  getUserSpendingRanking,
  getBatchUsersUsage,
  getBatchApiKeysUsage
}

export default dashboardAPI
