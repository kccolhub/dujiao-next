import assert from 'node:assert/strict'
import test, { type TestContext } from 'node:test'
import { adSlotRegistration, articleLoaded, productAnalytics, trackNavigation } from '../src/utils/storefrontAnalytics.ts'
import { requestAdSenseSlot } from '../src/utils/adSense.ts'

class Observer {
  static instance: Observer
  targets = new Set<Element>()
  callback: IntersectionObserverCallback
  constructor(callback: IntersectionObserverCallback) {
    this.callback = callback
    Observer.instance = this
  }
  observe(el: Element) { this.targets.add(el) }
  unobserve(el: Element) { this.targets.delete(el) }
  disconnect() { this.targets.clear() }
  sample(target: Element, ratio: number) {
    assert(this.targets.has(target))
    this.callback([{
      target, isIntersecting: ratio > 0, intersectionRatio: ratio,
      intersectionRect: { width: 10, height: 10 },
    } as IntersectionObserverEntry], this as unknown as IntersectionObserver)
  }
}

function browser(t: TestContext) {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout', 'Date'], now: Date.now() })
  t.mock.method(performance, 'now', () => Date.now())
  const doc = Object.assign(new EventTarget(), {
    hidden: false, referrer: 'https://www.google.com/search?q=sensitive',
    createElement: () => new EventTarget(),
    head: { appendChild: (el: EventTarget) => el.dispatchEvent(new Event('load')) },
  })
  const win = Object.assign(new EventTarget(), {
    setInterval, setTimeout, clearTimeout, clearInterval, IntersectionObserver: Observer,
    adsbygoogle: [] as unknown[],
  })
  const stored = new Map<string, string>()
  const nav = { userAgent: 'Android Mobile', doNotTrack: '0', globalPrivacyControl: false }
  const requests: { url: string; options: RequestInit; body: any }[] = []
  const globals = {
    window: win, document: doc, navigator: nav, location: { hostname: 'shop.test' },
    IntersectionObserver: Observer,
    localStorage: {
      getItem: (key: string) => stored.get(key),
      setItem: (key: string, value: string) => stored.set(key, value),
      removeItem: (key: string) => stored.delete(key),
    },
    fetch: (url: string, options: RequestInit) => {
      requests.push({ url, options, body: JSON.parse(String(options.body)) })
      return Promise.reject(new Error('offline'))
    },
  }
  const restore: (() => void)[] = []
  for (const [name, value] of Object.entries(globals)) {
    const original = Object.getOwnPropertyDescriptor(globalThis, name)
    Object.defineProperty(globalThis, name, { configurable: true, value })
    restore.push(() => {
      if (original) Object.defineProperty(globalThis, name, original)
      else Reflect.deleteProperty(globalThis, name)
    })
  }
  t.after(() => {
    nav.globalPrivacyControl = true
    trackNavigation('home', true, false)
    restore.forEach(reset => reset())
  })
  return {
    win, nav, stored, requests,
    events: () => requests.flatMap(r => r.body.events),
    tick: (ms: number) => t.mock.timers.tick(ms),
    hidden(value: boolean) {
      doc.hidden = value
      doc.dispatchEvent(new Event('visibilitychange'))
    },
  }
}

function card(id: number) {
  const el = Object.assign(new EventTarget(), { tagName: 'ARTICLE', isConnected: true }) as unknown as HTMLElement
  productAnalytics.mounted!(el, { value: id } as any, {} as any, null)
  return el
}

test('public route changes, not template updates or private routes, emit anonymous batches', t => {
  const { requests, events, tick, stored } = browser(t)
  for (const name of ['checkout', 'payment', 'personal-center', 'reseller-dashboard', 'user-login', 'not-found']) {
    trackNavigation(name, true, false)
  }
  trackNavigation('home', false, false)
  assert.equal(stored.size, 0)
  trackNavigation('home', true, true)
  trackNavigation('home', true, true)
  trackNavigation('products', true, false)
  for (let i = 1; i <= 21; i++) card(i).dispatchEvent(new Event('click'))
  tick(2000)
  assert.deepEqual(requests.map(r => r.body.events.length), [1, 20, 2])
  assert.deepEqual(events().filter(e => e.type === 'page_view').map(e => e.page), ['home', 'products'])
  assert.equal(new Set(events().map(e => e.id)).size, 23)
  assert.equal(new Set(requests.map(r => r.body.visitor_id)).size, 1)
  for (const { url, options, body } of requests) {
    assert.equal(url, '/api/v1/public/analytics/events')
    assert.equal(options.credentials, 'omit')
    assert.equal(options.referrerPolicy, 'no-referrer')
    assert.equal(options.keepalive, true)
    assert.equal(body.source, 'search')
    assert.equal(body.device, 'mobile')
    assert.match(body.visitor_id, /^[a-f0-9]{32}$/)
    assert(!JSON.stringify(body).includes('sensitive'))
  }
  trackNavigation('checkout', true, true)
  tick(60000)
  assert.equal(requests.length, 3)
})

test('a long hidden interval resumes presence immediately without counting a second page view', t => {
  const { events, hidden, tick } = browser(t)
  trackNavigation('home', true, false)
  hidden(true)
  tick(310000)
  hidden(false)
  assert.deepEqual(events().map(e => e.type), ['page_view', 'heartbeat'])
})

