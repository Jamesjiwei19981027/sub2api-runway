import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AccountPoolOverviewCard from '../AccountPoolOverviewCard.vue'
import type { AccountPoolOverviewItem, AccountPoolOverviewSummary } from '@/api/admin/dashboard'

const mockGetUserBreakdown = vi.fn()
const mockProbeUpstreamBilling = vi.fn()
const mockProbeUpstreamBillingBatch = vi.fn()
const mockSyncUpstreamRates = vi.fn()
const mockRecalculateAccountCost = vi.fn()

vi.mock('@/api/admin/dashboard', async () => {
  const actual = await vi.importActual<typeof import('@/api/admin/dashboard')>('@/api/admin/dashboard')
  return {
    ...actual,
    getUserBreakdown: (...args: any[]) => mockGetUserBreakdown(...args)
  }
})

vi.mock('@/api/admin/accounts', () => ({
  probeUpstreamBilling: (...args: any[]) => mockProbeUpstreamBilling(...args),
  probeUpstreamBillingBatch: (...args: any[]) => mockProbeUpstreamBillingBatch(...args),
  syncUpstreamRates: (...args: any[]) => mockSyncUpstreamRates(...args)
}))

vi.mock('@/api/admin/usage', () => ({
  recalculateAccountCost: (...args: any[]) => mockRecalculateAccountCost(...args)
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess: vi.fn(),
    showError: vi.fn(),
    showInfo: vi.fn()
  })
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh: {
      common: { refresh: '刷新' },
      admin: {
        accounts: {
          upstreamBilling: {
            groupRate: '分组倍率：{value}x',
            userRate: '用户倍率：{value}x',
            peakRate: '高峰倍率：{value}x',
            noPeakRate: '无高峰倍率',
            effectiveRate: '实效倍率：{value}x',
            updatedAt: '更新于：{value}',
            notProbed: '未探测',
            unsupported: '不支持',
            stale: '已过期',
            failed: '失败',
            manualProbe: '手动探测',
            accountProbeState: '账号探测：',
            globalProbeState: '全局探测：',
            enabled: '已开启',
            disabled: '已关闭',
            lastDetectedRate: '上次：{value}x',
            lastDetectedAt: '时间：{value}',
            elapsedSince: '距今：{value}',
            nextProbeAt: '下次：{value}',
            justNow: '刚刚',
            minutesAgo: '{count} 分钟前',
            hoursAgo: '{count} 小时前',
            daysAgo: '{count} 天前'
          }
        },
        dashboard: {
          noDataAvailable: '暂无数据',
          actualTooltip: '用户实付说明',
          accountCostTooltip: '上游成本说明',
          netRevenueTooltip: '实际营收说明',
          netRevenueMargin: '实际营收 {amount}（毛利率 {margin}）',
          accountPoolOverview: {
            title: '号池路由分布与上游倍率总览',
            subtitle: '一站式查看',
            allPlatforms: '全部平台',
            onlyWithTraffic: '仅看有流量',
            batchProbe: '批量探测上游倍率',
            probing: '探测中...',
            batchProbeDone: '已完成 {count} 个',
            batchProbeEmpty: '无可探测账号',
            probeSuccess: '刷新成功 {name}',
            probeFailed: '探测失败 {name}',
            summaryTotal: '接入账号 {active}/{total}',
            summaryProbed: '上游倍率已探测 {probed}/{apiKey}',
            colAccount: '上游账号',
            colGroups: '归属分组',
            colRequests: '请求数',
            colTokens: 'Token / 积分',
            colActualCost: '用户实付',
            colAccountCost: '上游成本',
            colNetRevenue: '实际营收',
            summaryNetRevenue: '实际营收 {amount}',
            colLocalRate: '本机倍率',
            colUpstreamRate: '上游倍率 / 额度',
            colActions: '操作',
            viewLogs: '明细',
            unassignedGroup: '未分组',
            rateSyncTag: '同步',
            unschedulable: '暂停调度',
            runwayCredits: '{credits} 积分',
            runwayOwnCostTag: '自有 ${rate}/分',
            runwayDefaultCostTag: '默认成本',
            emptyFiltered: '暂无匹配账号'
          }
        }
      }
    }
  }
})

