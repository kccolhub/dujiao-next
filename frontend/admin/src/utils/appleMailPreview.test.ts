import { describe, expect, it } from 'vitest'
import { buildMailPreview } from './appleMailPreview'

describe('gift card mail preview', () => {
  it('retains table formatting and content without executable or navigable markup', () => {
    const raw = '<table><tr><td style="color:red;position:fixed;background-image:url(https://example.test/tracker)">Gift Card Value: $25</td></tr></table>' +
      '<script>alert(1)</script><a href="https://example.test/redeem">Redeem Now</a><img src="https://example.test/card.png" onerror="alert(1)">' +
      '<iframe src="https://example.test/frame"></iframe><form action="/"><input></form>'
    const result = buildMailPreview(raw)
    expect(result.remote).toBe(true)
    expect(result.html).toContain('<table>')
    expect(result.html).toContain('color:red')
    expect(result.html).toContain('Redeem Now')
    expect(result.html).not.toMatch(/example.test|onerror|href=|<script|<iframe|<form|position:fixed/)
    const loaded = buildMailPreview(raw, true)
    expect(loaded.html).toContain('https://example.test/card.png')
    expect(loaded.html).not.toMatch(/tracker|onerror|href=|<script|<iframe|<form/)
  })
})
