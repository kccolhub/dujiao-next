import { createApp, nextTick, type App } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { adminAPI } from '@/api/admin'
import type { AnalyticsOverview } from '@/api/types'
import i18n from '@/i18n'
import Analytics from './Analytics.vue'

const canImport = vi.hoisted(() => ({ value: false }))
vi.mock('@/stores/auth', () => ({
  useAdminAuthStore: () => ({
    hasPermission: (permission: string) => canImport.value && permission === 'POST:/admin/analytics/adsense/import',
  }),
}))
vi.mock('@/utils/notify', () => ({ notifySuccess: vi.fn() }))
vi.mock('@/api/admin', () => ({
  adminAPI: { getAnalyticsOverview: vi.fn(), importAdSense: vi.fn() },
}))

const overview = (): AnalyticsOverview => ({
  days: 7, timezone: 'Asia/Shanghai', online: 3, today: { pv: 40, uv: 19 },
  trend: [
    { date: '2026-12-24', pv: 4, uv: 2, product_impressions: 0, product_clicks: 0, article_views: 0, read_seconds: 0, ad_requests: 0, ad_visible: 0 },
    { date: '2026-12-25', pv: 40, uv: 19, product_impressions: 20, product_clicks: 2, article_views: 4, read_seconds: 50, ad_requests: 30, ad_visible: 12 },
  ],
  products: [
    { id: 1, title: 'Blue', impressions: 20, clicks: 2, orders: 3 },
    { id: 2, title: 'Green', impressions: 0, clicks: 0, orders: 1 },
  ],
  articles: [{ id: 3, title: 'New post', views: 4, read_seconds: 50 }],
  devices: [{ key: 'desktop', count: 44 }], sources: [{ key: 'direct', count: 44 }],
  countries: [{ key: 'CN', count: 44 }],
  regions: [{ key: 'CN|GD|Guangdong', count: 42 }], cities: [{ key: 'CN|GD|Guangdong|Shenzhen', count: 40 }],
  adsense: { connected: false, currency: '', as_of: '', impressions: 0, revenue: 0, daily: [] },
})
let app: App
let root: HTMLDivElement
const load = vi.mocked(adminAPI.getAnalyticsOverview)
const button = (label: string) => [...root.querySelectorAll('button')].find(el => el.textContent?.trim() === label)!
async function mount(data = overview()) {
  load.mockResolvedValue({ data: { data } })
  app = createApp(Analytics).use(i18n)
  app.mount(root)
  await vi.waitFor(() => expect(root.textContent).toContain('Asia/Shanghai'))
}
beforeEach(() => {
  vi.resetAllMocks()
  canImport.value = false
  root = document.createElement('div')
  document.body.appendChild(root)
  i18n.global.locale.value = 'zh-CN'
})
afterEach(() => {
  app.unmount()
  root.remove()
})

describe('analytics', () => {
  it('renders period rates without clipping or dividing by zero, and supports keyboard chart inspection', async () => {
    await mount()
    expect(load).toHaveBeenCalledWith(7)
    const rows = root.querySelectorAll('tbody tr')
    expect(rows[0]?.textContent).toContain('10%')
    expect(rows[0]?.textContent).toContain('150%')
    expect(rows[1]?.querySelector('td:last-child')?.textContent?.trim()).toBe('下单率 —')
    expect(root.textContent).toContain('12.5 秒')
    expect(root.textContent).toContain('中国')
    expect(root.textContent).toContain('深圳')
    expect(root.querySelector('[data-province="GD"]')?.getAttribute('aria-label')).toContain('广东 · 42')
    expect(root.textContent).toContain('直接访问')
    expect(root.textContent).toContain('未接入官方数据')
    expect(button('导入 CSV')).toBeUndefined()
    root.querySelector<HTMLButtonElement>('button[aria-label^="2026-12-24"]')!.focus()
    await nextTick()
    expect(root.textContent).toContain('2026-12-24')
    button('最近30天').click()
    await vi.waitFor(() => expect(load).toHaveBeenLastCalledWith(30))
  })

  it('distinguishes an empty reporting period from a zero-revenue report', async () => {
    const data = overview()
    data.adsense.connected = true
    data.adsense.currency = 'USD'
    await mount(data)
    expect(root.textContent).toContain('所选时段暂无官方报表记录')
    expect(root.textContent).not.toContain('0.00 USD')
    const date = '2026-12-23'
    load.mockResolvedValueOnce({ data: { data: { ...data, adsense: {
      ...data.adsense, as_of: date, daily: [{ date, impressions: 0, revenue: 0, currency: 'USD' }],
    } } } })
    button('刷新').click()
    await vi.waitFor(() => expect(root.textContent).toContain('0.00 USD'))
    expect(root.querySelectorAll('details tbody tr')).toHaveLength(1)
  })

  it('gates imports by permission and refreshes after a successful CSV upload', async () => {
    canImport.value = true
    vi.mocked(adminAPI.importAdSense).mockResolvedValue({ data: { data: { imported: 1 } } })
    await mount()
    button('导入 CSV').click()
    await nextTick()
    const input = root.querySelector<HTMLInputElement>('input[type=file]')!
    const file = new File(['Date,Impressions,Estimated earnings (USD)\n2026-12-23,10,0.1'], 'report.csv')
    Object.defineProperty(input, 'files', { value: [file] })
    input.dispatchEvent(new Event('change'))
    const currency = root.querySelector<HTMLInputElement>('input[maxlength]')!
    currency.value = 'usd'
    currency.dispatchEvent(new Event('input'))
    await nextTick()
    await nextTick()
    root.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await vi.waitFor(() => expect(adminAPI.importAdSense).toHaveBeenCalledWith(file, 'USD'))
    expect(load).toHaveBeenCalledTimes(2)
  })
})