const nowIso = new Date().toISOString()
const freshUntilIso = new Date(Date.now() + 3600_000).toISOString()

const sampleItems: AccountPoolOverviewItem[] = [
  {
    account_id: 101,
    name: 'openai-relay-main',
    platform: 'openai',
    type: 'apikey',
    status: 'active',
    schedulable: true,
    priority: 50,
    rate_multiplier: 0.85,
    groups: [{ id: 1, name: 'OpenAI Relay', platform: 'openai', rate_multiplier: 1.2 }],
    requests: 64,
    total_tokens: 95000,
    cost: 80,
    actual_cost: 96,
    account_cost: 68,
    upstream_billing_probe_enabled: true,
    upstream_billing_rate_sync_enabled: true,
    upstream_billing_probe: {
      status: 'ok',
      received_at: nowIso,
      fresh_until: freshUntilIso,
      last_attempt_at: nowIso,
      next_probe_at: freshUntilIso,
      data: {
        billing_scope: 'token',
        group_rate_multiplier: 0.85,
        resolved_rate_multiplier: 0.85,
        peak_rate_enabled: false
      }
    }
  },
  {
    account_id: 202,
    name: 'runway-seedance-pool-1',
    platform: 'runway',
    type: 'session',
    status: 'active',
    schedulable: true,
    priority: 50,
    rate_multiplier: 1,
    groups: [{ id: 2, name: 'Runway Pro', platform: 'runway', rate_multiplier: 1 }],
    requests: 18,
    total_tokens: 4200,
    cost: 52.5,
    actual_cost: 52.5,
    account_cost: 52.5,
    upstream_billing_probe_enabled: false,
    upstream_billing_rate_sync_enabled: false,
    runway_metadata: {
      plan_name: 'Unlimited',
      credit_balance: 8850
    }
  }
]

const sampleSummary: AccountPoolOverviewSummary = {
  total_accounts: 2,
  active_accounts: 2,
  api_key_accounts: 1,
  probed_api_key_accounts: 1,
  total_requests: 82,
  total_tokens: 99200,
  total_actual_cost: 148.5,
  total_account_cost: 120.5,
  global_upstream_billing_probe_enabled: true
}

