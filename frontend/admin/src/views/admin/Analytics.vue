<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Activity, Eye, RefreshCw, Users } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AnalyticsOverview } from '@/api/types'
import ChinaHeatmap from '@/components/admin/ChinaHeatmap.vue'
import { locationLabel } from '@/utils/visitorGeo'
import AnalyticsTrend from '@/components/admin/AnalyticsTrend.vue'
import AdSenseReport from '@/components/admin/AdSenseReport.vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const { t, locale } = useI18n()
const days = ref<7 | 30>(7)
const overview = ref<AnalyticsOverview>()
const loading = ref(false)
const error = ref(false)
let version = 0
async function load() {
  const request = ++version
  loading.value = true
  error.value = false
  try {
    const response = await adminAPI.getAnalyticsOverview(days.value)
    if (request === version) overview.value = response.data.data
  } catch {
    if (request === version) error.value = true
  } finally {
    if (request === version) loading.value = false
  }
}

watch([days, locale], () => {
  overview.value = undefined
  load()
}, { immediate: true })

const count = (n: number) => n.toLocaleString(locale.value)
const productMetrics = ['product_impressions', 'product_clicks', 'clickRate', 'orders', 'orderRate']
const rate = (n: number, total: number) => total
  ? (n / total).toLocaleString(locale.value, { style: 'percent', maximumFractionDigits: 2 })
  : '—'
const duration = (total: number, views: number) => views
  ? t('admin.analytics.seconds', { seconds: (total / views).toLocaleString(locale.value, { maximumFractionDigits: 1 }) })
  : '—'
const totals = computed(() => {
  const sums = { product_impressions: 0, product_clicks: 0, article_views: 0, read_seconds: 0, ad_requests: 0, ad_visible: 0 }
  for (const point of overview.value?.trend ?? []) {
    for (const key of Object.keys(sums) as (keyof typeof sums)[]) sums[key] += point[key]
  }
  return sums
})
const cards = computed(() => [
  { key: 'todayPv', icon: Eye, value: overview.value?.today.pv },
  { key: 'todayUv', icon: Users, value: overview.value?.today.uv },
  { key: 'online', icon: Activity, value: overview.value?.online },
])
const breakdowns = computed(() => {
  const regions = new Intl.DisplayNames(locale.value, { type: 'region' })
  return (['sources', 'devices', 'countries', 'regions', 'cities'] as const).map(key => {
    const items = overview.value?.[key] ?? []
    const total = items.reduce((sum, item) => sum + item.count, 0)
    const rows = items.map(item => {
      const label = key === 'countries'
        ? (/^[A-Za-z]{2}$/.test(item.key) ? regions.of(item.key.toUpperCase()) : t('admin.analytics.unknown'))
        : key === 'cities' || key === 'regions'
          ? locationLabel(item.key, locale.value)
          : t('admin.analytics.' + item.key)
      return { label, ...item, percent: rate(item.count, total), width: total ? item.count / total * 100 : 0 }
    })
    return { key, rows }
  })
})
</script>

