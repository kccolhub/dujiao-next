const adSenseScriptURL = 'https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js'
let scriptReady: Promise<void> | undefined

function loadAdSense(publisherID: string): Promise<void> {
  if (!scriptReady) {
    scriptReady = new Promise<void>((resolve, reject) => {
      const script = document.createElement('script')
      script.async = true
      script.src = `${adSenseScriptURL}?client=${encodeURIComponent(publisherID)}`
      script.crossOrigin = 'anonymous'
      script.addEventListener('load', () => resolve(), { once: true })
      script.addEventListener('error', () => {
        script.remove()
        reject(new Error('AdSense script failed to load'))
      }, { once: true })
      document.head.appendChild(script)
    }).catch((error: unknown) => {
      scriptReady = undefined
      throw error
    })
  }
  return scriptReady
}

export async function requestAdSenseSlot(element: HTMLElement, publisherID: string): Promise<boolean> {
  try {
    await loadAdSense(publisherID)
    // The article may have been replaced while the script was loading.
    if (!element.isConnected) return false

    const adWindow = window as Window & { adsbygoogle?: Record<string, never>[] }
    const queue = adWindow.adsbygoogle ??= []
    queue.push({})
    return true
  } catch {
    // The article remains readable if the script is blocked or cannot serve an ad.
    return false
  }
}
