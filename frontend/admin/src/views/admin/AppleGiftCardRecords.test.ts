import { createApp, nextTick } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import i18n from '@/i18n'
import Records from './AppleGiftCardRecords.vue'

const api = vi.hoisted(() => ({
  getAppleReview: vi.fn().mockResolvedValue({ data: { data: { strict_review: true } } }),
  setAppleReview: vi.fn(), getAppleGiftDetail: vi.fn(), getAppleGiftRecords: vi.fn(), getAppleBindings: vi.fn(), stockAppleGift: vi.fn(),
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
  api.getAppleGiftRecords.mockResolvedValue({ data: { data: [
    { ...record, verified: false, sender_name: 'Nodus Test', quoted_recipient: 'original@example.test', mail_to: 'hook@example.test', recipient: 'hook@example.test' },
    { ...record, id: 9, sender: 'gift@example.test', recipient: 'hook@example.test', verified: false },
    { ...record, id: 10, recipient: 'direct@example.test', mail_to: 'direct@example.test' },
    { ...record, id: 11, kind: 'sent', verified: false, recipient: 'friend@example.test', mail_to: 'buyer@example.test' },
  ] } })
  api.getAppleBindings.mockResolvedValue({ data: { data: [] } })
  const pin = 'XTEST00000000001'
  api.getAppleGiftDetail.mockResolvedValue({ data: { data: {
    pin, preview: { subject: 'Mock gift', html: '<b>HTML preview</b>', text: 'Plain preview' },
  } } })
  const app = createApp(Records).use(i18n)
  app.mount(root)
  try {
    await vi.waitFor(() => expect(root.textContent).toContain('待绑定'))
    const rows = root.querySelectorAll('tbody tr')
    expect(rows[0]?.textContent).toContain('Nodus Test非邮箱')
    expect(rows[0]?.textContent).toContain('original@example.test来自转发正文')
    const columns = Array.from(root.querySelectorAll('thead th'), th => th.textContent)
    const addresses = (index: number) => ['原始收卡人', '转发目标'].map(name =>
      rows[index]?.querySelectorAll('td')[columns.indexOf(name)]?.textContent?.trim())
    expect(addresses(0)).toEqual(['original@example.test来自转发正文', 'hook@example.test'])
    expect(addresses(1)).toEqual(['—', 'hook@example.test仅邮件收件人'])
    expect(addresses(2)).toEqual(['direct@example.test', '—'])
    expect(addresses(3)).toEqual(['friend@example.test', '—'])
    expect(rows[0]?.querySelectorAll('wbr')).toHaveLength(2)
    expect(rows[1]?.querySelectorAll('wbr')).toHaveLength(2)
    expect(rows[1]?.textContent).toContain('gift@example.test')
    expect(rows[1]?.textContent).toContain('仅邮件收件人')
    expect(rows[1]?.textContent).not.toContain('非邮箱')
    expect(rows[2]?.textContent).not.toContain('非邮箱')
    expect(api.getAppleGiftDetail).not.toHaveBeenCalled()
    expect(root.textContent).not.toContain(pin)
    const click = (name: string) => [...document.querySelectorAll('button')].find(el => el.textContent?.trim() === name)!.click()
    click('邮件详情')
    await vi.waitFor(() => expect(document.body.textContent).toContain(pin))
    expect(api.getAppleGiftDetail).toHaveBeenCalledWith(8)
    const detail = document.querySelector('dl')?.textContent
    for (const field of ['Nodus Test', '非邮箱', 'original@example.test', '来自转发正文', 'hook@example.test']) {
      expect(detail).toContain(field)
    }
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

it('confirms disabling strict review without backfilling or changing the verification result', async () => {
  const root = document.createElement('div')
  document.body.appendChild(root)
  let strict = true
  const setting = () => ({ data: { data: { strict_review: strict } } })
  api.getAppleReview.mockImplementation(async () => setting())
  api.setAppleReview.mockImplementation(async (next: boolean) => { strict = next; return setting() })
  api.getAppleGiftRecords.mockResolvedValue({ data: { data: [{ ...record, verified: false }] } })
  api.getAppleBindings.mockResolvedValue({ data: { data: [binding] } })
  api.getProducts.mockResolvedValue({ data: { data: [] } })
  api.stockAppleGift.mockClear()
  const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
  const app = createApp(Records).use(i18n)
  app.mount(root)
  try {
    await vi.waitFor(() => expect(root.textContent).toContain('待人工核验'))
    const button = (name: string) => [...document.querySelectorAll('button')].find(el => el.textContent?.trim() === name)!
    button('自动入库配置').click()
    const toggle = () => document.querySelector<HTMLButtonElement>('[role="switch"]')!
    await vi.waitFor(() => expect(toggle()?.getAttribute('aria-checked')).toBe('true'))
    toggle().click()
    await nextTick()
    expect(api.setAppleReview).not.toHaveBeenCalled()
    expect(confirm.mock.calls[0]?.[0]).toContain('可售库存')
    toggle().click()
    await vi.waitFor(() => expect(toggle().getAttribute('aria-checked')).toBe('false'))
    expect(api.setAppleReview).toHaveBeenCalledWith(false)
    expect(root.textContent).toContain('待补入库')
    expect(root.textContent).toContain('严格审核已关闭')
    toggle().click()
    await vi.waitFor(() => expect(root.textContent).toContain('待人工核验'))
    expect(api.setAppleReview).toHaveBeenLastCalledWith(true)
    expect(api.stockAppleGift).not.toHaveBeenCalled()
  } finally {
    app.unmount()
    root.remove()
    confirm.mockRestore()
  }
})
