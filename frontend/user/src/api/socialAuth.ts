import { api, userApi } from './client'

export type SocialProvider = 'qq' | 'wechat'
export type SocialFlow = 'login' | 'bind'
export type SocialBinding = { bound: boolean; can_unbind: boolean }
export type SocialCallback = { code: string; state: string; verifier: string }

export const socialAuthAPI = {
  providers: () => api.get('/auth/social/providers'),
  start: (provider: SocialProvider, flow: SocialFlow, verifier: string) =>
    flow === 'bind'
      ? userApi.post(`/me/social/${provider}/start`, { verifier })
      : api.post(`/auth/social/${provider}/start`, { verifier }),
  login: (provider: SocialProvider, payload: SocialCallback) =>
    api.post(`/auth/social/${provider}/callback`, payload),
  bind: (provider: SocialProvider, payload: SocialCallback) =>
    userApi.post(`/me/social/${provider}/callback`, payload),
  binding: (provider: SocialProvider) => userApi.get(`/me/social/${provider}`),
  unbind: (provider: SocialProvider) => userApi.delete(`/me/social/${provider}`),
}
