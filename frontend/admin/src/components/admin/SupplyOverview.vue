<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatMoney } from '@/utils/format'
import type { ExternalFulfillmentStats } from '@/api/types'

const props = defineProps<{ data: ExternalFulfillmentStats; busy?: boolean; currency?: string }>()
const { t, locale } = useI18n()
const fields = ['paid_amount', 'cost', 'profit'] as const
const money = (amount: string | null) => amount == null ? '—' : formatMoney(amount, props.currency)
const selectedID = ref(0)
const selected = computed(() => props.data.applications.find(app => app.credential_id === selectedID.value))
watch(() => props.data.applications, () => {
  if (!selected.value) selectedID.value = 0
})
const stats = computed(() => {
  const app = selected.value
  if (!app) return props.data
  const days = new Map(app.daily.map(day => [day.date, day]))
  return {
    ...app,
    daily: props.data.daily.map(({ date }) => days.get(date) ?? {
      date, count: 0, paid_amount: '0.00', cost: '0.00', profit: '0.00', missing_count: 0,
    }),
    items: props.data.items.filter(row => row.credential_id === app.credential_id),
  }
})
const peak = computed(() => Math.max(1, ...stats.value.daily.map(day => day.count)))
const index = ref(0)
watch(stats, value => { index.value = value.daily.length - 1 }, { immediate: true })
const active = computed(() => stats.value.daily[index.value])
</script>

<template>
  <Card class="min-w-0 tabular-nums" :aria-busy="busy">
    <CardHeader class="p-4 pb-2 sm:p-6 sm:pb-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <CardTitle class="text-base">{{ t('admin.dashboard.supply.title') }}</CardTitle>
        <label class="flex min-w-0 max-w-full items-center gap-2 text-sm">
          <span class="shrink-0 text-muted-foreground">{{ t('admin.dashboard.supply.api') }}</span>
          <select v-model="selectedID" :disabled="busy"
            class="h-9 min-w-0 max-w-72 truncate rounded-md border border-input bg-background px-3 shadow-sm">
            <option :value="0">{{ t('admin.dashboard.supply.allApis') }}</option>
            <option v-for="app in data.applications" :key="app.credential_id" :value="app.credential_id">
              {{ app.application }} #{{ app.credential_id }}
            </option>
          </select>
        </label>
      </div>
      <p class="text-xs leading-relaxed text-muted-foreground">{{ t('admin.dashboard.supply.hint') }}</p>
    </CardHeader>
    <CardContent class="px-4 sm:px-6">
      <p v-if="busy" role="status" class="py-3 text-sm text-muted-foreground">{{ t('admin.common.loading') }}</p>
      <p v-else-if="!stats.total" class="py-3 text-sm text-muted-foreground">{{ t('admin.dashboard.supply.empty') }}</p>
      <div v-else class="min-w-0 space-y-5">
        <dl class="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <div class="rounded-lg bg-muted/40 p-3">
            <dt class="text-xs text-muted-foreground">{{ t('admin.dashboard.supply.units') }}</dt>
            <dd class="mt-1"><strong class="text-xl">{{ stats.total.toLocaleString(locale) }}</strong></dd>
          </div>
          <div v-for="key in fields" :key="key" class="min-w-0 rounded-lg bg-muted/40 p-3">
            <dt class="text-xs text-muted-foreground">{{ t('admin.dashboard.supply.' + key) }}</dt>
            <dd class="mt-1 break-words text-lg font-semibold" :class="{ 'text-destructive': key === 'profit' && stats.profit?.startsWith('-') }">
              {{ money(stats[key]) }}
            </dd>
          </div>
        </dl>
        <p v-if="stats.missing_count" class="text-xs text-muted-foreground">
          {{ t('admin.dashboard.supply.missing', { count: stats.missing_count }) }}
        </p>
        <div class="min-w-0 rounded-xl border p-4">
          <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
            <span class="font-medium">{{ t('admin.dashboard.supply.daily') }}</span>
            <div v-if="active" class="flex flex-wrap gap-x-4 gap-y-1 text-xs" aria-live="polite">
              <span>{{ active.date }} · {{ active.count.toLocaleString(locale) }}</span>
              <span v-for="key in fields" :key="key">
                <span class="text-muted-foreground">{{ t('admin.dashboard.supply.' + key) }}</span> {{ money(active[key]) }}
              </span>
            </div>
          </div>
          <div class="mt-3 overflow-x-auto">
            <div class="flex h-24 items-end gap-px border-b" role="group" :aria-label="t('admin.dashboard.supply.daily')">
              <button v-for="(day, i) in stats.daily" :key="day.date" type="button"
                class="flex h-full min-w-2 flex-1 items-end justify-center rounded-sm focus-visible:outline-primary"
                :aria-label="day.date + ' · ' + day.count" :aria-pressed="index === i"
                @mouseenter="index = i" @focus="index = i" @click="index = i">
                <span class="w-4/5 max-w-20 rounded-t-sm" :class="i === index ? 'bg-teal-600' : 'bg-teal-400/70'"
                  :style="{ height: day.count ? Math.max(3, day.count * 100 / peak) + '%' : '0' }" />
              </button>
            </div>
          </div>
          <div class="mt-1 flex justify-between text-xs text-muted-foreground">
            <span>{{ stats.daily[0]?.date }}</span>
            <span v-if="stats.daily.length > 1">{{ stats.daily[stats.daily.length - 1]?.date }}</span>
          </div>
        </div>
        <div class="max-h-80 min-w-0 overflow-auto">
          <table class="w-full min-w-[650px] text-left text-sm">
            <thead class="sticky top-0 bg-card text-xs text-muted-foreground">
              <tr>
                <th class="py-2 pr-3 font-medium">{{ t('admin.dashboard.supply.app') }}</th>
                <th class="py-2 pr-3 font-medium">{{ t('admin.dashboard.supply.product') }}</th>
                <th class="whitespace-nowrap py-2 text-right font-medium">{{ t('admin.dashboard.supply.units') }}</th>
                <th v-for="key in fields" :key="key" class="whitespace-nowrap py-2 pl-4 text-right font-medium">
                  {{ t('admin.dashboard.supply.' + key) }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y">
              <tr v-for="row in stats.items" :key="row.credential_id + ':' + row.sku">
                <td class="break-all py-3 pr-3">{{ row.application || '#' + row.credential_id }}</td>
                <td class="break-words py-3 pr-3">
                  {{ row.product_name || row.sku }}
                  <div v-if="row.product_name || row.sku_code" class="break-all font-mono text-xs text-muted-foreground">
                    {{ row.sku_code || row.sku }}
                  </div>
                </td>
                <td class="text-right font-semibold">{{ row.count.toLocaleString(locale) }}</td>
                <td v-for="key in fields" :key="key" class="whitespace-nowrap pl-4 text-right"
                  :class="{ 'text-destructive': key === 'profit' && row.profit?.startsWith('-') }">{{ money(row[key]) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </CardContent>
  </Card>
</template>