<template>
  <div class="min-w-0 space-y-5 tabular-nums" :aria-busy="loading">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-2xl font-semibold tracking-tight">{{ t('admin.analytics.title') }}</h1>
        <p class="mt-1 text-sm text-muted-foreground">
          {{ t('admin.analytics.subtitle') }} <span v-if="overview">· {{ overview.timezone }}</span>
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <div class="flex gap-1 rounded-lg bg-muted p-1">
          <Button v-for="period in ([7, 30] as const)" :key="period" size="sm" :aria-pressed="period === days"
            :variant="days === period ? 'default' : 'ghost'" @click="days = period">
            {{ t('admin.dashboard.range.last' + period + 'Days') }}
          </Button>
        </div>
        <Button variant="outline" size="sm" :disabled="loading" @click="load">
          <RefreshCw :class="{ 'animate-spin': loading }" />{{ t('admin.common.refresh') }}
        </Button>
      </div>
    </div>
    <p v-if="error" role="alert" class="rounded-lg border border-destructive/40 bg-destructive/10 p-4 text-sm text-destructive">
      {{ t('admin.analytics.error') }}
    </p>
    <p v-if="!overview && loading" role="status" class="py-16 text-center text-sm text-muted-foreground">{{ t('admin.common.loading') }}</p>
    <template v-if="overview">
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <Card v-for="card in cards" :key="card.key" class="min-w-0 p-4 last:col-span-2 sm:p-5 sm:last:col-span-1">
          <div class="flex items-center justify-between gap-1 text-sm text-muted-foreground">
            {{ t('admin.analytics.' + card.key) }}
            <component :is="card.icon" class="size-4 shrink-0" :class="{ 'text-emerald-500': card.key === 'online' }" />
          </div>
          <strong class="mt-2 block break-all text-2xl font-semibold">{{ card.value?.toLocaleString(locale) }}</strong>
        </Card>
      </div>
      <AnalyticsTrend :points="overview.trend" />

      <div class="grid gap-4 lg:grid-cols-2 xl:grid-cols-3">
        <ChinaHeatmap :regions="overview.regions ?? []" class="lg:col-span-2 xl:col-span-1" />
        <Card v-for="group in breakdowns" :key="group.key" class="min-w-0">
          <CardHeader class="flex-row items-center justify-between gap-2 p-4 sm:p-6">
            <CardTitle>{{ t('admin.analytics.' + group.key) }}</CardTitle>
            <span class="text-xs text-muted-foreground">{{ t('admin.analytics.pv') }}</span>
          </CardHeader>
          <CardContent class="max-h-72 space-y-4 overflow-auto px-4 sm:px-6">
            <p v-if="!group.rows.length" class="text-sm text-muted-foreground">{{ t('admin.analytics.empty') }}</p>
            <div v-for="row in group.rows" :key="row.key">
              <div class="mb-2 flex flex-wrap items-center justify-between gap-x-2 text-sm">
                <span>{{ row.label }}</span>
                <span>{{ count(row.count) }} <span class="text-muted-foreground">· {{ row.percent }}</span></span>
              </div>
              <div class="h-1.5 rounded-full bg-muted"><div class="h-full rounded-full bg-blue-500" :style="{ width: row.width + '%' }" /></div>
            </div>
          </CardContent>
        </Card>
      </div>

      <Card class="min-w-0">
        <CardHeader class="p-4 sm:p-6">
          <CardTitle>{{ t('admin.analytics.products') }}</CardTitle>
          <p class="text-xs text-muted-foreground">{{ t('admin.analytics.orderHint') }}</p>
        </CardHeader>
        <CardContent class="space-y-4 px-4 sm:px-6">
          <div class="flex flex-wrap gap-x-6 gap-y-2 text-sm">
            <span>{{ t('admin.analytics.product_impressions') }} <strong>{{ count(totals.product_impressions) }}</strong></span>
            <span>{{ t('admin.analytics.product_clicks') }} <strong>{{ count(totals.product_clicks) }}</strong></span>
            <span>{{ t('admin.analytics.clickRate') }} <strong>{{ rate(totals.product_clicks, totals.product_impressions) }}</strong></span>
          </div>
          <p v-if="!overview.products.length" class="text-sm text-muted-foreground">{{ t('admin.analytics.empty') }}</p>
          <div v-else class="max-h-96 overflow-auto">
            <Table class="max-sm:block">
              <TableHeader class="max-sm:sr-only"><TableRow>
                <TableHead class="min-w-36">{{ t('admin.analytics.product') }}</TableHead>
                <TableHead v-for="key in productMetrics" :key="key" class="whitespace-nowrap text-right">
                  {{ t('admin.analytics.' + key) }}
                </TableHead>
              </TableRow></TableHeader>
              <TableBody class="max-sm:block">
                <TableRow v-for="row in overview.products" :key="row.id" class="max-sm:grid max-sm:grid-cols-3 max-sm:gap-3 max-sm:py-3">
                  <TableCell class="break-words font-medium max-sm:col-span-3 max-sm:p-0">{{ row.title || '#' + row.id }}</TableCell>
                  <TableCell v-for="(value, index) in [count(row.impressions), count(row.clicks), rate(row.clicks, row.impressions), count(row.orders), rate(row.orders, row.clicks)]"
                    :key="productMetrics[index]" class="max-sm:break-all max-sm:p-0 sm:text-right">
                    <span class="block text-xs text-muted-foreground sm:hidden" aria-hidden="true">{{ t('admin.analytics.' + productMetrics[index]) }}</span>
                    {{ value }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <div class="grid gap-4 xl:grid-cols-2">
        <Card class="min-w-0">
          <CardHeader class="p-4 sm:p-6"><CardTitle>{{ t('admin.analytics.articles') }}</CardTitle></CardHeader>
          <CardContent class="space-y-4 px-4 sm:px-6">
            <p v-if="!overview.articles.length" class="text-sm text-muted-foreground">{{ t('admin.analytics.empty') }}</p>
            <template v-else>
              <div class="flex flex-wrap gap-x-5 gap-y-2 text-sm">
                <span>{{ t('admin.analytics.article_views') }} <strong>{{ count(totals.article_views) }}</strong></span>
                <span>{{ t('admin.analytics.average') }} <strong>{{ duration(totals.read_seconds, totals.article_views) }}</strong></span>
              </div>
              <ol class="max-h-72 divide-y overflow-auto">
                <li v-for="(row, index) in overview.articles" :key="row.id" class="flex items-center gap-3 py-3 text-sm">
                  <span class="text-muted-foreground">{{ index + 1 }}</span>
                  <div class="min-w-0 flex-1">
                    <p class="break-words font-medium">{{ row.title || '#' + row.id }}</p>
                    <p class="text-xs text-muted-foreground">{{ t('admin.analytics.average') }} · {{ duration(row.read_seconds, row.views) }}</p>
                  </div>
                  <strong>{{ count(row.views) }}</strong>
                </li>
              </ol>
            </template>
          </CardContent>
        </Card>

        <div class="min-w-0 space-y-4">
          <Card>
            <CardHeader class="p-4 sm:p-6"><CardTitle>{{ t('admin.analytics.ads') }}</CardTitle></CardHeader>
            <CardContent class="space-y-4 px-4 sm:px-6">
              <dl class="grid grid-cols-2 gap-3">
                <div v-for="key in (['ad_requests', 'ad_visible'] as const)" :key="key">
                  <dt class="text-sm text-muted-foreground">{{ t('admin.analytics.' + key) }}</dt>
                  <dd class="mt-1 text-2xl font-semibold">{{ count(totals[key]) }}</dd>
                </div>
              </dl>
              <p class="text-xs leading-relaxed text-muted-foreground">{{ t('admin.analytics.slotHint') }}</p>
            </CardContent>
          </Card>
          <AdSenseReport :report="overview.adsense" :timezone="overview.timezone" @imported="load" />
        </div>
      </div>
    </template>
  </div>
</template>
