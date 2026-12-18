import { apiClient } from '../client'

export type PolicyGuardScope = 'video_only' | 'media_only' | 'all'

export interface PolicyPenaltyConfig {
  enabled: boolean
  builtin_guard_enabled: boolean
  builtin_guard_scope: PolicyGuardScope
  penalize_text_upstream: boolean
  warning_threshold: number
  tier1_multiplier: number
  tier2_multiplier: number
  text_base_penalty_usd: number
  image_base_penalty_usd: number
  video_base_penalty_usd: number
  send_warning_email: boolean
  custom_blocked_terms: string[]
}

export interface PolicyPenaltyUserState {
  user_id: number
  user_email: string
  username: string
  violation_count: number
  current_multiplier: number
  next_multiplier: number
  total_penalty_usd: number
  warning_email_sent_at?: string | null
  last_violation_at?: string | null
  last_reason: string
  last_model: string
  last_source: string
}

export interface PolicyPenaltyEvent {
  id: number
  user_id: number
  user_email: string
  api_key_id?: number | null
  group_id?: number | null
  request_id: string
  source: string
  request_type: string
  protocol: string
  model: string
  reason: string
  violation_number: number
  base_cost_usd: number
  multiplier: number
  charged_cost_usd: number
  email_sent: boolean
  created_at: string
}

export interface PolicyPenaltyUsersResponse {
  items: PolicyPenaltyUserState[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface PolicyPenaltyEventsResponse {
  items: PolicyPenaltyEvent[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface PublishPolicyAnnouncementResponse {
  id: number
  title: string
  status: string
}

export async function getConfig(): Promise<PolicyPenaltyConfig> {
  const { data } = await apiClient.get<PolicyPenaltyConfig>('/admin/risk-control/penalty/config')
  return data
}

export async function updateConfig(payload: PolicyPenaltyConfig): Promise<PolicyPenaltyConfig> {
  const { data } = await apiClient.put<PolicyPenaltyConfig>('/admin/risk-control/penalty/config', payload)
  return data
}

export async function listUsers(params: {
  page?: number
  page_size?: number
  search?: string
} = {}): Promise<PolicyPenaltyUsersResponse> {
  const { data } = await apiClient.get<PolicyPenaltyUsersResponse>('/admin/risk-control/penalty/users', {
    params,
  })
  return data
}

export async function resetUser(userID: number): Promise<{ reset: boolean; user_id: number }> {
  const { data } = await apiClient.post<{ reset: boolean; user_id: number }>(
    `/admin/risk-control/penalty/users/${userID}/reset`
  )
  return data
}

export async function listEvents(params: {
  page?: number
  page_size?: number
  user_id?: number
} = {}): Promise<PolicyPenaltyEventsResponse> {
  const { data } = await apiClient.get<PolicyPenaltyEventsResponse>('/admin/risk-control/penalty/events', {
    params,
  })
  return data
}

export async function publishAnnouncement(): Promise<PublishPolicyAnnouncementResponse> {
  const { data } = await apiClient.post<PublishPolicyAnnouncementResponse>(
    '/admin/risk-control/penalty/publish-announcement'
  )
  return data
}

export const policyPenaltyAPI = {
  getConfig,
  updateConfig,
  listUsers,
  resetUser,
  listEvents,
  publishAnnouncement,
}

export default policyPenaltyAPI
