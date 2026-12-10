import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { getMatrix, getAccountPoolAccess, getClaudePool, getGroupPool } = vi.hoisted(() => ({
  getMatrix: vi.fn(),
  getAccountPoolAccess: vi.fn(),
  getClaudePool: vi.fn(),
  getGroupPool: vi.fn(),
}))

vi.mock('@/api/channelMonitorV4', () => ({
  channelMonitorV4API: {
    getMatrix,
    getAccountPoolAccess,
    getClaudePool,
    getGroupPool,
  },
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ isAdmin: true }),
}))

import ChannelStatusV4View from '../ChannelStatusV4View.vue'

const AppLayoutStub = defineComponent({ template: '<main><slot /></main>' })
const RouterLinkStub = defineComponent({ props: ['to'], template: '<a :href="to"><slot /></a>' })
const IconStub = defineComponent({ props: ['name', 'size'], template: '<span class="icon-stub" />' })

function mockUpstreamPayload() {
  getMatrix.mockResolvedValue({
    coverage: {
      requested_start: '2026-12-08T19:00:00Z',
      requested_end: '2026-12-10T19:00:00Z',
      data_through: '2026-12-10T18:52:00Z',
      bucket_seconds: 3600,
    },
    items: [
      {
        monitor_id: 10,
        group_id: 105,
        monitor_name: 'claude',
        group_name: 'Anthropic Claude 高可用号池',
        platform: 'anthropic',
        models: ['claude-opus-5-5'],
        primary_model: 'claude-opus-5-5',
        metrics: { has_requests: true, success_rate: 0.9708 },
        buckets: [
          {
            bucket_start: '2026-12-10T18:00:00Z',
            metrics: { has_requests: true, success_rate: 0.98, cache_rate: 0.91, ttft: { p50_ms: 4200 } },
            health: { ttft: 'healthy', cache: 'healthy', error_rate: 'healthy' },
          },
        ],
        has_claude_pool: true,
      },
      {
        monitor_id: 1,
        group_id: 2,
        monitor_name: 'gpt',
        group_name: 'OpenAI 企业级高可用号池',
        platform: 'openai',
        models: ['gpt-6.1-sol'],
        primary_model: 'gpt-6.1-sol',
        metrics: { has_requests: true, success_rate: 0.9965 },
        buckets: [
          {
            bucket_start: '2026-12-10T18:00:00Z',
            metrics: { has_requests: true, success_rate: 0.9965, cache_rate: 0.95, ttft: { p50_ms: 5000 } },
            health: { ttft: 'healthy', cache: 'healthy', error_rate: 'healthy' },
          },
        ],
        artworks: [
          {
            id: 'art-48',
            model: 'gpt-6.1-sol',
            scheduled_at: '2026-12-10T18:00:00Z',
            started_at: '2026-12-10T18:00:03Z',
            duration_ms: 78700,
            status: 'passed',
            svg_content: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="30"/></svg>',
          },
        ],
        has_group_pool: true,
      },
    ],
    sync_meta: {
      source: 'upstream_cache',
      synced_at: '2026-12-10T18:10:00Z',
      next_sync_at: '2026-12-10T18:40:00Z',
      sync_interval_minutes: 30,
      sync_offset_minutes: 10,
      upstream_configured: true,
      stale: false,
    },
  })
  getAccountPoolAccess.mockResolvedValue({ visible: true })
  getClaudePool.mockResolvedValue({
    updated: 1796930181,
    sync_failed: false,
    columns: { name: true, platform: true, status: true, usage: true },
    accounts: [
      { plan: 'Pro', status: '正常', scheduled: true, priority: 50, five: 45, five_end: 1796939679, seven: 19, seven_end: 1797371679 },
    ],
  })
  getGroupPool.mockResolvedValue({
    configured: true,
    server_time: '2026-12-10T18:52:00Z',
    columns: { name: true, platform: true, status: true, usage: true, iq: true, source: true },
    accounts: [
      {
        masked_email: 'zag*****@gmail.com',
        platform: 'openai',
        plan: 'plus',
        status: 'paused',
        iq_answer: null,
        source: 'synced',
        windows: [{ window: '5h', used_percent: 0, reset_at: '2026-12-11T00:10:47Z' }],
      },
      {
        masked_email: 'dan*******@gmail.com',
        platform: 'openai',
        plan: 'pro',
        status: 'normal',
        iq_answer: 21,
        source: 'synced',
        windows: [{ window: '7d', used_percent: 60, reset_at: '2026-12-15T02:37:36Z' }],
      },
    ],
  })
}

describe('ChannelStatusV4View end-to-end interactions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockUpstreamPayload()
  })

  it('renders claude & gpt tabs, 48h strip, Pelican SVG modal, and interactive account pools', async () => {
    const wrapper = mount(ChannelStatusV4View, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          RouterLink: RouterLinkStub,
          Icon: IconStub,
          Teleport: true,
        },
      },
    })
    await flushPromises()

    // 1) Initial tab is claude: shows 97.08%, 48 bars, Claude pool, NO Pelican gallery
    expect(wrapper.text()).toContain('数据更新至 12/11 02:52 UTC+8')
    expect(wrapper.text()).toContain('97.08%')
    expect(wrapper.findAll('button[role="option"]')).toHaveLength(48)
    expect(wrapper.text()).toContain('Claude 账号池')
    expect(wrapper.text()).toContain('******@gmail.com')
    expect(wrapper.text()).not.toContain('鹈鹕逐小时记录')

    // 2) Switch to gpt tab: shows 99.65%, Pelican gallery with safe SVG data URI, and GPT pool
    const gptBtn = wrapper.findAll('nav button').find((b) => b.text().trim() === 'gpt')
    expect(gptBtn).toBeDefined()
    await gptBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('99.65%')
    expect(wrapper.text()).toContain('鹈鹕逐小时记录')
    const img = wrapper.find('article img')
    expect(img.exists()).toBe(true)
    expect(img.attributes('src')).toMatch(/^data:image\/svg\+xml;charset=utf-8,/)

    // 3) Click artwork card opens detail lightbox dialog; close button dismisses it
    await wrapper.find('[data-card="47"]').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
    await wrapper.find('[role="dialog"] button[aria-label="关闭"]').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

    // 4) Account pool plan filter & collapse toggle work purely client-side
    expect(wrapper.text()).toContain('zag*****@gmail.com')
    expect(wrapper.text()).toContain('dan*******@gmail.com')
    const proBadge = wrapper.findAll('button').find((b) => b.text().includes('Pro') && b.text().includes('1'))
    expect(proBadge).toBeDefined()
    await proBadge!.trigger('click')
    expect(wrapper.text()).toContain('dan*******@gmail.com')
    expect(wrapper.text()).not.toContain('zag*****@gmail.com')

    // 5) Group search filters visible tabs
    const searchInput = wrapper.find('input[placeholder="搜索分组名称"]')
    await searchInput.setValue('nonexistent-group')
    expect(wrapper.text()).toContain('暂无可见分组')
    await searchInput.setValue('')
    expect(wrapper.findAll('nav button')).toHaveLength(2)

    wrapper.unmount()
  })
})
