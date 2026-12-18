import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import UpstreamBillingRateCell from '../UpstreamBillingRateCell.vue'
import type { Account } from '@/types'

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => {
        if (key === 'admin.accounts.upstreamBilling.tokenInflationBadge') return '疑似虚标'
        if (key === 'admin.accounts.upstreamBilling.upstreamBalance') return `余额:$${params?.value}`
        if (key === 'admin.accounts.upstreamBilling.probeSourceNewAPI') return 'NewAPI反推'
        return key
      }
    })
  }
})

describe('UpstreamBillingRateCell NewAPI & token inflation anomaly', () => {
  it('displays measured NewAPI rate, upstream balance, and token inflation suspect badge', () => {
    const now = Date.parse('2026-12-17T02:30:00Z')
    const account = {
      id: 101,
      type: 'apikey',
      platform: 'openai',
      extra: {
        upstream_billing_probe_enabled: true,
        upstream_billing_probe: {
          status: 'ok',
          received_at: '2026-12-17T02:25:00Z',
          fresh_until: '2026-12-17T03:25:00Z',
          last_attempt_at: '2026-12-17T02:25:00Z',
          next_probe_at: '2026-12-17T02:55:00Z',
          data: {
            object: 'newapi.usage_delta',
            schema_version: 1,
            billing_scope: 'token',
            probe_source: 'newapi_usage_delta',
            group_rate_multiplier: 0.13,
            resolved_rate_multiplier: 0.13,
            peak_rate_enabled: false,
            effective_rate_multiplier: 0.13,
            observed_at: '2026-12-17T02:25:00Z',
            upstream_balance_usd: 211.04,
            newapi_last_window_upstream_usd: 0.13,
            newapi_last_window_local_usd: 1.0,
            newapi_last_window_requests: 5
          }
        }
      }
    } as unknown as Account

    const wrapper = mount(UpstreamBillingRateCell, {
      props: {
        account,
        now,
        tokenInflationAnomaly: {
          suspect: true,
          anomaly_count: 3,
          last_anomalous_cached_tokens: 6963,
          last_anomaly_at: '2026-12-17T02:24:00Z'
        }
      },
      global: {
        stubs: {
          HelpTooltip: { template: '<div><slot name="trigger" /><slot /></div>' },
          Icon: true
        }
      }
    })

    expect(wrapper.find('[data-testid="upstream-billing-rate"]').text()).toBe('0.13x')
    expect(wrapper.find('[data-testid="upstream-billing-token-inflation-badge"]').text()).toBe('疑似虚标')
    expect(wrapper.text()).toContain('NewAPI反推')
    expect(wrapper.text()).toContain('余额:$211.04')
  })

  it('displays single Pending label instead of placeholder 1.00x while NewAPI is awaiting traffic', () => {
    const now = Date.parse('2026-12-17T02:30:00Z')
    const account = {
      id: 102,
      type: 'apikey',
      platform: 'openai',
      extra: {
        upstream_billing_probe_enabled: true,
        upstream_billing_probe: {
          status: 'ok',
          received_at: '2026-12-17T02:25:00Z',
          fresh_until: '2026-12-17T03:25:00Z',
          last_attempt_at: '2026-12-17T02:25:00Z',
          next_probe_at: '2026-12-17T02:55:00Z',
          data: {
            object: 'newapi.usage_delta',
            schema_version: 1,
            billing_scope: 'token',
            probe_source: 'newapi_usage_delta',
            group_rate_multiplier: 1,
            resolved_rate_multiplier: 1,
            peak_rate_enabled: false,
            effective_rate_multiplier: 1,
            observed_at: '2026-12-17T02:25:00Z',
            newapi_awaiting_traffic: true
          }
        }
      }
    } as unknown as Account

    const wrapper = mount(UpstreamBillingRateCell, {
      props: { account, now },
      global: {
        stubs: {
          HelpTooltip: { template: '<div><slot name="trigger" /><slot /></div>' },
          Icon: true
        }
      }
    })

    const rateText = wrapper.find('[data-testid="upstream-billing-rate"]').text()
    expect(rateText).toBe('admin.accounts.upstreamBilling.newapiPendingBadge')
    expect(wrapper.text()).not.toContain('1.00x')
    // Must appear only once (not duplicated beside trigger)
    expect(wrapper.text().split('admin.accounts.upstreamBilling.newapiPendingBadge').length - 1).toBe(1)
  })

  it('treats legacy zero-traffic NewAPI snapshot missing newapi_last_window_requests as awaiting traffic', () => {
    const now = Date.parse('2026-12-18T04:30:00Z')
    const account = {
      id: 103,
      type: 'apikey',
      platform: 'gemini',
      extra: {
        upstream_billing_probe_enabled: true,
        upstream_billing_probe: {
          status: 'ok',
          received_at: '2026-12-18T04:25:00Z',
          fresh_until: '2026-12-18T05:25:00Z',
          last_attempt_at: '2026-12-18T04:25:00Z',
          next_probe_at: '2026-12-18T04:55:00Z',
          data: {
            object: 'newapi.usage_delta',
            schema_version: 1,
            billing_scope: 'token',
            probe_source: 'newapi_usage_delta',
            group_rate_multiplier: 1,
            resolved_rate_multiplier: 1,
            peak_rate_enabled: false,
            effective_rate_multiplier: 1,
            observed_at: '2026-12-18T04:25:00Z',
            newapi_awaiting_traffic: false
          }
        }
      }
    } as unknown as Account

    const wrapper = mount(UpstreamBillingRateCell, {
      props: { account, now },
      global: {
        stubs: {
          HelpTooltip: { template: '<div><slot name="trigger" /><slot /></div>' },
          Icon: true
        }
      }
    })

    expect(wrapper.find('[data-testid="upstream-billing-rate"]').text()).toBe('admin.accounts.upstreamBilling.newapiPendingBadge')
    expect(wrapper.text()).toContain('admin.accounts.upstreamBilling.newapiAwaitingTraffic')
    expect(wrapper.text()).not.toContain('1.00x')
  })
})
