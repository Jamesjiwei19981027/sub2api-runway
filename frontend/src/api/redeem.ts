/**
 * Redeem code API endpoints
 * Handles redeem code redemption for users
 */

import { apiClient } from './client'
import type { PaginatedResponse, RedeemCodeRequest } from '@/types'

export interface RedeemHistoryItem {
  id: number
  code: string
  type: string
  value: number
  status: string
  used_at: string
  created_at: string
  // Notes from admin for admin_balance/admin_concurrency types
  notes?: string
  // External Liandong Shop order number parsed from notes ([LD:...])
  liandong_order_no?: string
  // Subscription-specific fields
  group_id?: number
  validity_days?: number
  group?: {
    id: number
    name: string
  }
}

/**
 * Redeem a code
 * @param code - Redeem code string
 * @param liandongOrderNo - Optional Liandong Shop order number for order matching
 * @returns Redemption result with updated balance or concurrency
 */
export async function redeem(code: string, liandongOrderNo?: string): Promise<{
  message: string
  type: string
  value: number
  new_balance?: number
  new_concurrency?: number
  liandong_order_no?: string
}> {
  const payload: RedeemCodeRequest = { code }
  const trimmedOrderNo = liandongOrderNo?.trim()
  if (trimmedOrderNo) {
    payload.liandong_order_no = trimmedOrderNo
  }

  const { data } = await apiClient.post<{
    message: string
    type: string
    value: number
    new_balance?: number
    new_concurrency?: number
    liandong_order_no?: string
  }>('/redeem', payload)

  return data
}

/**
 * Bind or update the Liandong Shop order number on a user's redeemed code record
 */
export async function bindLiandongOrderNo(id: number, liandongOrderNo: string): Promise<RedeemHistoryItem> {
  const { data } = await apiClient.put<RedeemHistoryItem>(`/redeem/history/${id}/order-no`, {
    liandong_order_no: liandongOrderNo.trim()
  })
  return data
}

/**
 * Get user's redemption history
 * @returns The requested page of redeemed codes and the total count
 */
export async function getHistory(page = 1, pageSize = 20): Promise<PaginatedResponse<RedeemHistoryItem>> {
  const { data } = await apiClient.get<PaginatedResponse<RedeemHistoryItem>>('/redeem/history', {
    params: { page, page_size: pageSize }
  })
  return data
}

export const redeemAPI = {
  redeem,
  getHistory,
  bindLiandongOrderNo
}

export default redeemAPI
