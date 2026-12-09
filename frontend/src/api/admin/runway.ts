/**
 * Admin Runway API endpoints
 * Exchanges Runway credentials or inspects SSO session tokens for website JWT,
 * available workspaces, plans, and credit balances.
 */

import { apiClient } from '../client'

export interface RunwayWorkspaceInfo {
  id: string
  username?: string
  team_name?: string
  email?: string
  current_plan?: string
  plan_expiration?: string
  credits_remaining?: number
  credits_permitted?: number
  bound_account_id?: number
  bound_account_name?: string
}

export interface RunwayMetadata {
  team_id?: string
  team_name?: string
  current_plan?: string
  plan_expiration?: string
  credits_remaining?: number
  credits_permitted?: number
  user_id?: string
  email?: string
  username?: string
  updated_at?: number
}

export interface RunwayLoginRequest {
  identifier: string
  password: string
  proxy_id?: number | null
  exclude_account_id?: number | null
}

export interface RunwayInspectRequest {
  raw_input: string
  proxy_id?: number | null
  exclude_account_id?: number | null
}

export interface RunwayLoginResponse {
  access_token: string
  expires_at?: number
  user_id?: string
  email?: string
  username?: string
  teams: RunwayWorkspaceInfo[]
  warnings?: string[]
}

export interface RunwayAccountInspectResponse {
  expires_at?: number
  user_id?: string
  email?: string
  username?: string
  current_team_id?: string
  teams: RunwayWorkspaceInfo[]
  warnings?: string[]
  unsettled_task_count: number
  updated_at: number
  metadata?: RunwayMetadata
}

const RUNWAY_LOGIN_TIMEOUT_MS = 45_000

export async function loginRunwayAccount(payload: RunwayLoginRequest): Promise<RunwayLoginResponse> {
  const body: Record<string, unknown> = {
    identifier: payload.identifier.trim(),
    password: payload.password
  }
  if (payload.proxy_id && payload.proxy_id > 0) {
    body.proxy_id = payload.proxy_id
  }
  if (payload.exclude_account_id && payload.exclude_account_id > 0) {
    body.exclude_account_id = payload.exclude_account_id
  }
  const { data } = await apiClient.post<RunwayLoginResponse>('/admin/runway/login', body, {
    timeout: RUNWAY_LOGIN_TIMEOUT_MS
  })
  return data
}

export async function inspectRunwayToken(payload: RunwayInspectRequest): Promise<RunwayLoginResponse> {
  const body: Record<string, unknown> = {
    raw_input: payload.raw_input.trim()
  }
  if (payload.proxy_id && payload.proxy_id > 0) {
    body.proxy_id = payload.proxy_id
  }
  if (payload.exclude_account_id && payload.exclude_account_id > 0) {
    body.exclude_account_id = payload.exclude_account_id
  }
  const { data } = await apiClient.post<RunwayLoginResponse>('/admin/runway/inspect', body, {
    timeout: RUNWAY_LOGIN_TIMEOUT_MS
  })
  return data
}

export async function inspectRunwayAccount(
  accountId: number,
  proxyId?: number | null
): Promise<RunwayAccountInspectResponse> {
  const body: Record<string, unknown> = {}
  if (proxyId !== undefined) {
    body.proxy_id = proxyId && proxyId > 0 ? proxyId : 0
  }
  const { data } = await apiClient.post<RunwayAccountInspectResponse>(
    `/admin/accounts/${accountId}/runway/inspect`,
    body,
    { timeout: RUNWAY_LOGIN_TIMEOUT_MS }
  )
  return data
}

export const runwayAPI = {
  login: loginRunwayAccount,
  inspectToken: inspectRunwayToken,
  inspectAccount: inspectRunwayAccount
}

export default runwayAPI
