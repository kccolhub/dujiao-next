import { createApp, h, nextTick, ref } from 'vue'
import { expect, it } from 'vitest'
import i18n from '@/i18n'
import SupplyOverview from './SupplyOverview.vue'

it('reports allocations separately and refreshes the selected day when the period changes', async () => {
  i18n.global.locale.value = 'zh-CN'
  const prices = { paid_amount: '82.00', cost: '67.00', profit: '15.00', missing_count: 0 }
  const data = ref({ ...prices,
    total: 12, applications: [], daily: [{ ...prices, date: '2026-12-18', count: 5 }, { ...prices, date: '2026-12-19', count: 7 }],
    items: [{ ...prices, credential_id: 1, application: 'Marketplace', sku: 'card', sku_code: 'ABC', product_name: 'Gift', count: 12 }],
  })
  const root = document.createElement('div')
  const app = createApp({ render: () => h(SupplyOverview, { data: data.value, currency: 'CNY' }) }).use(i18n)
  app.mount(root)
  try {
    expect(root.textContent).toContain('外部供货')
    expect(root.querySelector('strong')?.textContent).toBe('12')
    expect(root.querySelector('tbody')?.textContent).toContain('Marketplace')
    expect(root.textContent).toContain('2026-12-19 · 7')
    expect(root.querySelector('tbody')?.textContent).toContain('15.00 CNY')
    expect(root.querySelector('dl')?.textContent).toContain('67.00 CNY')
    expect(root.querySelector('[aria-live]')?.textContent).toContain('82.00 CNY')
    root.querySelector('button')?.click()
    await nextTick()
    expect(root.textContent).toContain('2026-12-18 · 5')
    data.value = { ...prices, total: 0, applications: [], daily: [], items: [] }
    await nextTick()
    expect(root.textContent).toContain('所选时段暂无供货')
    expect(root.querySelector('tbody')).toBeNull()
  } finally { app.unmount() }
})

it('shows unavailable amounts instead of reporting zero profit for missing snapshots', () => {
  i18n.global.locale.value = 'zh-CN'
  const data = { total: 1, applications: [], daily: [], items: [], paid_amount: null, cost: null, profit: null, missing_count: 1 }
  const root = document.createElement('div')
  const app = createApp({ render: () => h(SupplyOverview, { data }) }).use(i18n)
  app.mount(root)
  try {
    expect(root.textContent).toContain('1 条记录缺少价格')
    expect(root.querySelector('dl')?.textContent).toContain('毛利—')
  } finally { app.unmount() }
})

it('filters every KPI, daily values and SKUs by ID, keeping the API selected across date ranges', async () => {
  i18n.global.locale.value = 'zh-CN'
  const first = { credential_id: 2, application: '渠道', paid_amount: '17.00', cost: '20.00', profit: '-3.00', missing_count: 0 }
  const second = { credential_id: 7, application: '渠道', paid_amount: '35.00', cost: '23.00', profit: '12.00', missing_count: 1 }
  const a = { ...first, count: 1, date: '2026-12-18' }
  const b = { ...second, count: 2, date: '2026-12-19' }
  const sku = { sku: '1', sku_code: 'ONE', product_name: 'Card' }
  const data = ref({
    total: 3, paid_amount: '52.00', cost: '43.00', profit: '9.00', missing_count: 1,
    daily: [a, b],
    applications: [{ ...first, total: 1, daily: [a] }, { ...second, total: 2, daily: [b] }],
    items: [{ ...a, ...sku }, { ...b, ...sku }],
  })
  const root = document.createElement('div')
  const app = createApp({ render: () => h(SupplyOverview, { data: data.value, currency: 'CNY' }) }).use(i18n)
  app.mount(root)
  const select = root.querySelector('select')!
  const choose = async (id: string) => {
    select.value = id
    select.dispatchEvent(new Event('change'))
    await nextTick()
  }
  const kpis = () => Array.from(root.querySelectorAll('dd'), el => el.textContent)
  try {
    expect(Array.from(select.options, option => option.text)).toEqual(['全部供货 API', '渠道 #2', '渠道 #7'])
    expect(kpis()).toEqual(['3', '52.00 CNY', '43.00 CNY', '9.00 CNY'])
    await choose('2')
    expect(kpis()).toEqual(['1', '17.00 CNY', '20.00 CNY', '-3.00 CNY'])
    expect(root.querySelectorAll('tbody tr')).toHaveLength(1)
    expect(root.querySelector('tbody')?.textContent).toContain('-3.00 CNY')
    expect(root.textContent).not.toContain('缺少价格')
    expect(root.querySelector('[aria-live]')?.textContent).toContain('2026-12-19 · 0')
    expect(root.querySelector('[aria-live]')?.textContent).toContain('0.00 CNY')
    root.querySelector('button')!.click()
    await nextTick()
    expect(root.querySelector('[aria-live]')?.textContent).toContain('-3.00 CNY')
    await choose('7')
    expect(kpis()).toEqual(['2', '35.00 CNY', '23.00 CNY', '12.00 CNY'])
    expect(root.textContent).toContain('1 条记录缺少价格')
    expect(root.querySelector('[aria-live]')?.textContent).toContain('2026-12-19 · 2')
    expect(root.querySelector('[aria-live]')?.textContent).toContain('12.00 CNY')
    await choose('0')
    expect(kpis()).toEqual(['3', '52.00 CNY', '43.00 CNY', '9.00 CNY'])
    expect(root.querySelectorAll('tbody tr')).toHaveLength(2)
    await choose('2')
    data.value = { ...data.value, ...second, total: 2, daily: [b], items: [{ ...b, ...sku }],
      applications: [{ ...first, total: 0, daily: [] }, { ...second, total: 2, daily: [b] }] }
    await nextTick()
    expect(select.value).toBe('2')
    expect(root.textContent).toContain('所选时段暂无供货')
    expect(root.querySelector('tbody')).toBeNull()
  } finally { app.unmount() }
})
