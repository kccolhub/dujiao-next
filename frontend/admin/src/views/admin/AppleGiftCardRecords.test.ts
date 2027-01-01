import { createApp, nextTick } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import i18n from '@/i18n'
import Records from './AppleGiftCardRecords.vue'

const api = vi.hoisted(() => ({
  getAppleGiftDetail: vi.fn(), getAppleGiftRecords: vi.fn(), getAppleBindings: vi.fn(), stockAppleGift: vi.fn(),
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

it('loads the original PIN only on opening the record and isolates HTML', async () => {
  const root = document.createElement('div')
  document.body.appendChild(root)
  api.getAppleGiftRecords.mockResolvedValue({ data: { data: [record] } })
  api.getAppleBindings.mockResolvedValue({ data: { data: [] } })
  const pin = 'XTEST00000000001'
  api.getAppleGiftDetail.mockResolvedValue({ data: { data: {
    pin, preview: { subject: 'Mock gift', html: '<b>HTML preview</b>', text: 'Plain preview' },
  } } })
  const app = createApp(Records).use(i18n)
  app.mount(root)
  try {
    await vi.waitFor(() => expect(root.textContent).toContain('待绑定'))
    expect(api.getAppleGiftDetail).not.toHaveBeenCalled()
    expect(root.textContent).not.toContain(pin)
    const click = (name: string) => [...document.querySelectorAll('button')].find(el => el.textContent?.trim() === name)!.click()
    click('邮件详情')
    await vi.waitFor(() => expect(document.body.textContent).toContain(pin))
    expect(api.getAppleGiftDetail).toHaveBeenCalledWith(8)
    const frame = document.querySelector('iframe')!
    expect(frame.getAttribute('sandbox')).toBe('')
    expect(frame.getAttribute('srcdoc')).toContain('HTML preview')
    click('纯文本')
    await nextTick()
    expect(document.querySelector('pre')?.textContent).toBe('Plain preview')
    expect(document.querySelector('iframe')).toBeNull()
  } finally {
    app.unmount()
    root.remove()
  }
})
