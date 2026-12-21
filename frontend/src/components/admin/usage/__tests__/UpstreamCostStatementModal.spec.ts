import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import UpstreamCostStatementModal from '../UpstreamCostStatementModal.vue'

const { list, reconcile } = vi.hoisted(() => ({ list: vi.fn(), reconcile: vi.fn() }))
vi.mock('@/api/admin/accounts', () => ({ list }))
vi.mock('@/api/admin/usage', () => ({ reconcileUpstreamStatement: reconcile }))

const preview = {
  account_id: 14, preview_token: 'preview-one', applied: false, already_imported: false,
  matched: 1, unmatched: 1, conflicts: 0, settled: 0, before: '0.41106960', after: '0.13702320',
  paid: '0.21010224', profit: '0.07307904', reaggregated: false,
  items: [{ line: 2, usage_id: 100, time: '', model: 'gpt-6.2-astra', status: 'matched', before: '0.41106960', after: '0.13702320', paid: '0.21010224' }],
}
const BaseDialog = defineComponent({ props: ['show'], template: '<div v-if="show"><slot /></div>' })

async function prepare() {
  const wrapper = mount(UpstreamCostStatementModal, { props: { show: false, initialAccountId: 14 }, global: { stubs: { BaseDialog } } })
  await wrapper.setProps({ show: true })
  await flushPromises()
  const input = wrapper.get('input[type=file]')
  Object.defineProperty(input.element, 'files', { value: [{ size: 100, text: async () => 'Time,Model,Billed Cost\n' }], configurable: true })
  await input.trigger('change')
  await flushPromises()
  await wrapper.get('input[type=checkbox]').setValue(true)
  return wrapper
}

beforeEach(() => {
  list.mockReset().mockResolvedValue({ items: [{ id: 14, name: 'upstream' }], total: 1 })
  reconcile.mockReset().mockResolvedValue(preview)
})

describe('upstream statement preview and apply', () => {
  it('requires preview and binds apply to that exact preview token', async () => {
    const wrapper = await prepare()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(reconcile).toHaveBeenCalledWith(expect.objectContaining({ account_id: 14, currency: 'USD', apply: false }))
    expect(wrapper.text()).toContain('未匹配 1 笔')
    reconcile.mockResolvedValue({ ...preview, applied: true })
    await wrapper.findAll('button').find(button => button.text().startsWith('应用这'))!.trigger('click')
    await flushPromises()
    expect(reconcile).toHaveBeenLastCalledWith(expect.objectContaining({ apply: true, preview_token: 'preview-one' }))
    expect(wrapper.emitted('applied')).toHaveLength(1)
  })

  it('invalidates preview when account or timezone changes', async () => {
    const wrapper = await prepare()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    await wrapper.findAll('select')[1].setValue('UTC')
    expect(wrapper.text()).not.toContain('应用这')
  })

  it('shows the backend error explaining why apply cannot proceed', async () => {
    const wrapper = await prepare()
    reconcile.mockRejectedValue({ message: '账单状态已变化，请重新预览后应用' })
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('请重新预览')
    expect(wrapper.emitted('applied')).toBeUndefined()
  })
})
