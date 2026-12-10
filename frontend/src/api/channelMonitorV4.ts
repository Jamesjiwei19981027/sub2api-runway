import { apiClient } from './client'

export interface ChannelMonitorV4Coverage {
  requested_start: string
  requested_end: string
  data_through: string
  bucket_seconds: number
}

export interface ChannelMonitorV4TTFT {
  p50_ms: number | null
}

export interface ChannelMonitorV4Metrics {
  has_requests: boolean
  success_rate?: number | null
  cache_rate?: number | null
  error_rate?: number | null
  ttft?: ChannelMonitorV4TTFT | null
}

export interface ChannelMonitorV4Health {
  ttft?: string
  cache?: string
  error_rate?: string
}

export interface ChannelMonitorV4Bucket {
  bucket_start: string
  metrics: ChannelMonitorV4Metrics
  health: ChannelMonitorV4Health
}

export interface ChannelMonitorV4Artwork {
  id?: string | number
  monitor_id?: number
  group_id?: number
  platform?: string
  model?: string
  scheduled_at?: string
  started_at?: string
  duration_ms?: number
  status?: string
  svg_content?: string
}

export interface ChannelMonitorV4Item {
  monitor_id: number
  group_id: number
  monitor_name: string
  group_name: string
  platform: string
  models: string[]
  primary_model?: string
  metrics: ChannelMonitorV4Metrics
  buckets: ChannelMonitorV4Bucket[]
  artworks?: ChannelMonitorV4Artwork[]
  has_claude_pool?: boolean
  has_group_pool?: boolean
}

export interface ChannelMonitorV4SyncMeta {
  source: 'upstream_cache' | 'local_fallback' | 'unconfigured'
  synced_at?: string
  next_sync_at?: string
  sync_interval_minutes: number
  sync_offset_minutes: number
  upstream_configured: boolean
  stale: boolean
}

export interface ChannelMonitorV4MatrixResponse {
  coverage: ChannelMonitorV4Coverage
  items: ChannelMonitorV4Item[]
  sync_meta: ChannelMonitorV4SyncMeta
}

export interface AccountPoolAccessResponse {
  visible: boolean
}

export interface ClaudeMonitorPoolColumns {
  name: boolean
  platform: boolean
  status: boolean
  usage: boolean
}

export interface ClaudeMonitorPoolAccount {
  plan: string
  status: string
  scheduled: boolean
  priority: number
  five: number
  five_end: number
  seven: number
  seven_end: number
}

export interface ClaudeMonitorPoolResponse {
  updated: number
  sync_failed: boolean
  columns: ClaudeMonitorPoolColumns
  accounts: ClaudeMonitorPoolAccount[]
}

export interface GroupAccountPoolColumns {
  name: boolean
  platform: boolean
  status: boolean
  usage: boolean
  iq: boolean
  source: boolean
}

export interface GroupAccountPoolWindow {
  window: string
  used_percent: number
  reset_at?: string
}

export interface GroupAccountPoolEstimate {
  starts_at?: string
  reset_at?: string
  initial_weekly_percent?: number
  seed?: number
  min_per_minute?: number
  max_per_minute?: number
}

export interface GroupAccountPoolAccount {
  masked_email?: string
  name?: string
  platform?: string
  plan?: string
  status?: string
  iq_answer?: number | string | null
  source?: string
  windows?: GroupAccountPoolWindow[]
  estimate?: GroupAccountPoolEstimate | null
}

export interface GroupAccountPoolResponse {
  configured: boolean
  server_time?: string
  columns: GroupAccountPoolColumns
  accounts: GroupAccountPoolAccount[]
}

export const channelMonitorV4API = {
  async getMatrix(isAdmin = false): Promise<ChannelMonitorV4MatrixResponse> {
    const endpoint = isAdmin ? '/admin/channel-monitor-v4/matrix' : '/channel-monitor-v4/matrix'
    const { data } = await apiClient.get<ChannelMonitorV4MatrixResponse>(endpoint, {
      params: { timezone: 'Asia/Shanghai' },
    })
    return data
  },

  async getAccountPoolAccess(): Promise<AccountPoolAccessResponse> {
    const { data } = await apiClient.get<AccountPoolAccessResponse>('/account-pool/access', {
      params: { timezone: 'Asia/Shanghai' },
    })
    return data
  },

  async getClaudePool(): Promise<ClaudeMonitorPoolResponse> {
    const { data } = await apiClient.get<ClaudeMonitorPoolResponse>('/channel-monitor-v4/claude-pool', {
      params: { timezone: 'Asia/Shanghai' },
    })
    return data
  },

  async getGroupPool(groupId: number): Promise<GroupAccountPoolResponse> {
    const { data } = await apiClient.get<GroupAccountPoolResponse>(`/account-pool/groups/${groupId}`, {
      params: { version: 4, timezone: 'Asia/Shanghai' },
    })
    return data
  },
}
