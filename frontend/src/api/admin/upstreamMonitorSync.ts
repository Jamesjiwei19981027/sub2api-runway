import { apiClient } from '../client'

export interface UpstreamMonitorGroupOverride {
  display_name?: string
  description?: string
  hidden?: boolean
}

export interface UpstreamMonitorSyncConfigView {
  enabled: boolean
  upstream_base_url: string
  has_bearer_token: boolean
  bearer_token_preview?: string
  upstream_email?: string
  has_password: boolean
  sync_interval_minutes: number
  sync_offset_minutes: number
  timezone: string
  show_account_pool: boolean
  hide_upstream_pricing_text: boolean
  group_overrides: Record<string, UpstreamMonitorGroupOverride>
}

export interface UpstreamMonitorSyncConfigInput {
  enabled: boolean
  upstream_base_url: string
  bearer_token?: string
  clear_bearer_token?: boolean
  upstream_email?: string
  upstream_password?: string
  clear_password?: boolean
  sync_interval_minutes: number
  sync_offset_minutes: number
  timezone: string
  show_account_pool: boolean
  hide_upstream_pricing_text: boolean
  group_overrides: Record<string, UpstreamMonitorGroupOverride>
}

export interface UpstreamMonitorDetectedGroup {
  monitor_id: number
  group_id: number
  monitor_name: string
  raw_group_name: string
  platform: string
  artwork_count: number
  account_count: number
}

export interface UpstreamMonitorSyncStatus {
  enabled: boolean
  has_credentials: boolean
  syncing: boolean
  last_sync_at?: string
  last_success_at?: string
  next_sync_at?: string
  last_error?: string
  consecutive_failures: number
  group_count: number
  artwork_count: number
  claude_pool_count: number
  group_pool_counts?: Record<string, number>
  detected_groups?: UpstreamMonitorDetectedGroup[]
  sync_schedule_summary: string
}

export const upstreamMonitorSyncAPI = {
  async getConfig(): Promise<UpstreamMonitorSyncConfigView> {
    const { data } = await apiClient.get<UpstreamMonitorSyncConfigView>('/admin/upstream-monitor-sync/config')
    return data
  },

  async updateConfig(input: UpstreamMonitorSyncConfigInput): Promise<UpstreamMonitorSyncConfigView> {
    const { data } = await apiClient.put<UpstreamMonitorSyncConfigView>('/admin/upstream-monitor-sync/config', input)
    return data
  },

  async getStatus(): Promise<UpstreamMonitorSyncStatus> {
    const { data } = await apiClient.get<UpstreamMonitorSyncStatus>('/admin/upstream-monitor-sync/status')
    return data
  },

  async triggerSync(): Promise<UpstreamMonitorSyncStatus> {
    const { data } = await apiClient.post<UpstreamMonitorSyncStatus>('/admin/upstream-monitor-sync/sync')
    return data
  },
}
