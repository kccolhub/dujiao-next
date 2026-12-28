<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Smartphone } from 'lucide-vue-next'
import { emptyPhoneProof } from '@/api/auth'
import { userProfileAPI } from '@/api/user'
import { useUserProfileStore } from '@/stores/userProfile'
import { Button } from '@/components/ui/button'
import PhoneVerification from '../PhoneVerification.vue'

const { t } = useI18n()
const store = useUserProfileStore()
const open = ref(false)
const proof = ref(emptyPhoneProof())
const busy = ref(false)
const error = ref('')
const success = ref(false)

async function bind() {
  if (busy.value || !proof.value.sms_ticket || store.profile?.masked_phone) return
  busy.value = true
  error.value = ''
  try {
    await userProfileAPI.bindPhone({ ...proof.value })
    open.value = false
    proof.value = emptyPhoneProof()
    success.value = true
    await store.loadProfile()
  } catch (e) {
    error.value = e instanceof Error ? e.message : t('auth.phone.bindFailed')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="mb-6 border-b pb-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex min-w-0 items-center gap-2">
        <Smartphone class="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <h3 class="text-sm font-medium">{{ t(store.profile?.masked_phone ? 'auth.phone.linked' : 'auth.phone.label') }}</h3>
      </div>
      <span v-if="store.profile?.masked_phone" class="font-mono text-sm">{{ store.profile.masked_phone }}</span>
      <Button v-else-if="!open && !success" type="button" variant="outline" size="sm" @click="open = true">
        {{ t('auth.phone.bind') }}
      </Button>
    </div>
    <p v-if="success" role="status" class="mt-2 text-sm text-muted-foreground">{{ t('auth.phone.success') }}</p>
    <form v-else-if="open && !store.profile?.masked_phone" class="mt-4 max-w-md space-y-4" @submit.prevent="bind">
      <p class="text-sm text-muted-foreground">{{ t('auth.phone.linkHint') }}</p>
      <fieldset class="min-w-0" :disabled="busy">
        <PhoneVerification v-model="proof" purpose="bind" />
      </fieldset>
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <Button type="submit" :disabled="busy || !proof.sms_ticket || proof.sms_code.length !== 6">
        {{ busy ? t('common.loading') : t('auth.phone.confirm') }}
      </Button>
    </form>
  </section>
</template>
