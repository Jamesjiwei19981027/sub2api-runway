import { beforeEach, describe, expect, it, vi } from 'vitest'
import { bindLiandongOrderNo, getHistory, redeem } from '../redeem'

const { get, post, put } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, post, put } }))

describe('redemption history pagination', () => {
  beforeEach(() => vi.clearAllMocks())

  it.each([[undefined, undefined, 1, 20], [3, 50, 3, 50], [2, 100, 2, 100]])(
    'sends page %s and size %s to the server', async (page, size, expectedPage, expectedSize) => {
      const response = { items: [], total: 105, page: expectedPage, page_size: expectedSize, pages: 6 }
      get.mockResolvedValue({ data: response })
      expect(await getHistory(page, size)).toEqual(response)
      expect(get).toHaveBeenCalledWith('/redeem/history', {
        params: { page: expectedPage, page_size: expectedSize }
      })
    }
  )

  it('sends optional liandong_order_no when redeeming and binds order numbers on history records', async () => {
    post.mockResolvedValue({ data: { message: 'ok', type: 'balance', value: 50, liandong_order_no: 'LD20261209001' } })
    await redeem('CODE-1234', '  LD20261209001  ')
    expect(post).toHaveBeenCalledWith('/redeem', {
      code: 'CODE-1234',
      liandong_order_no: 'LD20261209001'
    })

    put.mockResolvedValue({ data: { id: 9, code: 'CODE-1234', liandong_order_no: 'LD20261209002' } })
    const bound = await bindLiandongOrderNo(9, ' LD20261209002 ')
    expect(put).toHaveBeenCalledWith('/redeem/history/9/order-no', {
      liandong_order_no: 'LD20261209002'
    })
    expect(bound.liandong_order_no).toBe('LD20261209002')
  })
})
