import type { ObjectDirective } from 'vue'

// 仅列举允许统计的公开页面。路由参数、查询字符串和来源网址不进入事件。
const pages = new Map([
  ['home', 'home'], ['products', 'products'], ['category-products', 'category'],
  ['product-detail', 'product'], ['blog', 'blog'], ['blog-detail', 'article'],
  ['notice', 'notice'], ['about', 'about'],
])

type EventName = 'page_view' | 'product_impression' | 'product_click' | 'article_view'
  | 'read_time' | 'ad_request' | 'ad_visible' | 'heartbeat'
type AnalyticsEvent = { id: string; type: EventName; page: string; target_id?: number; seconds?: number }
type Target = { id: number; type: 'product_impression' | 'ad_visible'; timer?: number }

const visitorKey = 'storefront-visitor-v1'
const lifetime = 30 * 86400000
let visitor: { id: string; expires: number } | undefined

function optedOut() {
  const nav = navigator as Navigator & { globalPrivacyControl?: boolean; msDoNotTrack?: string }
  const dnt = nav.doNotTrack || nav.msDoNotTrack || (window as Window & { doNotTrack?: string }).doNotTrack
  if (nav.globalPrivacyControl || dnt === '1' || dnt === 'yes') {
    visitor = undefined
    try { localStorage.removeItem(visitorKey) } catch { /* storage disabled */ }
    return true
  }
  return false
}

function randomId() {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
}

function visitorId() {
  const now = Date.now()
  if (visitor && visitor.expires > now) return visitor.id
  try {
    const stored = JSON.parse(localStorage.getItem(visitorKey) || 'null')
    if (typeof stored?.id === 'string' && /^[0-9a-f]{32}$/.test(stored.id)
      && Number.isSafeInteger(stored.expires) && stored.expires > now && stored.expires <= now + lifetime) {
      visitor = stored
      return stored.id
    }
    localStorage.removeItem(visitorKey)
  } catch { /* no storage or invalid JSON */ }
  visitor = { id: randomId(), expires: now + lifetime }
  try { localStorage.setItem(visitorKey, JSON.stringify(visitor)) } catch { /* in-memory only */ }
  return visitor.id
}

function source() {
  if (!document.referrer) return 'direct'
  try {
    const host = new URL(document.referrer).hostname
    if (host === location.hostname) return 'internal'
    if (/(^|\.)(google\.[a-z.]+|bing\.com|baidu\.com|duckduckgo\.com|yahoo\.com|sogou\.com|so\.com)$/.test(host)) return 'search'
    if (/(^|\.)(t\.me|x\.com|t\.co|weibo\.com|twitter\.com|instagram\.com|facebook\.com|reddit\.com|youtube\.com|zhihu\.com|douyin\.com)$/.test(host)) return 'social'
  } catch { return 'direct' }
  return 'referral'
}

function device() {
  const ua = navigator.userAgent
  if (/ipad|tablet|android(?!.*mobile)/i.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1)) return 'tablet'
  return /mobile|iphone|ipod/i.test(ua) ? 'mobile' : 'desktop'
}

