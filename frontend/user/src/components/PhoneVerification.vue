<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { userAuthAPI, type CaptchaPayload } from '@/api'
import { userProfileAPI } from '@/api/user'
import type { PhoneProof } from '@/api/auth'
import { useAppStore } from '@/stores/app'
import ImageCaptcha from './captcha/ImageCaptcha.vue'
import TurnstileCaptcha from './captcha/TurnstileCaptcha.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const props = defineProps<{ purpose: 'login' | 'register' | 'external' | 'bind'; subject?: string }>()
const proof = defineModel<PhoneProof>({ required: true })
const { t } = useI18n()
const app = useAppStore()
const captcha = computed(() => app.config?.captcha)
const enabled = computed(() => props.purpose === 'login' ? captcha.value?.scenes?.login : captcha.value?.scenes?.register_send_code)
const image = ref<InstanceType<typeof ImageCaptcha>>()
const turnstile = ref<InstanceType<typeof TurnstileCaptcha>>()
const payload = ref<CaptchaPayload>({})
const token = ref('')
const error = ref('')
const sending = ref(false)
const remaining = ref(0)
let timer: number | undefined
onUnmounted(() => window.clearInterval(timer))
watch([() => proof.value.phone, () => props.subject], () => {
  proof.value.sms_code = ''
  proof.value.sms_ticket = ''
  error.value = ''
})

async function send() {
  if (remaining.value || sending.value) return
  const phone = proof.value.phone.trim()
  const subject = props.subject
  if (!/^1[3-9]\d{9}$/.test(phone)) {
    error.value = t('auth.phone.invalid')
    return
  }
  if (props.purpose === 'register' && !subject?.includes('@')) {
    error.value = t('auth.phone.emailFirst')
    return
  }
  sending.value = true
  error.value = ''
  try {
    const captcha_payload = enabled.value ? (token.value ? { turnstile_token: token.value } : payload.value) : undefined
    const response = props.purpose === 'bind'
      ? await userProfileAPI.sendBindingSMS({ phone, captcha_payload })
      : await userAuthAPI.sendSMS({
          purpose: props.purpose, phone, captcha_payload,
          email: props.purpose === 'register' ? subject : undefined,
          invite_ticket: props.purpose === 'external' ? subject : undefined,
        })
    if (phone !== proof.value.phone || subject !== props.subject) return
    proof.value.sms_ticket = response.data.data.sms_ticket
    proof.value.sms_code = ''
    remaining.value = 60
    timer = window.setInterval(() => {
      if (--remaining.value <= 0) window.clearInterval(timer)
    }, 1000)
  } catch (err: any) {
    error.value = err?.message || t('auth.phone.failed')
  } finally {
    sending.value = false
    image.value?.refresh()
    turnstile.value?.reset()
    token.value = ''
  }
}
</script>

<template>
  <div class="grid min-w-0 gap-3">
    <label class="grid gap-2 text-sm font-medium">
      {{ t('auth.phone.label') }}
      <span class="flex items-center rounded-xl border bg-background px-3 focus-within:ring-2 focus-within:ring-ring">
        <span class="border-r pr-3 text-muted-foreground">+86</span>
        <input v-model.trim="proof.phone" type="tel" inputmode="numeric" autocomplete="tel-national" required
          pattern="1[3-9][0-9]{9}" maxlength="11" :disabled="sending" :placeholder="t('auth.phone.placeholder')"
          class="h-11 min-w-0 flex-1 bg-transparent pl-3 outline-none" />
      </span>
    </label>
    <template v-if="enabled && remaining === 0">
      <ImageCaptcha v-if="captcha?.provider === 'image'" ref="image" v-model="payload" :disabled="sending" @config-stale="app.loadConfig(true)" />
      <TurnstileCaptcha v-else-if="captcha?.provider === 'turnstile'" ref="turnstile" v-model="token" :site-key="captcha.turnstile?.site_key || ''" />
    </template>
    <div class="flex gap-2">
      <Input v-model="proof.sms_code" class="h-11 min-w-0 flex-1" type="text" inputmode="numeric" maxlength="6"
        required pattern="[0-9]{6}" autocomplete="one-time-code" :aria-label="t('auth.phone.code')" :placeholder="t('auth.phone.code')" />
      <Button type="button" variant="outline" class="h-11" :disabled="sending || remaining > 0" @click="send">
        {{ remaining ? t('auth.phone.retry', { seconds: remaining }) : sending ? t('common.loading') : t('auth.phone.send') }}
      </Button>
    </div>
    <p v-if="error" role="alert" class="text-xs text-destructive">{{ error }}</p>
    <p v-else-if="proof.sms_ticket" role="status" class="text-xs text-muted-foreground">{{ t('auth.phone.sent') }}</p>
  </div>
</template>
