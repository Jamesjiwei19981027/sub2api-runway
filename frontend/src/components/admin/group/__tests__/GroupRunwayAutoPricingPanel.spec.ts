import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import GroupRunwayAutoPricingPanel from '../GroupRunwayAutoPricingPanel.vue'
import { createVideoModelPricesForm } from '@/views/admin/groupsVideoModelPricing'
import type { RunwayGlobalPricingSummary, RunwayPricingRule } from '@/api/admin/dashboard'
import type { RunwayGroupPricingDetail } from '@/api/admin/groups'

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: { 'zh-CN': {}, en: {} }
})

const sampleGlobalSummary: RunwayGlobalPricingSummary = {
  cost_config: {
    default_account_cost_usd: 350,
    default_total_credits: 10000,
    default_cost_per_credit_usd: 0.035
  },
  global_rule: {
    mode: 'auto_cost',
    markup_multiplier: 1.3,
    cost_aggregation: 'max',
    rounding_step_usd_100: 0.05
  },
  base_cost_per_100_credits_usd: 3.5,
  effective_usd_per_100_credits: 4.55,
  estimated_margin_percent: 23.1,
  is_below_cost: false,
  sample_models: []
}

const sampleDetailWithAnomaly: RunwayGroupPricingDetail = {
  snapshot: {
    group_id: 12,
    group_name: 'Runway Auto',
    configured_rule: { mode: 'inherit' },
    effective_rule: {
      mode: 'auto_cost',
      markup_multiplier: 1.3,
      cost_aggregation: 'max',
      rounding_step_usd_100: 0.05
    },
    effective_mode: 'auto_cost',
    inherited_from_global: true,
    global_cost_config: sampleGlobalSummary.cost_config,
    base_cost_per_credit_usd: 0.035,
    base_cost_per_100_credits_usd: 3.5,
    cost_source: 'group_accounts',
    active_account_count: 2,
    total_runway_account_count: 3,
    has_cost_anomaly: true,
    raw_usd_per_100_credits: 4.55,
    effective_usd_per_100_credits: 4.55,
    effective_usd_per_credit: 0.0455,
    estimated_margin_percent: 23.1,
    is_below_cost: false,
    override_model_count: 0,
    legacy_static_grid_detected: false,
    accounts: [
      {
        account_id: 1,
        account_name: 'pool-normal',
        status: 'active',
        schedulable: true,
        cost_per_credit_usd: 0.035,
        cost_per_100_credits_usd: 3.5,
        cost_source: 'account',
        included_in_pool: true,
        cost_anomaly: false
      },
      {
        account_id: 2,
        account_name: 'pool-typo',
        status: 'active',
        schedulable: true,
        cost_per_credit_usd: 0.14,
        cost_per_100_credits_usd: 14.0,
        cost_source: 'account',
        included_in_pool: true,
        cost_anomaly: true,
        cost_anomaly_ratio: 4
      }
    ]
  },
  global_rule: sampleGlobalSummary.global_rule,
  models: []
}

