<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Upload } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AnalyticsOverview } from '@/api/types'
import { useAdminAuthStore } from '@/stores/auth'
import { notifySuccess } from '@/utils/notify'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const props = defineProps<{ report: AnalyticsOverview['adsense']; timezone: string }>()
const emit = defineEmits<{ imported: [] }>()
const auth = useAdminAuthStore()
const { t, locale } = useI18n()
const canImport = computed(() => auth.hasPermission('POST:/admin/analytics/adsense/import'))
const showImport = ref(false)
const file = ref<File>()
const currency = ref('')
const submitting = ref(false)
const error = ref('')
const dragging = ref(false)
const code = computed(() => currency.value.trim().toUpperCase())
const daily = computed(() => props.report.daily ?? [])
const money = (value: number, unit: string) =>
  value.toLocaleString(locale.value, { minimumFractionDigits: 2, maximumFractionDigits: 6 }) + ' ' + unit

function toggleImport() {
  showImport.value = !showImport.value
  file.value = undefined
  currency.value = props.report.currency || ''
  error.value = ''
}

function selectFile(files: FileList | null | undefined) {
  dragging.value = false
  if (submitting.value || !files?.length) return
  const first = files[0]
  file.value = files.length === 1 && first?.size && /\.csv$/i.test(first.name) ? first : undefined
  error.value = file.value ? '' : t('admin.analytics.invalidFile')
}

function pickFile(event: Event) {
  const input = event.target as HTMLInputElement
  selectFile(input.files)
  input.value = ''
}

async function upload() {
  if (!file.value || !/^[A-Z]{3}$/.test(code.value) || !canImport.value || submitting.value) return
  error.value = ''
  submitting.value = true
  try {
    const { data } = await adminAPI.importAdSense(file.value, code.value)
    notifySuccess(t('admin.analytics.imported', { count: data.data.imported }))
    toggleImport()
    emit('imported')
  } catch (e) {
    error.value = e instanceof Error ? e.message : t('admin.analytics.importFailed')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <Card class="min-w-0">
    <CardHeader class="flex-row flex-wrap items-center justify-between gap-3 p-4 sm:p-6">
      <CardTitle>{{ t('admin.analytics.official') }}</CardTitle>
      <Button v-if="canImport" variant="outline" size="sm" :disabled="submitting" :aria-expanded="showImport" @click="toggleImport">
        <Upload v-if="!showImport" />
        {{ showImport ? t('admin.common.cancel') : t('admin.analytics.importCsv') }}
      </Button>
    </CardHeader>
    <CardContent class="space-y-4 px-4 sm:px-6">
      <form v-if="canImport && showImport" class="space-y-4 rounded-lg border p-4" @submit.prevent="upload">
        <p class="text-sm text-muted-foreground">{{ t('admin.analytics.importGuide', { timezone }) }}</p>
        <label class="relative flex min-h-20 cursor-pointer items-center justify-center gap-2 rounded-lg border border-dashed p-3 text-sm focus-within:ring-2 focus-within:ring-ring"
          :class="dragging ? 'border-primary bg-accent' : 'bg-muted/40'"
          @dragover.prevent="dragging = true" @dragleave="dragging = false" @drop.prevent="selectFile($event.dataTransfer?.files)">
          <input type="file" accept=".csv,text/csv" class="sr-only" :disabled="submitting" @change="pickFile">
          <Upload class="pointer-events-none size-4 shrink-0" />
          <span class="pointer-events-none break-all">{{ file?.name || t('admin.analytics.chooseFile') }}</span>
        </label>
        <div class="flex flex-wrap items-end justify-between gap-3">
          <label class="space-y-1.5 text-sm">
            <span>{{ t('admin.analytics.currency') }}</span>
            <Input v-model="currency" class="max-w-32 uppercase" required maxlength="3" pattern="[a-zA-Z]{3}" :disabled="submitting" />
          </label>
          <Button type="submit" :disabled="!file || !/^[A-Z]{3}$/.test(code) || submitting">
            {{ submitting ? t('admin.common.submitting') : t('admin.analytics.importCsv') }}
          </Button>
        </div>
        <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      </form>
      <p v-if="!report.connected || !daily.length" class="rounded-lg border border-dashed px-4 py-6 text-sm text-muted-foreground">
        {{ report.connected ? t('admin.analytics.reportEmpty') : t('admin.analytics.notConnected') }}
      </p>
      <template v-else>
        <dl class="grid gap-4 sm:grid-cols-2">
          <div>
            <dt class="text-sm text-muted-foreground">{{ t('admin.analytics.impressions') }}</dt>
            <dd class="mt-1 text-2xl font-semibold">{{ report.impressions.toLocaleString(locale) }}</dd>
          </div>
          <div>
            <dt class="text-sm text-muted-foreground">{{ t('admin.analytics.revenue') }}</dt>
            <dd class="mt-1 break-words text-2xl font-semibold">{{ money(report.revenue, report.currency) }}</dd>
          </div>
        </dl>
        <p class="text-xs text-muted-foreground">{{ t('admin.analytics.coverage', { count: daily.length, date: report.as_of }) }}</p>
        <details>
          <summary class="cursor-pointer text-sm font-medium">{{ t('admin.analytics.daily') }}</summary>
          <Table class="mt-2 tabular-nums">
            <TableHeader><TableRow>
              <TableHead>{{ t('admin.analytics.date') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.analytics.impressions') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.analytics.revenue') }}</TableHead>
            </TableRow></TableHeader>
            <TableBody>
              <TableRow v-for="row in daily" :key="row.date">
                <TableCell class="whitespace-nowrap">{{ row.date }}</TableCell>
                <TableCell class="text-right">{{ row.impressions.toLocaleString(locale) }}</TableCell>
                <TableCell class="text-right">{{ money(row.revenue, row.currency) }}</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </details>
      </template>
    </CardContent>
  </Card>
</template>
