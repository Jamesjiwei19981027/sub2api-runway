import { beforeEach, describe, expect, it, vi } from 'vitest'
import { upstreamWatchdogAPI } from '../upstreamWatchdog'

const { get, post, put } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('../../client', () => ({ apiClient: { get, post, put } }))

describe('upstream watchdog account email switch', () => {
  beforeEach(() => {
    get.mockReset()
    post.mockReset()
    put.mockReset().mockResolvedValue({ data: { email_disabled_account_ids: [42] } })
  })

  it('updates the selected account independently', async () => {
    const result = await upstreamWatchdogAPI.setAccountEmailNotifications(42, false)
    expect(put).toHaveBeenCalledWith('/admin/upstream-watchdog/accounts/42/email-notifications', { enabled: false })
    expect(result.email_disabled_account_ids).toEqual([42])
  })
})
