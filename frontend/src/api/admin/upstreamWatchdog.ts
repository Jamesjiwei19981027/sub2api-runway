import { apiClient } from '../client'

export interface UpstreamWatchdogConfig {
  enabled: boolean
  success_rate_threshold: number
  window_minutes: number
  min_samples: number
  check_interval_seconds: number
  cooldown_minutes: number
  probe_enabled: boolean
  probe_interval_seconds: number
  notify_on_recovery: boolean
  alert_emails: string[]
  email_disabled_account_ids: number[]
}

export interface UpstreamProbeGroupRef {
  id: number
  name: string
}

export interface UpstreamProbePoint {
  checked_at: string
  ok: boolean
  degraded?: boolean
  latency_ms: number
  status_code?: number
  error?: string
}

export interface UpstreamAccountProbeStatus {
  account_id: number
  account_name: string
  platform: string
  account_type: string
  account_status: string
  schedulable: boolean
  groups: UpstreamProbeGroupRef[]
  probe_supported: boolean
  probe_status: 'ok' | 'degraded' | 'error' | 'untested'
  last_latency_ms: number
  last_status_code?: number
  last_error?: string
  last_checked_at?: string | null
  probe_success_rate?: number | null
  probe_success_count: number
  probe_total_count: number
  history: UpstreamProbePoint[]
  runway_credits_remaining?: number | null
  alerting: boolean
  email_notifications_enabled: boolean
}

export interface UpstreamTrafficHealthRow {
  target_key: string
  platform: string
  group_id?: number | null
  group_name: string
  success_requests: number
  error_requests: number
  total_requests: number
  success_rate: number
  ttft_p50_ms?: number | null
  alerting: boolean
  status: 'healthy' | 'warning' | 'alerting' | 'idle'
  health_score?: number | null
}

export interface UpstreamWatchdogAlertEvent {
  id: string
  target_key: string
  target_name: string
  platform: string
  source: 'traffic' | 'probe' | 'test'
  event_type: 'alert' | 'recovery' | 'test'
  success_rate: number
  threshold: number
  success_count: number
  total_count: number
  message: string
  recipients: string[]
  email_sent: boolean
  email_error?: string
  created_at: string
}

export interface UpstreamWatchdogStatusResponse {
  config: UpstreamWatchdogConfig
  smtp_configured: boolean
  admin_emails: string[]
  last_run_at?: string | null
  last_probe_at?: string | null
  alerting_count: number
  accounts: UpstreamAccountProbeStatus[]
  traffic_channels: UpstreamTrafficHealthRow[]
  events: UpstreamWatchdogAlertEvent[]
}

export const upstreamWatchdogAPI = {
  async getStatus(): Promise<UpstreamWatchdogStatusResponse> {
    const { data } = await apiClient.get<UpstreamWatchdogStatusResponse>('/admin/upstream-watchdog/status')
    return data
  },
  async getConfig(): Promise<UpstreamWatchdogConfig> {
    const { data } = await apiClient.get<UpstreamWatchdogConfig>('/admin/upstream-watchdog/config')
    return data
  },
  async updateConfig(payload: UpstreamWatchdogConfig): Promise<UpstreamWatchdogConfig> {
    const { data } = await apiClient.put<UpstreamWatchdogConfig>('/admin/upstream-watchdog/config', payload)
    return data
  },
  async setAccountEmailNotifications(accountId: number, enabled: boolean): Promise<UpstreamWatchdogConfig> {
    const { data } = await apiClient.put<UpstreamWatchdogConfig>(`/admin/upstream-watchdog/accounts/${accountId}/email-notifications`, { enabled })
    return data
  },
  async triggerProbe(accountId = 0): Promise<UpstreamWatchdogStatusResponse> {
    const { data } = await apiClient.post<UpstreamWatchdogStatusResponse>('/admin/upstream-watchdog/probe', {
      account_id: accountId
    })
    return data
  },
  async triggerCheck(): Promise<UpstreamWatchdogStatusResponse> {
    const { data } = await apiClient.post<UpstreamWatchdogStatusResponse>('/admin/upstream-watchdog/check')
    return data
  },
  async sendTestEmail(email?: string): Promise<UpstreamWatchdogAlertEvent> {
    const { data } = await apiClient.post<UpstreamWatchdogAlertEvent>('/admin/upstream-watchdog/test-email', {
      email: email || ''
    })
    return data
  }
}
