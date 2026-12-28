<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { AnalyticsBreakdown } from '@/api/types'
import { province, localName, provinces } from '@/utils/visitorGeo'
import shapes from '@/assets/china.json'

const props = defineProps<{ regions: AnalyticsBreakdown[] }>()
const { t, locale } = useI18n()
const active = ref('')
const colors = ['#bae6fd', '#7dd3fc', '#38bdf8', '#0284c7', '#0369a1', '#1e40af']
const totals = computed(() => {
  const counts = new Map<string, number>()
  for (const row of props.regions) {
    const [country = '', code = '', name = ''] = row.key.split('|')
    const p = province(country, code, name)
    if (p) counts.set(p.code, (counts.get(p.code) ?? 0) + row.count)
  }
  return counts
})
const maximum = computed(() => Math.max(0, ...totals.value.values()))
const areas = computed(() => provinces.map(p => {
  const count = totals.value.get(p.code) ?? 0
  const index = count ? Math.ceil(Math.sqrt(count / maximum.value) * colors.length) - 1 : -1
  return { ...p, fill: colors[index] ?? 'hsl(var(--muted-foreground) / 0.20)', label: localName(p, locale.value) + ' · ' + count.toLocaleString(locale.value) }
}))
const selection = computed(() => areas.value.find(p => p.code === active.value))
</script>

<template>
  <Card class="min-w-0">
    <CardHeader class="p-4 pb-1 sm:px-6">
      <CardTitle>{{ t('admin.analytics.chinaMap') }}</CardTitle>
      <p class="text-xs text-muted-foreground">{{ t('admin.analytics.geoHint') }}</p>
    </CardHeader>
    <CardContent class="px-4 pb-4">
      <svg viewBox="-4 -4 610 584" class="mx-auto h-72 w-full" :aria-label="t('admin.analytics.chinaMap')"
        @mouseleave="active = ''">
        <path v-for="area in areas" :key="area.code" :data-province="area.code"
          :d="area.path" :fill="area.fill" fill-rule="evenodd" tabindex="0" :aria-label="area.label"
          class="cursor-pointer stroke-background stroke-1 outline-none hover:stroke-foreground focus:stroke-foreground"
          @mouseenter="active = area.code" @click="active = area.code" @focus="active = area.code" @blur="active = ''">
          <title>{{ area.label }}</title>
        </path>
        <path :d="shapes.find(s => s.code === 'JD')?.path" class="fill-muted-foreground" />
      </svg>
      <div class="flex flex-wrap items-center justify-between gap-1 text-xs text-muted-foreground">
        <span aria-live="polite">{{ selection?.label ?? (maximum ? t('admin.analytics.pv') : t('admin.analytics.empty')) }}</span>
        <span class="flex items-center gap-1">{{ t('admin.analytics.low') }}
          <span class="flex overflow-hidden rounded-sm"><i v-for="color in colors" :key="color" class="h-2 w-3" :style="{ backgroundColor: color }" /></span>
          {{ t('admin.analytics.high') }}
        </span>
      </div>
    </CardContent>
  </Card>
</template>
