<template>
  <ins
    v-if="ad"
    :key="`${ad.publisherID}:${ad.slotID}`"
    ref="slot"
    class="adsbygoogle"
    style="display: block"
    :data-ad-client="ad.publisherID"
    :data-ad-slot="ad.slotID"
    data-ad-format="auto"
    data-full-width-responsive="true"
  ></ins>
</template>

<script setup lang="ts">
import { computed, useTemplateRef, watch } from 'vue'
import { useAppStore } from '../stores/app'
import { requestAdSenseSlot } from '../utils/adSense'

const appStore = useAppStore()
const slot = useTemplateRef('slot')
const ad = computed(() => {
  const settings = appStore.config?.blog_adsense
  if (appStore.isResellerTenant || settings?.enabled !== true) return null

  const publisherID = settings.publisher_id
  const slotID = settings.slot_id
  if (typeof publisherID !== 'string' || !/^ca-pub-[0-9]{16}$/.test(publisherID)) return null
  if (typeof slotID !== 'string' || !/^[0-9]{1,20}$/.test(slotID)) return null
  return { publisherID, slotID }
})

watch(slot, (element) => {
  if (element && ad.value) void requestAdSenseSlot(element, ad.value.publisherID)
}, { flush: 'post' })
</script>
