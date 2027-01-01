import { createApp, nextTick } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import i18n from '@/i18n'
import Records from './AppleGiftCardRecords.vue'

const api = vi.hoisted(() => ({
  getAppleGiftRecords: vi.fn(), getAppleBindings: vi.fn(), stockAppleGift: vi.fn(),
  getProducts: vi.fn(), saveAppleBinding: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ adminAPI: api }))
vi.mock('@/stores/auth', () => ({ useAdminAuthStore: () => ({ hasPermission: () => true }) }))
vi.mock('@/utils/notify', () => ({ notifySuccess: vi.fn(), notifyError: vi.fn() }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), RouterLink: { template: '<a><slot /></a>' } }))

const record = { id: 8, amount: '25.00', currency: 'USD', kind: 'received', pin_masked: '************0001', verified: true }
const binding = { product_id: 2, sku_id: 71, amount: record.amount, label: 'Apple US / TEST25', enabled: true, valid: true }

describe('Apple inventory', () => {
  it('keeps unbound mail out of inventory and confirms the exact SKU before retry', async () => {
    const root = document.createElement('div')
    document.body.append(root)
    i18n.global.locale.value = 'zh-CN'
    api.getAppleGiftRecords.mockResolvedValue({ data: { data: [record] } })
    api.getAppleBindings.mockResolvedValueOnce({ data: { data: [] } }).mockResolvedValue({ data: { data: [binding] } })
    api.stockAppleGift.mockResolvedValue({ data: { data: { status: 'stocked' } } })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const button = (name: string) => [...root.querySelectorAll('button')].find(el => el.textContent?.trim() === name)!
    const app = createApp(Records).use(i18n)
    app.mount(root)
    try {
      await vi.waitFor(() => expect(root.textContent).toContain('待绑定'))
      expect(root.textContent).not.toContain('补入库')
      button('刷新').click()
      await vi.waitFor(() => expect(root.textContent).toContain('SKU ID #71'))
      button('补入库').click()
      expect(confirm.mock.calls[0]?.[0]).toContain('SKU ID #71')
      expect(api.stockAppleGift).not.toHaveBeenCalled()
      api.getAppleGiftRecords.mockResolvedValueOnce({ data: { data: [{ ...record, ...binding, stock_status: 'stocked', stock_id: 50, stock_label: binding.label }] } })
      button('补入库').click()
      await nextTick()
      expect(api.stockAppleGift).toHaveBeenCalledWith(8, 71, false)
      await vi.waitFor(() => expect(root.textContent).toContain('库存 ID #50'))
      expect(root.textContent).not.toContain('补入库')
      expect(root.textContent).toContain('************0001')
    } finally {
      app.unmount()
      root.remove()
      confirm.mockRestore()
    }
  })
})
