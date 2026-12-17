import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import GroupBadge from '../GroupBadge.vue'

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => {
        if (key === 'common.dynamicRateBadge') return '动态'
        if (key === 'common.dynamicRateTooltip') {
          return `动态区间 ${params?.min}x ~ ${params?.max}x`
        }
        return key
      }
    })
  }
})

describe('GroupBadge dynamic rate indicator', () => {
  it('renders transparent dynamic badge and range tooltip for enabled standard groups', () => {
    setActivePinia(createPinia())
    const wrapper = mount(GroupBadge, {
      props: {
        name: 'Plus 公共池',
        platform: 'openai',
        subscriptionType: 'standard',
        rateMultiplier: 0.2,
        dynamicRate: {
          enabled: true,
          current_rate: 0.2,
          min_rate: 0.1,
          max_rate: 0.35,
          vip_floor_rate: 0.15
        }
      },
      global: {
        stubs: { PlatformIcon: true }
      }
    })

    expect(wrapper.text()).toContain('0.2x')
    expect(wrapper.text()).toContain('动态')
    expect(wrapper.html()).toContain('动态区间 0.1x ~ 0.35x')
  })

  it('hides dynamic badge when disabled or subscription group', () => {
    setActivePinia(createPinia())
    const wrapper = mount(GroupBadge, {
      props: {
        name: 'Sub Group',
        platform: 'openai',
        subscriptionType: 'subscription',
        rateMultiplier: 1,
        dynamicRate: {
          enabled: true,
          current_rate: 1,
          min_rate: 0.5,
          max_rate: 2
        }
      },
      global: {
        stubs: { PlatformIcon: true }
      }
    })

    expect(wrapper.text()).not.toContain('动态')
  })
})
