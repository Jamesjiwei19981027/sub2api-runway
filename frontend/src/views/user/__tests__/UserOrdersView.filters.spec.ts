import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import UserOrdersView from '../UserOrdersView.vue'
import Select from '@/components/common/Select.vue'
import Pagination from '@/components/common/Pagination.vue'

const paymentApi = vi.hoisted(() => ({ getMyOrders: vi.fn(), getRefundEligibleProviders: vi.fn() }))
const redeemApi = vi.hoisted(() => ({ getHistory: vi.fn(), bindLiandongOrderNo: vi.fn() }))
const showError = vi.hoisted(() => vi.fn())
const showSuccess = vi.hoisted(() => vi.fn())

vi.mock('@/api/payment', () => ({ paymentAPI: paymentApi }))
vi.mock('@/api/redeem', () => ({ redeemAPI: redeemApi }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))
enableAutoUnmount(afterEach)

beforeEach(() => {
  vi.clearAllMocks()
  redeemApi.getHistory.mockResolvedValue({
    items: [
      {
        id: 11,
        code: 'ABCD1234-EFGH5678',
        type: 'balance',
        value: 50,
        status: 'used',
        used_at: '2026-12-09T10:00:00Z',
        created_at: '2026-12-09T09:00:00Z',
        liandong_order_no: 'LD20261209001',
      },
      {
        id: 12,
        code: 'ADMIN-BONUS',
        type: 'admin_balance',
        value: 10,
        status: 'used',
        used_at: '2026-12-09T08:00:00Z',
        created_at: '2026-12-09T08:00:00Z',
      },
    ],
    total: 1,
    page: 1,
    page_size: 20,
    pages: 1,
  })
  redeemApi.bindLiandongOrderNo.mockResolvedValue({
    id: 11,
    code: 'ABCD1234-EFGH5678',
    type: 'balance',
    value: 50,
    status: 'used',
    used_at: '2026-12-09T10:00:00Z',
    created_at: '2026-12-09T09:00:00Z',
    liandong_order_no: 'LD20261209999',
  })
  paymentApi.getMyOrders.mockResolvedValue({ data: { items: [], total: 100 } })
  paymentApi.getRefundEligibleProviders.mockResolvedValue({ data: { provider_instance_ids: [] } })
})

async function openPaymentOrdersTab() {
  const wrapper = mount(UserOrdersView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        OrderTable: true,
        BaseDialog: {
          props: ['show', 'title'],
          template: '<div v-if="show"><slot /><slot name="footer" /></div>',
        },
        Icon: true,
        Pagination: true,
        teleport: true,
      },
    },
  })
  await flushPromises()
  await wrapper.get('[data-testid="tab-payment-orders"]').trigger('click')
  await flushPromises()
  wrapper.getComponent(Pagination).vm.$emit('update:page', 4)
  await flushPromises()
  return wrapper
}

describe('UserOrdersView Liandong & legacy payment orders', () => {
  it('shows Liandong redeem orders by default, excludes admin adjustments, and binds order numbers', async () => {
    const wrapper = mount(UserOrdersView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          OrderTable: true,
          BaseDialog: {
            props: ['show', 'title'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>',
          },
          Icon: true,
          Pagination: true,
          teleport: true,
        },
      },
    })
    await flushPromises()

    expect(wrapper.text()).toContain('LD20261209001')
    expect(wrapper.text()).not.toContain('ADMIN-BONUS')

    await wrapper.get('[data-testid="bind-liandong-order-btn"]').trigger('click')
    await wrapper.get('#bind-order-no-input').setValue('LD20261209999')
    await wrapper.get('[data-testid="confirm-bind-liandong-btn"]').trigger('click')
    await flushPromises()

    expect(redeemApi.bindLiandongOrderNo).toHaveBeenCalledWith(11, 'LD20261209999')
    expect(wrapper.text()).toContain('LD20261209999')
    expect(showSuccess).toHaveBeenCalled()
  })

  it('silently degrades when built-in payment orders API is disabled', async () => {
    paymentApi.getMyOrders.mockRejectedValue(new Error('404 disabled'))
    const wrapper = mount(UserOrdersView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          OrderTable: true,
          BaseDialog: true,
          Icon: true,
          Pagination: true,
          teleport: true,
        },
      },
    })
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="tab-payment-orders"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('LD20261209001')
  })

  it('loads the first page with the selected status in the legacy payment tab', async () => {
    const wrapper = await openPaymentOrdersTab()
    const select = wrapper.getComponent(Select)
    await select.get('button').trigger('click')
    await select.findAll('[role="option"]').find((option) => option.text() === 'payment.status.pending')!.trigger('click')
    await flushPromises()
    expect(paymentApi.getMyOrders).toHaveBeenLastCalledWith({ page: 1, page_size: 20, status: 'PENDING' })
    expect(wrapper.getComponent(Pagination).props('page')).toBe(1)
  })

  it('keeps the current page on manual refresh in the legacy payment tab', async () => {
    const wrapper = await openPaymentOrdersTab()
    await wrapper.get('[title="common.refresh"]').trigger('click')
    await flushPromises()
    expect(paymentApi.getMyOrders).toHaveBeenLastCalledWith({ page: 4, page_size: 20, status: undefined })
  })
})