test('DNT and GPC suppress collection, clear identifiers and discard queued events', t => {
  const { nav, stored, requests, tick } = browser(t)
  trackNavigation('home', true, false)
  tick(2000)
  assert.equal(stored.size, 1)
  card(10).dispatchEvent(new Event('click'))
  nav.globalPrivacyControl = true
  trackNavigation('blog', true, false)
  assert.equal(stored.size, 0)
  nav.globalPrivacyControl = false
  nav.doNotTrack = '1'
  trackNavigation('home', true, false)
  tick(61000)
  assert.equal(requests.length, 1)
  nav.doNotTrack = '0'
  trackNavigation('home', true, false)
  tick(2000)
  assert.notEqual(requests[1]!.body.visitor_id, requests[0]!.body.visitor_id)
})

test('persistent visitor ID expires without extending its lifetime on repeat visits', t => {
  const { requests, tick, stored } = browser(t)
  trackNavigation('about', true, false)
  trackNavigation('cart', true, false)
  const initial = [...stored.values()][0]!
  tick(29 * 86400000)
  trackNavigation('blog', true, false)
  trackNavigation('checkout', true, false)
  assert.equal([...stored.values()][0], initial)
  tick(86400000)
  trackNavigation('home', true, false)
  tick(2000)
  assert.equal(requests[0]!.body.visitor_id, requests[1]!.body.visitor_id)
  assert.notEqual(requests[0]!.body.visitor_id, requests[2]!.body.visitor_id)
  assert.equal(stored.size, 1)
})

test('an unmounted card cannot finish an impression, and a hidden page cannot start one', t => {
  const { tick, events, hidden } = browser(t)
  hidden(true)
  trackNavigation('products', true, false)
  const el = card(9)
  tick(62000)
  assert.equal(events().length, 0)
  hidden(false)
  Observer.instance.sample(el, 1)
  tick(900)
  productAnalytics.beforeUnmount!(el, {} as any, {} as any, null)
  el.dispatchEvent(new Event('click'))
  tick(5000)
  assert.deepEqual(events().map(e => e.type), ['page_view'])
})

test('half-visible cards require one uninterrupted second, deduplicate and reset on the next page', t => {
  const { tick, events, hidden } = browser(t)
  trackNavigation('products', true, false)
  const first = card(8)
  const duplicate = card(8)
  const observer = Observer.instance
  observer.sample(first, 0.6)
  tick(800)
  observer.sample(first, 0.49)
  tick(400)
  observer.sample(first, 0.5)
  tick(700)
  hidden(true)
  tick(10000)
  hidden(false)
  observer.sample(first, 0.5)
  observer.sample(duplicate, 1)
  tick(999)
  assert.equal(events().length, 1)
  tick(1)
  first.dispatchEvent(new Event('click'))
  duplicate.dispatchEvent(new Event('click'))
  trackNavigation('category-products', true, false)
  assert.equal(observer.targets.size, 0)
  const next = card(8)
  Observer.instance.sample(next, 1)
  tick(1000)
  hidden(true)
  assert.deepEqual(events().map(e => e.type), ['page_view', 'product_impression', 'product_click', 'page_view', 'product_impression'])
  assert.equal(events().at(-1).page, 'category')
})

test('only successful blog loads start reading; hidden time is excluded and lifecycle flushes are idempotent', t => {
  const { win, tick, hidden, events } = browser(t)
  trackNavigation('blog-detail', true, false)
  tick(10000)
  articleLoaded(0)
  articleLoaded(71)
  articleLoaded(71)
  tick(5500)
  hidden(true)
  tick(120000)
  hidden(false)
  tick(60000)
  tick(2500)
  win.dispatchEvent(new Event('pagehide'))
  hidden(true)
  assert.deepEqual(events().map(e => e.type), ['page_view', 'article_view', 'read_time', 'heartbeat', 'read_time', 'heartbeat', 'read_time'])
  assert.deepEqual(events().filter(e => e.type === 'read_time').map(e => e.seconds), [5, 60, 3])
  assert.equal(events()[1].target_id, 71)
})

test('only a queued slot gets ad events, visibility is separate and ad clicks are ignored', async t => {
  const { win, events, tick, hidden } = browser(t)
  trackNavigation('blog-detail', true, false)
  articleLoaded(16)
  const register = adSlotRegistration()
  const el = Object.assign(new EventTarget(), { isConnected: false }) as unknown as HTMLElement
  assert.equal(await requestAdSenseSlot(el, 'test'), false)
  Object.defineProperty(el, 'isConnected', { value: true })
  assert.equal(await requestAdSenseSlot(el, 'test'), true)
  assert.equal(win.adsbygoogle.length, 1)
  const release = register(el)
  el.dispatchEvent(new Event('click'))
  Observer.instance.sample(el, 0.6)
  tick(1000)
  release?.()
  hidden(true)
  assert.deepEqual(events().filter(e => e.type.startsWith('ad_')).map(e => e.type), ['ad_request', 'ad_visible'])
  assert(!events().some(e => e.type.includes('click')))
  trackNavigation('about', true, false)
  assert.equal(register(el), undefined)
})
