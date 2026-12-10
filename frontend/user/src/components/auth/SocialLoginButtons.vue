<template>
  <div v-if="providers.length" class="space-y-2">
    <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
      <Button
        v-for="provider in providers"
        :key="provider"
        type="button"
        variant="outline"
        class="h-11 whitespace-normal"
        :disabled="disabled || !!pending"
        :aria-busy="pending === provider"
        @click="start(provider, 'login', route.query.redirect)"
      >
        {{ pending === provider ? t('auth.social.processing') : t(`auth.social.signIn.${provider}`) }}
      </Button>
    </div>
    <Alert v-if="error" variant="destructive" role="alert">
      <AlertDescription>{{ error }}</AlertDescription>
    </Alert>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useSocialOAuth } from '../../composables/useSocialOAuth'
import { Button } from '../ui/button'
import { Alert, AlertDescription } from '../ui/alert'

defineProps<{ disabled: boolean }>()
const route = useRoute()
const { t } = useI18n()
const { providers, pending, error, start } = useSocialOAuth()
</script>
