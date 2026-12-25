<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { AnalyticsDay } from '@/api/types'

const props = defineProps<{ points: AnalyticsDay[] }>()
const { t, locale } = useI18n()
const groups = {
  traffic: ['pv', 'uv'],
  product: ['product_impressions', 'product_clicks'],
  article: ['article_views'],
  ads: ['ad_requests', 'ad_visible'],
} as const
const group = ref<keyof typeof groups>('traffic')
const metrics = computed(() => groups[group.value])
const selected = ref(0)
watch(() => props.points, points => { selected.value = points.length - 1 }, { immediate: true })
const point = computed(() => props.points[selected.value])
const peak = computed(() => Math.max(0, ...props.points.flatMap(day => metrics.value.map(key => day[key]))))
const describe = (day: AnalyticsDay) =>
  [day.date, ...metrics.value.map(key => t('admin.analytics.' + key) + ' ' + day[key].toLocaleString(locale.value))].join(' · ')
</script>

<template>
  <Card class="min-w-0">
    <CardHeader class="flex-row flex-wrap items-center justify-between gap-3 p-4 sm:p-6">
      <CardTitle>{{ t('admin.analytics.trend') }}</CardTitle>
      <div class="flex flex-wrap gap-1 rounded-lg bg-muted p-1">
        <Button v-for="(_, key) in groups" :key="key" size="xs"
          :variant="group === key ? 'default' : 'ghost'" :aria-pressed="group === key" @click="group = key">
          {{ t('admin.analytics.' + key) }}
        </Button>
      </div>
    </CardHeader>
    <CardContent class="px-4 sm:px-6">
      <template v-if="peak && point">
        <div class="flex flex-wrap items-center gap-x-5 gap-y-2 text-sm tabular-nums">
          <span class="text-muted-foreground">{{ point.date }}</span>
          <span v-for="(key, i) in metrics" :key="key" class="flex items-center gap-2">
            <i class="size-2 rounded-full" :class="i ? 'bg-emerald-500' : 'bg-blue-500'" />
            {{ t('admin.analytics.' + key) }}
            <strong>{{ point[key].toLocaleString(locale) }}</strong>
          </span>
        </div>
        <div class="mt-5 flex gap-2 text-xs tabular-nums text-muted-foreground">
          <div class="flex h-44 flex-col items-end justify-between">
            <span>{{ peak.toLocaleString(locale) }}</span>
            <span>0</span>
          </div>
          <div class="min-w-0 flex-1">
            <div class="relative flex h-44 items-end border-y">
              <div class="pointer-events-none absolute inset-x-0 top-1/2 border-b border-dashed" />
              <button v-for="(day, index) in points" :key="day.date" type="button"
                class="relative flex h-full min-w-0 flex-1 cursor-pointer items-end justify-center rounded-t-sm focus-visible:outline-2 focus-visible:outline-ring"
                :class="{ 'bg-muted': selected === index }" :aria-label="describe(day)" :aria-pressed="selected === index"
                @mouseenter="selected = index" @focus="selected = index" @click="selected = index">
                <span v-for="(key, i) in metrics" :key="key" class="w-[34%] max-w-6 rounded-t-sm"
                  :class="i ? 'bg-emerald-500' : 'bg-blue-500'"
                  :style="{ height: day[key] / peak * 100 + '%', minHeight: day[key] ? '2px' : '0' }" />
              </button>
            </div>
            <div class="mt-2 flex justify-between">
              <span>{{ points[0]?.date.slice(5) }}</span>
              <span v-if="points.length > 2">{{ points[Math.floor(points.length / 2)]?.date.slice(5) }}</span>
              <span v-if="points.length > 1">{{ points[points.length - 1]?.date.slice(5) }}</span>
            </div>
          </div>
        </div>
      </template>
      <div v-else class="flex h-40 items-center justify-center rounded-lg border border-dashed text-sm text-muted-foreground">
        {{ t('admin.analytics.empty') }}
      </div>
    </CardContent>
  </Card>
</template>
