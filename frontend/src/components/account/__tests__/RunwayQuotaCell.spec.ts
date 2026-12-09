import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import * as runwayApi from '@/api/admin/runway'
import type { Account } from '@/types'
import RunwayQuotaCell from '../RunwayQuotaCell.vue'

function makeAccount(overrides: Partial<Account> = {}): Account {
  return {
    id: 18,
    name: 'Runway Studio',
    platform: 'runway',
    type: 'session',
    credentials: { team_id: '88005566', workspace_id: '88005566', expires_at: 1900000000 },
    extra: {
      runway_metadata: {
        team_id: '88005566',
        team_name: 'Studio Paid',
        current_plan: 'max-9.5k-monthly',
        credits_remaining: 6400,
        credits_permitted: 9500
      }
    },
    proxy_id: null,
    concurrency: 1,
    priority: 1,
    status: 'active',
    schedulable: true,
    created_at: '',
    updated_at: '',
    ...overrides
  } as Account
}

describe('RunwayQuotaCell', () => {
  it('renders persisted Runway plan and credits and refreshes live data', async () => {
    const spy = vi.spyOn(runwayApi, 'inspectRunwayAccount').mockResolvedValue({
      expires_at: 1900000000,
      current_team_id: '88005566',
      unsettled_task_count: 0,
      updated_at: 1765250000,
      teams: [],
      metadata: {
        team_id: '88005566',
        team_name: 'Studio Paid',
        current_plan: 'unlimited-monthly',
        credits_remaining: 5100,
        credits_permitted: 9500
      }
    })

    const wrapper = mount(RunwayQuotaCell, {
      props: { account: makeAccount() },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: {} })] }
    })

    expect(wrapper.get('[data-testid="runway-quota-plan"]').text()).toBe('max-9.5k-monthly')
    expect(wrapper.get('[data-testid="runway-quota-credits"]').text()).toContain('6,400 / 9,500 credits')

    await wrapper.get('[data-testid="runway-quota-refresh"]').trigger('click')
    await flushPromises()

    expect(spy).toHaveBeenCalledWith(18)
    expect(wrapper.get('[data-testid="runway-quota-plan"]').text()).toBe('unlimited-monthly')
    expect(wrapper.get('[data-testid="runway-quota-credits"]').text()).toContain('5,100 / 9,500 credits')
    const emitted = wrapper.emitted('account-updated')
    expect(emitted).toBeTruthy()
    expect((emitted?.[0]?.[0] as Account).extra?.runway_metadata).toMatchObject({
      current_plan: 'unlimited-monthly',
      credits_remaining: 5100
    })

    spy.mockRestore()
  })

  it('ignores stale cached metadata when bound workspace team_id has changed', () => {
    const wrapper = mount(RunwayQuotaCell, {
      props: {
        account: makeAccount({
          credentials: { team_id: '99999999', workspace_id: '99999999', expires_at: 1900000000 }
        })
      },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: {} })] }
    })

    expect(wrapper.find('[data-testid="runway-quota-credits"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('99999999')
  })

  it('flags expired Runway session tokens in the account table', () => {
    const wrapper = mount(RunwayQuotaCell, {
      props: {
        account: makeAccount({
          credentials: { team_id: '88005566', expires_at: 1000000000 }
        })
      },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: {} })] }
    })

    expect(wrapper.get('[data-testid="runway-quota-token-status"]').text()).toBe('Token 已过期')
  })
})
