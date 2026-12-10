import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { socialAuthAPI, type SocialFlow, type SocialProvider } from '../api/socialAuth'
import { normalizeGoogleRedirectReturnPath } from '../utils/googleRedirect'

export const socialProviders = ['qq', 'wechat'] as const

type SocialIntent = {
  flow: SocialFlow
  verifier: string
  returnPath: string
}

const intentKey = (provider: SocialProvider, state: string) => `social-oauth:${provider}:${state}`

export function takeSocialIntent(provider: SocialProvider, state: string): SocialIntent | null {
  if (!/^[A-Za-z0-9_-]{43}$/.test(state)) return null
  const key = intentKey(provider, state)
  const saved = sessionStorage.getItem(key)
  sessionStorage.removeItem(key)
  if (!saved) return null
  const intent = JSON.parse(saved) as Partial<SocialIntent>
  if ((intent.flow !== 'login' && intent.flow !== 'bind') ||
      typeof intent.verifier !== 'string' || !/^[A-Za-z0-9_-]{43}$/.test(intent.verifier)) return null
  return {
    flow: intent.flow,
    verifier: intent.verifier,
    returnPath: normalizeGoogleRedirectReturnPath(intent.returnPath),
  }
}

const authorizeURLByProvider = {
  qq: { origin: 'https://graph.qq.com', pathname: '/oauth2.0/authorize' },
  wechat: { origin: 'https://open.weixin.qq.com', pathname: '/connect/qrconnect' },
}

export function useSocialOAuth() {
  const { t } = useI18n()
  const providers = ref<SocialProvider[]>([])
  const pending = ref<SocialProvider | null>(null)
  const error = ref('')

  onMounted(async () => {
    try {
      const { data } = await socialAuthAPI.providers()
      providers.value = socialProviders.filter(provider => data.data?.[provider] === window.location.origin)
    } catch {
      // Email and other sign-in methods remain available if discovery fails.
    }
  })

  const start = async (provider: SocialProvider, flow: SocialFlow, returnPath?: unknown) => {
    if (pending.value) return
    error.value = ''
    pending.value = provider
    try {
      const bytes = window.crypto.getRandomValues(new Uint8Array(32))
      const verifier = btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
      const { data } = await socialAuthAPI.start(provider, flow, verifier)
      const authorization = new URL(data.data.auth_url)
      const expected = authorizeURLByProvider[provider]
      const state = authorization.searchParams.get('state') || ''
      if (authorization.origin !== expected.origin || authorization.pathname !== expected.pathname ||
          authorization.username || authorization.password || !/^[A-Za-z0-9_-]{43}$/.test(state)) {
        throw new Error(t('auth.social.failed'))
      }
      const intent: SocialIntent = { flow, verifier, returnPath: normalizeGoogleRedirectReturnPath(returnPath) }
      // Only the current tab can finish the authorization it started.
      sessionStorage.setItem(intentKey(provider, state), JSON.stringify(intent))
      window.location.assign(authorization.href)
    } catch (err) {
      error.value = err instanceof Error ? err.message : t('auth.social.failed')
    } finally {
      pending.value = null
    }
  }

  return { providers, pending, error, start }
}
