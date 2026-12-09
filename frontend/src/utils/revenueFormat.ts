/**
 * Helpers for computing and formatting admin-only net revenue (gross profit):
 *   netRevenue = userPaid (actual_cost) - upstreamCost (account_cost)
 */

const ZERO_EPSILON = 1e-6

export function toFiniteAmount(value: unknown): number {
  const num = Number(value)
  return Number.isFinite(num) ? num : 0
}

export function calcNetRevenue(actualCost: unknown, accountCost: unknown): number {
  const diff = toFiniteAmount(actualCost) - toFiniteAmount(accountCost)
  return Math.abs(diff) < ZERO_EPSILON ? 0 : diff
}

export function formatCompactUsd(absValue: number): string {
  const v = Math.abs(toFiniteAmount(absValue))
  if (v >= 1000) return `${(v / 1000).toFixed(2)}K`
  if (v >= 1) return v.toFixed(2)
  if (v >= 0.01) return v.toFixed(3)
  return v.toFixed(4)
}

export function formatSignedNetRevenue(actualCost: unknown, accountCost: unknown, fixedDecimals?: number): string {
  const diff = calcNetRevenue(actualCost, accountCost)
  const formatted = fixedDecimals != null ? Math.abs(diff).toFixed(fixedDecimals) : formatCompactUsd(diff)
  if (diff > 0) return `+$${formatted}`
  if (diff < 0) return `-$${formatted}`
  return `$${formatted}`
}

export function netRevenueTextClass(actualCost: unknown, accountCost: unknown): string {
  const diff = calcNetRevenue(actualCost, accountCost)
  if (diff > 0) return 'text-emerald-600 dark:text-emerald-400 font-medium'
  if (diff < 0) return 'text-red-600 dark:text-red-400 font-medium'
  return 'text-gray-500 dark:text-gray-400'
}

export function formatProfitMargin(actualCost: unknown, accountCost: unknown): string {
  const paid = toFiniteAmount(actualCost)
  const diff = calcNetRevenue(actualCost, accountCost)
  if (paid <= ZERO_EPSILON) {
    return diff === 0 ? '0.0%' : '-100.0%'
  }
  return `${((diff / paid) * 100).toFixed(1)}%`
}