describe('AccountPoolOverviewCard', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockGetUserBreakdown.mockResolvedValue({
      users: [
        {
          user_id: 7,
          email: 'alice@demo.local',
          requests: 12,
          input_tokens: 0,
          output_tokens: 3000,
          cache_tokens: 0,
          total_tokens: 3000,
          cost: 35,
          actual_cost: 35,
          account_cost: 35
        }
      ]
    })
    mockProbeUpstreamBilling.mockResolvedValue({
      account_id: 101,
      snapshot: sampleItems[0].upstream_billing_probe
    })
    mockProbeUpstreamBillingBatch.mockResolvedValue([
      {
        account_id: 101,
        snapshot: sampleItems[0].upstream_billing_probe
      }
    ])
    mockSyncUpstreamRates.mockResolvedValue({
      synced_count: 1,
      unchanged_count: 0,
      skipped_count: 0,
      failed_count: 0,
      items: []
    })
    mockRecalculateAccountCost.mockResolvedValue({
      dry_run: true,
      start_date: '2026-12-01',
      end_date: '2026-12-09',
      affected_rows: 25,
      total_actual_cost: 0.9078,
      before_account_cost: 4.6199,
      after_account_cost: 0.354,
      before_net_revenue: -3.7121,
      after_net_revenue: 0.5538,
      reaggregated: false,
      accounts: []
    })
  })

  it('renders upstream billing rate cell for apikey accounts and runway credits for runway accounts', () => {
    const wrapper = mount(AccountPoolOverviewCard, {
      props: {
        items: sampleItems,
        summary: sampleSummary,
        startDate: '2026-12-01',
        endDate: '2026-12-09'
      },
      global: {
        plugins: [i18n],
        stubs: {
          Icon: true,
          HelpTooltip: { template: '<div><slot name="trigger" /><slot /></div>' },
          UserBreakdownSubTable: { template: '<div data-testid="user-breakdown-subtable">breakdown</div>' }
        }
      }
    })

    expect(wrapper.text()).toContain('openai-relay-main')
    expect(wrapper.text()).toContain('0.85x')
    expect(wrapper.text()).toContain('+$28.00')
    expect(wrapper.text()).toContain('runway-seedance-pool-1')
    expect(wrapper.text()).toContain('Unlimited')
    expect(wrapper.text()).toContain('8,850 积分')
  })

  it('expands an account row to load user breakdown by account_id and supports single/batch upstream rate probe', async () => {
    const wrapper = mount(AccountPoolOverviewCard, {
      props: {
        items: sampleItems,
        summary: sampleSummary,
        startDate: '2026-12-01',
        endDate: '2026-12-09'
      },
      global: {
        plugins: [i18n],
        stubs: {
          Icon: true,
          HelpTooltip: { template: '<div><slot name="trigger" /><slot /></div>' },
          UserBreakdownSubTable: {
            props: ['items'],
            template: '<div data-testid="user-breakdown-subtable">{{ items.map(i => i.email).join(",") }}</div>'
          }
        }
      }
    })

    await wrapper.get('[data-testid="account-pool-expand-202"]').trigger('click')
    await flushPromises()

    expect(mockGetUserBreakdown).toHaveBeenCalledWith({
      start_date: '2026-12-01',
      end_date: '2026-12-09',
      account_id: 202
    })
    expect(wrapper.get('[data-testid="user-breakdown-subtable"]').text()).toContain('alice@demo.local')

    await wrapper.get('[data-testid="upstream-billing-probe"]').trigger('click')
    await flushPromises()
    expect(mockProbeUpstreamBilling).toHaveBeenCalledWith(101)
    expect(wrapper.emitted('snapshot-updated')).toBeTruthy()

    await wrapper.get('[data-testid="account-pool-batch-probe"]').trigger('click')
    await flushPromises()
    expect(mockProbeUpstreamBillingBatch).toHaveBeenCalledWith([101])
  })

  it('shows rate mismatch alert banner, syncs mismatched upstream rates, and opens recalculation modal', async () => {
    const mismatchedItem: AccountPoolOverviewItem = {
      ...sampleItems[0],
      rate_multiplier: 1.0,
      probe_resolved_rate: 0.08,
      rate_mismatch: true,
      openai_long_context_billing_enabled: false,
      upstream_billing_rate_sync_enabled: false
    }
    const wrapper = mount(AccountPoolOverviewCard, {
      props: {
        items: [mismatchedItem],
        summary: { ...sampleSummary, rate_mismatch_accounts: 1 },
        startDate: '2026-12-01',
        endDate: '2026-12-09'
      },
      global: {
        plugins: [i18n],
        stubs: {
          Icon: true,
          HelpTooltip: { template: '<div><slot name="trigger" /><slot /></div>' },
          BaseDialog: {
            props: ['show', 'title'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>'
          },
          UserBreakdownSubTable: true
        }
      }
    })

    expect(wrapper.find('[data-testid="account-pool-rate-mismatch-banner"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('未开长上下文')

    // 默认保守不勾选 OpenAI 长上下文计费（避免意外改变 >272K 用户实付价格）
    await wrapper.get('[data-testid="account-pool-sync-mismatched-rates"]').trigger('click')
    await flushPromises()
    expect(mockSyncUpstreamRates).toHaveBeenCalledWith({
      account_ids: [101],
      enable_auto_sync: true,
      enable_openai_long_context: false
    })

    // 手动勾选后再点击，应透传 enable_openai_long_context: true
    await wrapper.get('[data-testid="account-pool-enable-openai-long-context"]').setValue(true)
    await wrapper.get('[data-testid="account-pool-sync-mismatched-rates"]').trigger('click')
    await flushPromises()
    expect(mockSyncUpstreamRates).toHaveBeenLastCalledWith({
      account_ids: [101],
      enable_auto_sync: true,
      enable_openai_long_context: true
    })

    await wrapper.get('[data-testid="account-pool-open-recalc"]').trigger('click')
    await flushPromises()
    expect(mockRecalculateAccountCost).toHaveBeenCalledWith(
      expect.objectContaining({
        start_date: '2026-12-01',
        end_date: '2026-12-09',
        dry_run: true
      })
    )
    expect(wrapper.text()).toContain('$4.6199')
    expect(wrapper.text()).toContain('$0.3540')
  })
})
