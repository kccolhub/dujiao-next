import DOMPurify from 'dompurify'

// Keep message layout inside an opaque, scriptless frame. Only supported image
// sources are restored, and no remote request is made until the reader opts in.
export function buildMailPreview(raw: string, showImages = false) {
  const safe = DOMPurify.sanitize(raw, {
    RETURN_DOM_FRAGMENT: true,
    ALLOWED_TAGS: [
      'div','span','p','br','hr','strong','b','em','i','s','u','small','sub','sup','font',
      'code','pre','blockquote','ul','ol','li','a','img','center','header','footer','section',
      'h1','h2','h3','h4','h5','h6','table','caption','thead','tbody','tfoot','tr','th','td',
    ],
    ALLOWED_ATTR: [
      'src','alt','style','color','size','face','width','height','border','align','valign',
      'bgcolor','cellpadding','cellspacing','colspan','rowspan','dir','lang',
    ],
    ALLOW_DATA_ATTR: false,
    ALLOW_ARIA_ATTR: false,
  })
  let remote = false
  for (const node of safe.querySelectorAll<HTMLElement>('[style]')) {
    const styles = node.style
    // Keep ordinary inline typography and spacing, never CSS resources or overlays.
    const rules: string[] = []
    for (const name of Array.from(styles)) {
      if (!/^(?:background-color|color|font(?:-family|-size|-weight|-style)?|line-height|letter-spacing|text-(?:align|decoration|transform)|white-space|vertical-align|border(?:-[a-z-]+)?|(?:padding|margin)(?:-(?:left|right|top|bottom))?|(?:max-|min-)?(?:width|height))$/.test(name)) continue
      const value = styles.getPropertyValue(name)
      if (!/url|image|expression|var\s*\(|[\\{}@;]/i.test(value)) rules.push(name + ':' + value)
    }
    node.setAttribute('style', rules.join(';'))
  }
  for (const image of safe.querySelectorAll('img')) {
    const src = image.getAttribute('src')?.trim() || ''
    if (/^data:image\/(?:gif|png|jpeg|webp);base64,[a-z0-9+/=\s]+$/i.test(src)) continue
    image.removeAttribute('src')
    if (!/^https:\/\//i.test(src)) continue
    remote = true
    if (showImages) {
      image.setAttribute('referrerpolicy', 'no-referrer')
      image.setAttribute('src', src)
    }
  }
  const box = document.createElement('template')
  box.content.appendChild(safe)
  const csp = "default-src 'none'; base-uri 'none'; form-action 'none'; style-src 'unsafe-inline'; img-src data:" + (showImages ? ' https:' : '')
  const html = '<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="' + csp + '">' +
    '<meta name="referrer" content="no-referrer"><style>body{font:15px/1.5 Arial,sans-serif;background:white;color:#222;padding:12px;margin:0;overflow-wrap:anywhere}table,img{max-width:100%!important}img{height:auto!important}a{cursor:default}</style></head><body>' +
    box.innerHTML + '</body></html>'
  return { html, remote }
}
