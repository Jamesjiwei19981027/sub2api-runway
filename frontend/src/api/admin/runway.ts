/**
 * Admin Runway API endpoints
 * Exchanges Runway credentials for a website session JWT and workspace info.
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
}

export interface RunwayLoginRequest {
  identifier: string
  password: string
  proxy_id?: number | null
}

export interface RunwayLoginResponse {
  access_token: string
  expires_at?: number
  user_id?: string
  email?: string
  username?: string
  teams: RunwayWorkspaceInfo[]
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
  const { data } = await apiClient.post<RunwayLoginResponse>('/admin/runway/login', body, {
    timeout: RUNWAY_LOGIN_TIMEOUT_MS
  })
  return data
}

export const runwayAPI = {
  login: loginRunwayAccount
}

export default runwayAPI
