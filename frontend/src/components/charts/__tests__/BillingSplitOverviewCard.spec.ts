import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import BillingSplitOverviewCard from '../BillingSplitOverviewCard.vue'
import type { BillingSplitResponse, RunwayGlobalCostConfig } from '@/api/admin/dashboard'

const mockUpdateRunwayCostConfig = vi.fn()

vi.mock('@/api/admin/dashboard', async () => {
  const actual = await vi.importActual<typeof import('@/api/admin/dashboard')>('@/api/admin/dashboard')
  return {
    ...actual,
    updateRunwayCostConfig: (...args: any[]) => mockUpdateRunwayCostConfig(...args)
  }
})

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess: vi.fn(),
    showError: vi.fn()
  })
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh: {
      common: { cancel: '取消' },
      admin: {
        dashboard: {
          requests: '请求',
          actual: '用户实付',
          actualTooltip: '实际扣费',
          accountCost: '上游成本',
          accountCostTooltip: '上游成本',
          netRevenue: '实际营收',
          netRevenueTooltip: '净营收',
          netRevenueMargin: '实际营收 {amount}（毛利率 {margin}）',
          billingSplit: {
            sectionTitle: '业务分账独立仪表盘',
            sectionHint: '点击切换',
            tabAll: '全部总览',
            tabToken: '文本模型',
            tabImage: '生图模型',
            tabVideo: '视频模型（自有上游）',
            activeBadge: '当前视图',
            tokenTitle: '文本 / 对话模型',
            tokenBadge: 'Token 中转',
            imageTitle: '生图模型',
            imageBadge: '按张 / Token',
            videoTitle: '视频模型（自有上游）',
            videoBadge: '按秒售卖 · 按积分算成本',
            ownCostLabel: '自有号成本',
            imagesCount: '{count} 张图',
            videosCount: '{count} 条 · {seconds}s',
            creditsConsumed: '{credits} 积分',
            viewDetails: '查看明细',
            defaultCostSummary: '默认成本：${cost} / {credits} 积分（${rate}/分）',
            configureDefaultCost: '设默认成本',
            accountCostLabel: '默认买号成本 ($)',
            totalCreditsLabel: '账号总积分',
            saveCostConfig: '保存默认成本',
            saving: '保存中...',
            costConfigSaved: '保存成功',
            costConfigSaveFailed: '保存失败',
            costConfigHint: '单账号覆盖优先'
          }
        }
      }
    }
  }
})

const sampleSplit: BillingSplitResponse = {
  token: {
    category: 'token',
    requests: 36,
    input_tokens: 72000,
    output_tokens: 27700,
    cache_tokens: 0,
    total_tokens: 99700,
    image_count: 0,
    video_count: 0,
    video_duration_seconds: 0,
    cost: 13.34,
    actual_cost: 15.34,
    account_cost: 11.51,
    net_revenue: 3.83
  },
  image: {
    category: 'image',
    requests: 14,
    input_tokens: 0,
    output_tokens: 0,
    cache_tokens: 0,
    total_tokens: 0,
    image_count: 28,
    video_count: 0,
    video_duration_seconds: 0,
    cost: 2.24,
    actual_cost: 3.36,
    account_cost: 1.96,
    net_revenue: 1.4
  },
  video: {
    category: 'video',
    requests: 60,
    input_tokens: 0,
    output_tokens: 9000,
    cache_tokens: 0,
    total_tokens: 9000,
    image_count: 0,
    video_count: 60,
    video_duration_seconds: 300,
    cost: 360,
    actual_cost: 360,
    account_cost: 90,
    net_revenue: 270
  },
  start_date: '2026-12-01',
  end_date: '2026-12-09'
}

const sampleCostConfig: RunwayGlobalCostConfig = {
  default_account_cost_usd: 100,
  default_total_credits: 10000,
  default_cost_per_credit_usd: 0.01
}

describe('BillingSplitOverviewCard', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockUpdateRunwayCostConfig.mockResolvedValue({
      default_account_cost_usd: 95,
      default_total_credits: 10000,
      default_cost_per_credit_usd: 0.0095
    })
  })

  it('renders three independent ledgers and switches billing mode on click', async () => {
    const wrapper = mount(BillingSplitOverviewCard, {
      props: {
        modelValue: '',
        split: sampleSplit,
        runwayCostConfig: sampleCostConfig
      },
      global: { plugins: [i18n] }
    })

    expect(wrapper.text()).toContain('+$3.83')
    expect(wrapper.text()).toContain('28 张图')
    expect(wrapper.text()).toContain('60 条 · 300s')
    expect(wrapper.text()).toContain('+$270.00')

    await wrapper.get('[data-testid="billing-split-card-video"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['video'])

    await wrapper.get('[data-testid="billing-mode-tab-image"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual(['image'])
  })

  it('updates global default Runway acquisition cost inline', async () => {
    const wrapper = mount(BillingSplitOverviewCard, {
      props: {
        modelValue: 'video',
        split: sampleSplit,
        runwayCostConfig: sampleCostConfig
      },
      global: { plugins: [i18n] }
    })

    await wrapper.get('[data-testid="runway-default-cost-toggle"]').trigger('click')
    await wrapper.get('[data-testid="runway-default-cost-input"]').setValue('95')
    await wrapper.get('[data-testid="runway-default-cost-save"]').trigger('click')
    await flushPromises()

    expect(mockUpdateRunwayCostConfig).toHaveBeenCalledWith({
      default_account_cost_usd: 95,
      default_total_credits: 10000
    })
    expect(wrapper.emitted('cost-config-updated')).toBeTruthy()
  })
})