describe('GroupRunwayAutoPricingPanel (Minimal Two-Block UI)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('shows account cost and selling price per 10,000 credits and supports switching markup vs custom price', async () => {
    const form = createVideoModelPricesForm()
    const rule: RunwayPricingRule = { mode: 'inherit' }
    const wrapper = mount(GroupRunwayAutoPricingPanel, {
      props: {
        mode: 'create',
        rule,
        videoModelPrices: form,
        globalSummary: sampleGlobalSummary
      },
      global: { plugins: [i18n] }
    })

    expect(wrapper.get('[data-testid="runway-auto-cost-per-10k"]').text()).toContain('$350')
    expect(wrapper.get('[data-testid="runway-auto-effective-per-10k"]').text()).toContain('$455')
    expect(wrapper.get('[data-testid="runway-auto-margin"]').text()).toContain('净赚 $105')

    // Change markup directly -> automatically promotes to custom auto_cost rule
    await wrapper.get('[data-testid="runway-custom-markup-input"]').setValue('1.5')
    const emittedAuto = wrapper.emitted('update:rule')?.[0]?.[0] as RunwayPricingRule
    expect(emittedAuto.mode).toBe('auto_cost')
    expect(emittedAuto.markup_multiplier).toBe(1.5)

    // Switch to custom fixed price tab -> converts 10,000-credit price cleanly without free-zero quick button
    await wrapper.get('[data-testid="runway-mode-fixed_credit"]').trigger('click')
    const emittedFixed = wrapper.emitted('update:rule')?.[1]?.[0] as RunwayPricingRule
    expect(emittedFixed.mode).toBe('fixed_credit')
    expect(emittedFixed.fixed_usd_per_100_credits).toBeCloseTo(4.55, 4)

    await wrapper.setProps({ rule: emittedFixed })
    expect(wrapper.text()).toContain('折合 / 10,000 积分')
    expect(wrapper.text()).not.toContain('设为 $0')
  })

  it('displays cost anomaly warning and one-click clear banner for legacy static grids', async () => {
    const legacyForm = createVideoModelPricesForm({
      'runway-seedance-2-5': { '720p': 0.45 },
      'runway-kling-4': { '720p': 0.35 },
      'runway-happywan': { '720p': 0.25 },
      'runway-veo3-1': { '720p': 0.65 }
    })
    const wrapper = mount(GroupRunwayAutoPricingPanel, {
      props: {
        mode: 'edit',
        groupId: 12,
        rule: { mode: 'inherit' },
        videoModelPrices: legacyForm,
        globalSummary: sampleGlobalSummary,
        groupDetail: sampleDetailWithAnomaly
      },
      global: { plugins: [i18n] }
    })

    expect(wrapper.find('[data-testid="runway-cost-anomaly-banner"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('pool-typo')
    expect(wrapper.find('[data-testid="runway-legacy-grid-banner"]').exists()).toBe(true)

    await wrapper.get('[data-testid="runway-clear-legacy-btn"]').trigger('click')
    expect(wrapper.emitted('clear-legacy-overrides')).toHaveLength(1)
  })

  it('keeps 41-model preview and promo overrides collapsed by default and expands on demand', async () => {
    const form = createVideoModelPricesForm()
    const wrapper = mount(GroupRunwayAutoPricingPanel, {
      props: {
        mode: 'create',
        rule: { mode: 'inherit' },
        videoModelPrices: form,
        globalSummary: sampleGlobalSummary
      },
      global: { plugins: [i18n] }
    })

    // Collapsed by default: clean two-block screen
    expect(wrapper.find('[data-testid="runway-add-override-select"]').exists()).toBe(false)

    // Expand promo override section and add one model
    await wrapper.get('[data-testid="runway-toggle-overrides"]').trigger('click')
    await wrapper.get('[data-testid="runway-add-override-select"]').setValue('runway-happywan')
    await wrapper.get('[data-testid="runway-add-override-btn"]').trigger('click')
    expect(wrapper.text()).toContain('HappyWan')

    // Expand 41-model preview table
    await wrapper.get('[data-testid="runway-toggle-all-preview"]').trigger('click')
    expect(wrapper.text()).toContain('Seedance 2.5')
  })

  it('expands admin-only pool account breakdown with per-10k costs and excluded reasons', async () => {
    const form = createVideoModelPricesForm()
    const detailWithExcluded: RunwayGroupPricingDetail = {
      ...sampleDetailWithAnomaly,
      snapshot: {
        ...sampleDetailWithAnomaly.snapshot,
        accounts: [
          ...(sampleDetailWithAnomaly.snapshot.accounts || []),
          {
            account_id: 3,
            account_name: 'pool-empty',
            status: 'active',
            schedulable: true,
            credits_remaining: 0,
            cost_per_credit_usd: 0.02,
            cost_per_100_credits_usd: 2.0,
            cost_source: 'account',
            included_in_pool: false,
            exclude_reason: 'credits_exhausted',
            cost_anomaly: false
          }
        ]
      }
    }
    const wrapper = mount(GroupRunwayAutoPricingPanel, {
      props: {
        mode: 'edit',
        groupId: 12,
        rule: { mode: 'inherit' },
        videoModelPrices: form,
        globalSummary: sampleGlobalSummary,
        groupDetail: detailWithExcluded
      },
      global: { plugins: [i18n] }
    })

    await wrapper.get('[data-testid="runway-toggle-pool-accounts"]').trigger('click')
    const table = wrapper.get('[data-testid="runway-pool-accounts-table"]')
    expect(table.text()).toContain('pool-normal')
    expect(table.text()).toContain('$350')
    expect(table.text()).toContain('pool-empty')
    expect(table.text()).toContain('积分耗尽')
  })

  it('allows clearing fixed-price input without snapping to 0, accepts decimal prices (step=any), and preserves exact profit decimals', async () => {
    const form = createVideoModelPricesForm()
    const wrapper = mount(GroupRunwayAutoPricingPanel, {
      props: {
        mode: 'edit',
        groupId: 12,
        rule: { mode: 'fixed_credit', fixed_usd_per_100_credits: 4.55 },
        videoModelPrices: form,
        globalSummary: sampleGlobalSummary
      },
      global: { plugins: [i18n] }
    })

    const fixedInput = wrapper.get('[data-testid="runway-fixed-per-10k-input"]')
    expect(fixedInput.attributes('step')).toBe('any')

    // Clearing input must NOT emit $0 or force DOM back to "0"
    await fixedInput.setValue('')
    expect(wrapper.emitted('update:rule')).toBeUndefined()
    expect((fixedInput.element as HTMLInputElement).value).toBe('')

    // Typing decimal price 488.5 updates cleanly with exact decimals in both selling price and profit
    await fixedInput.setValue('488.5')
    const emitted = wrapper.emitted('update:rule')?.[0]?.[0] as RunwayPricingRule
    expect(emitted.mode).toBe('fixed_credit')
    expect(emitted.fixed_usd_per_100_credits).toBeCloseTo(4.885, 6)

    await wrapper.setProps({ rule: emitted })
    expect(wrapper.get('[data-testid="runway-auto-effective-per-10k"]').text()).toContain('$488.5')
    expect(wrapper.get('[data-testid="runway-auto-effective-per-100"]').text()).toContain('$4.885/100积分')
    expect(wrapper.get('[data-testid="runway-auto-margin"]').text()).toContain('净赚 $138.5/万积分')

    // Clearing and blurring restores last valid value cleanly
    await fixedInput.setValue('')
    await fixedInput.trigger('blur')
    expect((fixedInput.element as HTMLInputElement).value).toBe('488.5')
  })

  it('renders red loss warning when manual price is $0 on positive cost, and detects min > max guardrail conflict', async () => {
    const form = createVideoModelPricesForm()
    const wrapper = mount(GroupRunwayAutoPricingPanel, {
      props: {
        mode: 'edit',
        groupId: 12,
        rule: { mode: 'fixed_credit', fixed_usd_per_100_credits: 0 },
        videoModelPrices: form,
        globalSummary: sampleGlobalSummary
      },
      global: { plugins: [i18n] }
    })

    const summaryBar = wrapper.get('[data-testid="runway-auto-summary-bar"]')
    expect(summaryBar.classes()).toContain('bg-red-50')
    expect(wrapper.get('[data-testid="runway-auto-margin"]').text()).toContain('倒贴成本 $350/万积分')

    // Switch to markup mode with conflicting guardrails (min 600 > max 400)
    await wrapper.setProps({
      rule: {
        mode: 'auto_cost',
        markup_multiplier: 1.3,
        cost_aggregation: 'max',
        rounding_step_usd_100: 0.05,
        min_usd_per_100_credits: 6,
        max_usd_per_100_credits: 4
      }
    })
    await wrapper.get('[data-testid="runway-toggle-advanced"]').trigger('click')
    expect(wrapper.find('[data-testid="runway-guardrail-range-error"]').exists()).toBe(true)
  })

  it('normalizes non-10,000 credit accounts accurately with exact decimal profit and avg vs max aggregation', async () => {
    const form = createVideoModelPricesForm()
    const mixedDetail: RunwayGroupPricingDetail = {
      ...sampleDetailWithAnomaly,
      snapshot: {
        ...sampleDetailWithAnomaly.snapshot,
        base_cost_per_credit_usd: 0.015556,
        base_cost_per_100_credits_usd: 1.5556,
        accounts: [
          {
            account_id: 11,
            account_name: 'small-2250-pro',
            status: 'active',
            schedulable: true,
            credits_remaining: 2250,
            cost_per_credit_usd: 0.015556,
            cost_per_100_credits_usd: 1.5556,
            cost_source: 'account',
            included_in_pool: true,
            cost_anomaly: false
          },
          {
            account_id: 12,
            account_name: 'tiny-625-std',
            status: 'active',
            schedulable: true,
            credits_remaining: 625,
            cost_per_credit_usd: 0.024,
            cost_per_100_credits_usd: 2.4,
            cost_source: 'account',
            included_in_pool: true,
            cost_anomaly: false
          },
          {
            account_id: 13,
            account_name: 'empty-expensive',
            status: 'active',
            schedulable: true,
            credits_remaining: 0,
            cost_per_credit_usd: 0.09,
            cost_per_100_credits_usd: 9.0,
            cost_source: 'account',
            included_in_pool: false,
            exclude_reason: 'credits_exhausted',
            cost_anomaly: false
          }
        ]
      }
    }

    const wrapper = mount(GroupRunwayAutoPricingPanel, {
      props: {
        mode: 'edit',
        groupId: 12,
        rule: { mode: 'auto_cost', markup_multiplier: 1.3, cost_aggregation: 'max', rounding_step_usd_100: 0.05 },
        videoModelPrices: form,
        globalSummary: sampleGlobalSummary,
        groupDetail: mixedDetail
      },
      global: { plugins: [i18n] }
    })

    // max of (1.5556, 2.40) = 2.40 ($240/10k); 2.40 * 1.3 = 3.12 -> step 0.05 => 3.15 ($315/10k); profit $75/10k
    expect(wrapper.get('[data-testid="runway-auto-cost-per-10k"]').text()).toContain('$240')
    expect(wrapper.get('[data-testid="runway-auto-effective-per-10k"]').text()).toContain('$315')
    expect(wrapper.get('[data-testid="runway-auto-margin"]').text()).toContain('净赚 $75/万积分')

    // avg of (1.5556, 2.40) = 1.9778 ($197.78/10k); 1.9778 * 1.3 = 2.57114 -> step 0.05 => 2.60 ($260/10k); profit $62.22/10k
    await wrapper.setProps({
      rule: { mode: 'auto_cost', markup_multiplier: 1.3, cost_aggregation: 'avg', rounding_step_usd_100: 0.05 }
    })
    expect(wrapper.get('[data-testid="runway-auto-cost-per-10k"]').text()).toContain('$197.78')
    expect(wrapper.get('[data-testid="runway-auto-effective-per-10k"]').text()).toContain('$260')
    expect(wrapper.get('[data-testid="runway-auto-margin"]').text()).toContain('净赚 $62.22/万积分')
  })
})