function createVisit(page: string) {
  const events: AnalyticsEvent[] = []
  const seen = new Set<string>()
  const targets = new Map<Element, Target>()
  let observer: IntersectionObserver | undefined
  let flushTimer: number | undefined
  let heartbeat: number | undefined
  let visible = false
  let lastSentAt = 0
  let articleId: number | undefined
  let readingSince = 0
  let remainingMs = 0

  function flush() {
    window.clearTimeout(flushTimer)
    flushTimer = undefined
    const batch = events.splice(0)
    if (!batch.length || optedOut()) return
    lastSentAt = Date.now()
    try {
      // 不附带登录态或 Referer。keepalive 在离开页面时也可以发送最后一批。
      void fetch('/api/v1/public/analytics/events', {
        method: 'POST', credentials: 'omit', referrerPolicy: 'no-referrer', redirect: 'error',
        keepalive: true, headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ visitor_id: visitorId(), device: device(), source: source(), events: batch }),
      }).catch(() => {})
    } catch { /* network and storage failures must not block navigation */ }
  }

  function record(type: EventName, target_id?: number, seconds?: number) {
    if (type !== 'heartbeat' && type !== 'read_time') {
      const key = type + ':' + target_id
      if (seen.has(key)) return
      seen.add(key)
    }
    let id: string
    try { id = randomId() } catch { return }
    events.push({ id, type, page, target_id, seconds })
    if (events.length >= 20) flush()
    else flushTimer ??= window.setTimeout(flush, 2000)
  }

  function checkpoint() {
    if (!articleId || !visible) return
    const now = performance.now()
    const elapsed = remainingMs + now - readingSince
    readingSince = now
    remainingMs = elapsed % 1000
    const seconds = Math.min(120, Math.floor(elapsed / 1000))
    if (seconds > 0) record('read_time', articleId, seconds)
  }

  function read(id: number) {
    if (page !== 'article' || articleId || !Number.isSafeInteger(id) || id <= 0) return
    articleId = id
    if (visible) {
      readingSince = performance.now()
      record('article_view', id)
    }
  }

  function cancel(target: Target) {
    window.clearTimeout(target.timer)
    target.timer = undefined
  }

  function intersections(entries: IntersectionObserverEntry[]) {
    for (const entry of entries) {
      const target = targets.get(entry.target)
      if (!target) continue
      if (!visible || !entry.isIntersecting || entry.intersectionRatio < 0.5
        || !entry.intersectionRect.width || !entry.intersectionRect.height) {
        cancel(target)
        continue
      }
      target.timer ??= window.setTimeout(() => {
        if (visible && entry.target.isConnected && !document.hidden) record(target.type, target.id)
        observer?.unobserve(entry.target)
      }, 1000)
    }
  }

  function observe(element: HTMLElement, target: Target) {
    targets.set(element, target)
    if (typeof IntersectionObserver === 'function') {
      observer ??= new IntersectionObserver(intersections, { threshold: 0.5 })
      if (visible) observer.observe(element)
    }
    return () => {
      cancel(target)
      observer?.unobserve(element)
      targets.delete(element)
    }
  }

  function product(element: HTMLElement, id: number) {
    const remove = observe(element, { type: 'product_impression', id })
    const click = () => { if (visible) record('product_click', id) }
    const enter = (event: KeyboardEvent) => {
      if (element.tagName !== 'A' && event.target === element && event.key === 'Enter') click()
    }
    // 快速购买按钮会停止冒泡，在捕获阶段统计同一张商品卡的点击。
    element.addEventListener('click', click, { capture: true })
    element.addEventListener('keydown', enter)
    return () => {
      element.removeEventListener('click', click, { capture: true })
      element.removeEventListener('keydown', enter)
      remove()
    }
  }

  function ad(element: HTMLElement) {
    if (!articleId) return
    record('ad_request', articleId)
    const remove = observe(element, { type: 'ad_visible', id: articleId })
    // 广告加载前 ins 可能为零高，填充后需重新采样实际广告位。
    const resize = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(() => {
      const target = targets.get(element)
      if (!visible || !target) return
      cancel(target)
      observer?.unobserve(element)
      observer?.observe(element)
    })
    resize?.observe(element)
    return () => { resize?.disconnect(); remove() }
  }

  function show() {
    if (visible || document.hidden || optedOut()) return
    visible = true
    if (lastSentAt && Date.now() - lastSentAt >= 60000) {
      record('heartbeat')
      flush()
    } else {
      record('page_view')
    }
    if (articleId) {
      record('article_view', articleId)
      readingSince = performance.now()
    }
    for (const element of targets.keys()) observer?.observe(element)
    heartbeat = window.setInterval(() => {
      if (document.hidden) return
      checkpoint()
      record('heartbeat')
      flush()
    }, 60000)
  }

  function hide() {
    checkpoint()
    visible = false
    window.clearInterval(heartbeat)
    observer?.disconnect()
    targets.forEach(cancel)
    flush()
  }

  function visibility() {
    if (document.hidden) hide()
    else show()
  }

  document.addEventListener('visibilitychange', visibility)
  window.addEventListener('pagehide', hide)
  window.addEventListener('pageshow', show)
  show()
  return {
    read, ad, product,
    stop() {
      hide()
      targets.clear()
      document.removeEventListener('visibilitychange', visibility)
      window.removeEventListener('pagehide', hide)
      window.removeEventListener('pageshow', show)
    },
  }
}

let current: ReturnType<typeof createVisit> | undefined

export function trackNavigation(name: unknown, allow: boolean, samePath: boolean) {
  const page = typeof name === 'string' ? pages.get(name) : undefined
  const enabled = !optedOut() && allow && typeof globalThis.crypto?.getRandomValues === 'function'
  if (enabled && page && current && samePath) return
  current?.stop()
  current = enabled && page ? createVisit(page) : undefined
}

export function articleLoaded(id: number) {
  current?.read(id)
}

export function adSlotRegistration() {
  const visit = current
  return (element: HTMLElement) => visit === current ? visit?.ad(element) : undefined
}

const bindings = new WeakMap<HTMLElement, { visit: typeof current; id: number; remove: () => void }>()
function bindProduct(element: HTMLElement, { value }: { value: number }) {
  const previous = bindings.get(element)
  if (previous && previous.visit === current && previous.id === value) return
  previous?.remove()
  bindings.delete(element)
  if (current && Number.isSafeInteger(value) && value > 0) {
    bindings.set(element, { visit: current, id: value, remove: current.product(element, value) })
  }
}

export const productAnalytics: ObjectDirective<HTMLElement, number> = {
  mounted: bindProduct,
  updated: bindProduct,
  beforeUnmount(element) {
    bindings.get(element)?.remove()
    bindings.delete(element)
  },
}
