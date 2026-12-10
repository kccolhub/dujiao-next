<template>
  <div class="flex min-h-[50vh] items-center justify-center px-6 py-12 text-center">
    <p v-if="loading" role="status" class="text-sm text-muted-foreground">
      {{ t('auth.social.processing') }}
    </p>
    <div v-else-if="error" class="space-y-3">
      <p role="alert" class="text-sm text-destructive">{{ error }}</p>
      <RouterLink :to="isBinding ? '/me/security' : '/auth/login'" class="text-sm underline">
        {{ t(isBinding ? 'auth.social.backToSecurity' : 'auth.social.back') }}
      </RouterLink>
    </div>
    <InviteCodeDialog @success="continueAfterLogin" @cancel="router.replace('/auth/login')" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { socialAuthAPI } from '../../api/socialAuth'
import InviteCodeDialog from '../../components/InviteCodeDialog.vue'
import { takeSocialIntent } from '../../composables/useSocialOAuth'
import { useUserAuthStore } from '../../stores/userAuth'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const auth = useUserAuthStore()
const loading = ref(true)
const error = ref('')
const isBinding = ref(false)
let returnPath = '/me/orders'

const continueAfterLogin = async (result: { requiresTotp: boolean; inviteRequired?: boolean }) => {
  if (result.inviteRequired) return
  if (result.requiresTotp) {
    await router.replace({ path: '/auth/login', query: { social2fa: '1', redirect: returnPath } })
    return
  }
  await router.replace(returnPath)
}

onMounted(async () => {
  const { provider } = route.params
  const { code, state } = route.query
  // Remove the authorization code from the visible URL before making API calls.
  window.history.replaceState(window.history.state, '', route.path)

  try {
    if ((provider !== 'qq' && provider !== 'wechat') || typeof state !== 'string') {
      throw new Error(t('auth.social.invalid'))
    }
    const intent = takeSocialIntent(provider, state)
    if (!intent) throw new Error(t('auth.social.invalid'))
    isBinding.value = intent.flow === 'bind'
    if (typeof code !== 'string' || code === '') throw new Error(t('auth.social.invalid'))

    returnPath = intent.returnPath
    const payload = { code, state, verifier: intent.verifier }
    if (isBinding.value) {
      await socialAuthAPI.bind(provider, payload)
      await router.replace({ path: '/me/security', query: { socialBound: provider } })
      return
    }
    await continueAfterLogin(await auth.socialLogin(provider, payload))
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('auth.social.failed')
  } finally {
    loading.value = false
  }
})
</script>
