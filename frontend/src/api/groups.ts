/**
 * User Groups API endpoints (non-admin)
 * Handles group-related operations for regular users
 */

import { apiClient } from './client'
import type { Group, PublicGroupDynamicRate } from '@/types'

/**
 * Get available groups that the current user can bind to API keys
 * This returns groups based on user's permissions:
 * - Standard groups: public (non-exclusive) or explicitly allowed
 * - Subscription groups: user has active subscription
 * @returns List of available groups
 */
export async function getAvailable(): Promise<Group[]> {
  const { data } = await apiClient.get<Group[]>('/groups/available')
  return data
}

/**
 * Get current user's custom group rate multipliers
 * @returns Map of group_id to custom rate_multiplier
 */
export async function getUserGroupRates(): Promise<Record<number, number>> {
  const { data } = await apiClient.get<Record<number, number> | null>('/groups/rates')
  return data || {}
}

/**
 * @deprecated Dynamic group rates are admin-only and never exposed to regular users.
 * The backend always returns `{}` on `/groups/dynamic-rates`. Do not render dynamic
 * rate information in user-facing views.
 */
export async function getDynamicRates(): Promise<Record<number, PublicGroupDynamicRate>> {
  const { data } = await apiClient.get<Record<number, PublicGroupDynamicRate> | null>('/groups/dynamic-rates')
  return data || {}
}

export const userGroupsAPI = {
  getAvailable,
  getUserGroupRates,
  getDynamicRates
}

export default userGroupsAPI
