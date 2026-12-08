import { beforeEach, describe, expect, it, vi } from 'vitest'
import { clearViewCache, readViewCache, removeViewCache, writeViewCache } from '../viewCache'

describe('viewCache (user-scoped SWR view cache)', () => {
  beforeEach(() => {
    localStorage.clear()
    sessionStorage.clear()
    clearViewCache()
    vi.useRealTimers()
  })

  it('persists view data into both memory and sessionStorage for the signed-in user', () => {
    localStorage.setItem('auth_user', JSON.stringify({ id: 42 }))
    writeViewCache('user.dashboard.stats', { total_requests: 12 })

    expect(readViewCache<{ total_requests: number }>('user.dashboard.stats')).toEqual({
      total_requests: 12
    })
    expect(sessionStorage.getItem('sub2api_vcache:user.dashboard.stats')).toContain('"userId":"42"')
  })

  it('isolates cached data across different users and clears cleanly on logout', () => {
    localStorage.setItem('auth_user', JSON.stringify({ id: 101 }))
    writeViewCache('user.keys.default', { items: ['key-a'] })
    expect(readViewCache('user.keys.default')).toEqual({ items: ['key-a'] })

    // Switching to another user must never leak previous user cache
    localStorage.setItem('auth_user', JSON.stringify({ id: 202 }))
    expect(readViewCache('user.keys.default')).toBeNull()

    // Logout clears both memory and sessionStorage entries
    localStorage.setItem('auth_user', JSON.stringify({ id: 101 }))
    writeViewCache('user.availableChannels', { list: ['ch-1'] })
    clearViewCache()
    expect(readViewCache('user.availableChannels')).toBeNull()
    expect(sessionStorage.getItem('sub2api_vcache:user.availableChannels')).toBeNull()
  })

  it('expires stale entries after TTL and supports single-key removal', () => {
    vi.useFakeTimers()
    localStorage.setItem('auth_user', JSON.stringify({ id: 7 }))
    writeViewCache('user.dashboard.quotas', [{ platform: 'runway' }])

    vi.advanceTimersByTime(61_000)
    expect(readViewCache('user.dashboard.quotas', 60_000)).toBeNull()

    writeViewCache('user.dashboard.quotas', [{ platform: 'openai' }])
    removeViewCache('user.dashboard.quotas')
    expect(readViewCache('user.dashboard.quotas')).toBeNull()
  })
})
