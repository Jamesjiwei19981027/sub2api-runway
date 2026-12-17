import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import GroupDynamicRatePanel from '../GroupDynamicRatePanel.vue'

const mockGetDynamicRate = vi.fn()
const mockUpdateDynamicRate = vi.fn()
const mockSyncDynamicRateNow = vi.fn()

vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: {
      getDynamicRate: (...args: unknown[]) => mockGetDynamicRate(...args),
      updateDynamicRate: (...args: unknown[]) => mockUpdateDynamicRate(...args),
      syncDynamicRateNow: (...args: unknown[]) => mockSyncDynamicRateNow(...args)
    }
  }
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

const sampleDetail = {
  group_id: 10,
  group_name: 'Plus Pool',
  group_rate_multiplier: 0.1,
  config: {
    enabled: true,
    upstream_aggregation: 'max' as const,
    markup_multiplier: 1.5,
    vip_min_markup: 1.15,
    min_rate: 0.1,
    max_rate: 0.35,
    step: 0.01,
    min_change_percent: 3,
    cooldown_minutes: 5,
    confirm_cycles: 1,
    auto_enable_account_probes: true
  },
  state: {
    last_upstream_ref_rate: 0.13,
    last_upstream_account_count: 2,
    current_rate: 0.2,
    vip_floor_rate: 0.15,
    recent_events: [
      {
        timestamp: '2026-12-17T02:20:00Z',
        old_rate: 0.1,
        new_rate: 0.2,
        old_vip_floor: 0.06,
        new_vip_floor: 0.15,
        upstream_ref_rate: 0.13,
        account_count: 2,
        trigger: 'probe',
        reason: 'upstream_max=0.1300'
      }
    ]
  },
  preview_upstream_ref: 0.13,
  preview_target_rate: 0.2,
  preview_vip_floor_rate: 0.15,
  preview_account_count: 2,
  upstream_accounts: [
    {
      account_id: 1,
      account_name: 'juxing-plus3',
      account_type: 'apikey',
      status: 'active',
      schedulable: true,
      effective_rate: 0.13,
      probe_enabled: true,
      rate_sync_enabled: true,
      probe_status: 'ok',
      probe_source: 'newapi_usage_delta',
      upstream_balance_usd: 211.04,
      token_inflation_anomaly: {
        suspect: true,
        anomaly_count: 2,
        last_anomalous_cached_tokens: 6963,
        last_anomaly_at: '2026-12-17T02:18:00Z'
      }
    },
    {
      account_id: 2,
      account_name: 'juxing-backup',
      account_type: 'apikey',
      status: 'active',
      schedulable: true,
      effective_rate: 0.05,
      probe_enabled: true,
      rate_sync_enabled: true,
      probe_status: 'ok',
      probe_source: 'sub2api'
    }
  ]
}

describe('GroupDynamicRatePanel', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    mockGetDynamicRate.mockReset()
    mockUpdateDynamicRate.mockReset()
    mockSyncDynamicRateNow.mockReset()
  })

  it('loads detail, renders live preview + NewAPI/inflation badges, and syncs on button click', async () => {
    mockGetDynamicRate.mockResolvedValueOnce(sampleDetail)
    mockUpdateDynamicRate.mockResolvedValueOnce(sampleDetail)
    mockSyncDynamicRateNow.mockResolvedValueOnce(sampleDetail)

    const wrapper = mount(GroupDynamicRatePanel, {
      props: { groupId: 10, subscriptionType: 'standard' }
    })
    await flushPromises()

    expect(mockGetDynamicRate).toHaveBeenCalledWith(10)
    expect(wrapper.get('[data-testid="dynamic-rate-display-value"]').text()).toBe('0.10x')
    expect(wrapper.get('[data-testid="dynamic-rate-current-billing"]').text()).toBe('0.20x')
    expect(wrapper.text()).toContain('0.13x')
    expect(wrapper.text()).toContain('0.20x')
    expect(wrapper.text()).toContain('0.15x')
    expect(wrapper.text()).toContain('NewAPI')
    expect(wrapper.text()).toContain('$211.04')
    expect(wrapper.text()).toContain('admin.accounts.upstreamBilling.tokenInflationBadge')

    // Switch aggregation to avg -> (0.13 + 0.05) / 2 = 0.09 -> 0.09 * 1.5 = 0.135 -> 0.14x (above display 0.10x), VIP floor 0.11x
    await wrapper.find('select').setValue('avg')
    expect(wrapper.text()).toContain('0.09x')
    expect(wrapper.get('[data-testid="dynamic-rate-preview-target"]').text()).toBe('0.14x')
    expect(wrapper.text()).toContain('0.11x')

    const buttons = wrapper.findAll('button')
    await buttons[0].trigger('click') // Sync Now
    await flushPromises()
    expect(mockSyncDynamicRateNow).toHaveBeenCalledWith(10)
    expect(wrapper.emitted('synced')).toHaveLength(1)

    await buttons[1].trigger('click') // Save & Sync Now
    await flushPromises()
    expect(mockUpdateDynamicRate).toHaveBeenCalledWith(10, expect.objectContaining({
      enabled: true,
      upstream_aggregation: 'avg',
      apply_now: true
    }))
    expect(wrapper.emitted('synced')).toHaveLength(2)
  })

  it('disables configuration for subscription groups', async () => {
    mockGetDynamicRate.mockResolvedValueOnce({ ...sampleDetail, config: { ...sampleDetail.config, enabled: false } })
    const wrapper = mount(GroupDynamicRatePanel, {
      props: { groupId: 10, subscriptionType: 'subscription' }
    })
    await flushPromises()

    expect(wrapper.text()).toContain('admin.groups.dynamicRate.subscriptionUnsupported')
    expect((wrapper.find('input[type="checkbox"]').element as HTMLInputElement).disabled).toBe(true)
  })

  it('shows peak-rate overlap warning when both dynamic rate and peak rate are enabled', async () => {
    mockGetDynamicRate.mockResolvedValueOnce(sampleDetail)
    const wrapper = mount(GroupDynamicRatePanel, {
      props: { groupId: 10, subscriptionType: 'standard', peakRateEnabled: true }
    })
    await flushPromises()

    expect(wrapper.find('[data-testid="dynamic-rate-peak-warning"]').exists()).toBe(true)
  })

  it('floors computed target rate at static displayRate when upstream is cheap', async () => {
    mockGetDynamicRate.mockResolvedValueOnce({
      ...sampleDetail,
      group_rate_multiplier: 0.15,
      config: { ...sampleDetail.config, upstream_aggregation: 'avg' as const, min_rate: 0.1 }
    })
    const wrapper = mount(GroupDynamicRatePanel, {
      props: { groupId: 10, subscriptionType: 'standard', displayRate: 0.15 }
    })
    await flushPromises()

    // avg upstream = 0.09 -> 0.09 * 1.5 = 0.135 -> 0.14x, but floored at static displayRate 0.15x!
    expect(wrapper.get('[data-testid="dynamic-rate-display-value"]').text()).toBe('0.15x')
    expect(wrapper.get('[data-testid="dynamic-rate-preview-target"]').text()).toBe('0.15x')
  })
})
