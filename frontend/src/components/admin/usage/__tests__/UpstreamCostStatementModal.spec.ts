import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import * as XLSX from 'xlsx'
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
  Object.defineProperty(input.element, 'files', { value: [{ name: 'usage.csv', type: 'text/csv', size: 100, text: async () => 'Time,Model,Billed Cost\n' }], configurable: true })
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

  it('uploads XLSX bytes for server parsing and invalidates preview when worksheet changes', async () => {
    const workbook = XLSX.utils.book_new()
    XLSX.utils.book_append_sheet(workbook, XLSX.utils.aoa_to_sheet([['说明'], ['导出的上游账单']]), '说明')
    const sheet = XLSX.utils.aoa_to_sheet([
      ['Time', 'Model', 'Input Tokens', 'Output Tokens', 'Cache Read Tokens', 'Cache Creation Tokens', 'Billed Cost'],
      [0, 'gpt-6.2-astra', 112316, 374, 0, 0, 0.1370232],
    ])
    const serial = (Date.UTC(2026, 11, 20, 3, 17, 23) / 86400000) + 25569
    sheet.A2 = { v: serial, t: 'n', z: 'yyyy-mm-dd hh:mm:ss' }
    XLSX.utils.book_append_sheet(workbook, sheet, '账单')
    const bytes = XLSX.write(workbook, { bookType: 'xlsx', type: 'array' }) as ArrayBuffer

    const wrapper = mount(UpstreamCostStatementModal, { props: { show: false, initialAccountId: 14 }, global: { stubs: { BaseDialog } } })
    await wrapper.setProps({ show: true })
    await flushPromises()
    const input = wrapper.get('input[type=file]')
    Object.defineProperty(input.element, 'files', { value: [{ name: 'statement.xlsx', size: bytes.byteLength, arrayBuffer: async () => bytes }], configurable: true })
    await input.trigger('change')
    await flushPromises()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('button').trigger('click')
    await flushPromises()

    expect(wrapper.text()).not.toContain('无法读取 XLSX')
    expect(reconcile).toHaveBeenCalledWith(expect.objectContaining({ xlsx: expect.any(String), worksheet: undefined, csv: undefined, apply: false }))
    const uploaded = (reconcile.mock.calls[0][0] as { xlsx: string }).xlsx
    expect(Array.from(atob(uploaded), (character) => character.charCodeAt(0))).toEqual(Array.from(new Uint8Array(bytes)))
    await wrapper.get('input[type=text]').setValue('账单')
    expect(wrapper.text()).not.toContain('应用这')
  })

  it('rejects a damaged or unsupported XLSX with a readable message', async () => {
    const wrapper = mount(UpstreamCostStatementModal, { props: { show: false, initialAccountId: 14 }, global: { stubs: { BaseDialog } } })
    await wrapper.setProps({ show: true })
    await flushPromises()
    const input = wrapper.get('input[type=file]')
    Object.defineProperty(input.element, 'files', { value: [{ name: 'bad.xlsx', size: 4, arrayBuffer: async () => new Uint8Array([1, 2, 3, 4]).buffer }], configurable: true })
    await input.trigger('change')
    await flushPromises()
    reconcile.mockRejectedValue({ message: '无法读取 XLSX，请确认文件未损坏、未加密' })
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('无法读取 XLSX')
    expect(reconcile).toHaveBeenCalledWith(expect.objectContaining({ xlsx: expect.any(String), apply: false }))
  })

  it('clears the previous preview if a replacement workbook is oversized', async () => {
    const wrapper = await prepare()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    const input = wrapper.get('input[type=file]')
    Object.defineProperty(input.element, 'files', { value: [{ name: 'large.xlsx', size: 32 * 1024 * 1024 + 1 }], configurable: true })
    await input.trigger('change')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain('超过 32 MiB')
    expect(wrapper.text()).not.toContain('应用这')
    expect(wrapper.get('button').attributes('disabled')).toBeDefined()
  })
})
