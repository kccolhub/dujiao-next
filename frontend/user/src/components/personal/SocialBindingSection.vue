<template>
  <section v-if="visibleProviders.length" class="mb-6 space-y-3 rounded-xl border p-4">
    <h3 class="text-sm font-semibold">{{ t('auth.social.linkedAccounts') }}</h3>
    <div v-for="provider in visibleProviders" :key="provider" class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <p class="text-sm font-medium">{{ t(`auth.social.provider.${provider}`) }}</p>
        <p class="text-xs text-muted-foreground">
          {{ t(bindings[provider]?.bound ? 'auth.social.linked' : 'auth.social.unlinked') }}
        </p>
      </div>
      <Button
        v-if="bindings[provider]?.bound"
        type="button"
        variant="outline"
        class="h-11"
        :disabled="busy || !bindings[provider]?.can_unbind"
        @click="unlink(provider)"
      >
        {{ t('auth.social.unlink') }}
      </Button>
      <Button
        v-else
        type="button"
        variant="outline"
        class="h-11"
        :disabled="busy || !bindings[provider]"
        :aria-busy="pending === provider"
        @click="start(provider, 'bind')"
      >
        {{ t('auth.social.link') }}
      </Button>
    </div>
    <p v-if="linkNotice" role="status" class="text-sm text-success">{{ linkNotice }}</p>
    <Alert v-if="error || bindingError" variant="destructive" role="alert">
      <AlertDescription>{{ error || bindingError }}</AlertDescription>
    </Alert>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { socialAuthAPI, type SocialBinding, type SocialProvider } from '../../api/socialAuth'
import { socialProviders, useSocialOAuth } from '../../composables/useSocialOAuth'
import { Button } from '../ui/button'
import { Alert, AlertDescription } from '../ui/alert'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { providers, pending, error, start } = useSocialOAuth()
const bindings = ref<Partial<Record<SocialProvider, SocialBinding>>>({})
const bindingError = ref('')
const linkNotice = ref('')
const unlinking = ref(false)
const busy = computed(() => unlinking.value || pending.value !== null)
const visibleProviders = computed(() =>
  socialProviders.filter(provider => providers.value.includes(provider) || bindings.value[provider]?.bound),
)

const refresh = async () => {
  const results = await Promise.allSettled(socialProviders.map(async provider => {
    const { data } = await socialAuthAPI.binding(provider)
    bindings.value[provider] = data.data
  }))
  if (results.some(result => result.status === 'rejected')) bindingError.value = t('auth.social.loadFailed')
}

const unlink = async (provider: SocialProvider) => {
  unlinking.value = true
  bindingError.value = ''
  linkNotice.value = ''
  try {
    await socialAuthAPI.unbind(provider)
    linkNotice.value = t('auth.social.unlinkSuccess')
    await refresh()
  } catch (err) {
    bindingError.value = err instanceof Error ? err.message : t('auth.social.failed')
  } finally {
    unlinking.value = false
  }
}

onMounted(async () => {
  const { socialBound, ...query } = route.query
  if (socialBound === 'qq' || socialBound === 'wechat') {
    linkNotice.value = t('auth.social.linkSuccess')
    await router.replace({ path: route.path, query })
  }
  await refresh()
})
</script>
