<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDebounceFn } from '@vueuse/core'
import { Inbox, RefreshCw, Search } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import { formatDate } from '@/utils/format'
import ListPagination from '@/components/ListPagination.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

interface GiftRecord {
  id: number
  kind: 'sent' | 'received'
  sender: string
  recipient: string
  amount: string
  currency: string
  quantity: string
  order_number: string
  pin_masked: string
  mail_from: string
  mail_to: string
  message_id: string
  sent_at: string | null
  created_at: string
}

const { t } = useI18n()
const label = (key: string) => t('admin.appleGiftRecords.' + key)
const rows = ref<GiftRecord[]>([])
const active = ref<GiftRecord | null>(null)
const kind = ref('all')
const search = ref('')
const busy = ref(true)
const failed = ref(false)
const paging = ref({ page: 1, page_size: 20, total: 0, total_page: 1 })
let sequence = 0
async function load(page = 1) {
  const current = ++sequence
  busy.value = true
  failed.value = false
  try {
    const { data } = await adminAPI.getAppleGiftRecords({
      page, page_size: paging.value.page_size,
      kind: kind.value === 'all' ? undefined : kind.value,
      q: search.value.trim() || undefined,
    })
    if (current !== sequence) return
    rows.value = data.data || []
    paging.value = data.pagination || paging.value
  } catch {
    if (current !== sequence) return
    failed.value = true
    rows.value = []
  } finally {
    if (current === sequence) busy.value = false
  }
}
const searchLater = useDebounceFn(() => load(), 300)
watch(search, () => searchLater())
watch(kind, () => load())
onMounted(() => load())
const details = computed(() => {
  const r = active.value
  if (!r) return []
  const fields: Array<[string, string]> = [
    ['messageId', r.message_id], ['date', r.sent_at ? formatDate(r.sent_at) : ''],
    ['logged', formatDate(r.created_at)], ['from', r.mail_from], ['to', r.mail_to],
    ['sender', r.sender], ['recipient', r.recipient],
    ['amount', r.currency + ' ' + r.amount],
  ]
  if (r.kind === 'received') fields.push(['pin', r.pin_masked])
  else fields.push(['qty', r.quantity], ['order', r.order_number])
  return fields
})
</script>

<template>
  <div class="space-y-5">
    <div class="flex items-start justify-between gap-3">
      <div>
        <h1 class="text-xl font-semibold tracking-tight">{{ label('title') }}</h1>
        <p class="mt-1 text-sm text-muted-foreground">{{ label('note') }}</p>
      </div>
      <Button variant="outline" :disabled="busy" @click="load(paging.page)">
        <RefreshCw class="size-4" :class="{ 'animate-spin': busy }" />{{ label('refresh') }}
      </Button>
    </div>
    <div class="overflow-hidden rounded-xl border border-border bg-card shadow-sm">
      <div class="flex flex-wrap items-center justify-between gap-3 p-4">
        <div class="flex rounded-lg bg-muted p-1">
          <button v-for="option in ['all', 'sent', 'received']" :key="option"
            class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
            :class="option === kind ? 'bg-background shadow-sm' : 'text-muted-foreground hover:text-foreground'"
            :aria-pressed="kind === option" @click="kind = option">{{ label(option) }}</button>
        </div>
        <div class="relative w-full sm:w-96">
          <Search class="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input v-model="search" type="search" class="pl-9" :placeholder="label('search')" :aria-label="label('search')" />
        </div>
      </div>
      <Table class="min-w-[960px]" :aria-busy="busy">
        <TableHeader class="border-y bg-muted/40">
          <TableRow>
            <TableHead v-for="field in ['date','type','sender','recipient','amount','qty','order','pin','details']"
              :key="field" class="whitespace-nowrap px-4 text-xs">{{ label(field) }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="r in rows" :key="r.id">
            <TableCell class="whitespace-nowrap px-4 py-4 text-xs tabular-nums">{{ r.sent_at ? formatDate(r.sent_at) : '—' }}</TableCell>
            <TableCell class="px-4">
              <span class="inline-flex whitespace-nowrap rounded-md px-2 py-1 text-xs font-medium"
                :class="r.kind === 'received' ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400' : 'bg-blue-500/10 text-blue-700 dark:text-blue-400'">{{ label(r.kind) }}</span>
            </TableCell>
            <TableCell v-for="field in (['sender','recipient'] as const)" :key="field" class="max-w-52 truncate px-4" :title="r[field]">{{ r[field] || '—' }}</TableCell>
            <TableCell class="whitespace-nowrap px-4 font-medium tabular-nums">{{ r.currency }} {{ r.amount }}</TableCell>
            <TableCell class="px-4 tabular-nums">{{ r.quantity || '—' }}</TableCell>
            <TableCell class="px-4 font-mono text-xs">{{ r.order_number || '—' }}</TableCell>
            <TableCell class="px-4 font-mono text-xs">{{ r.pin_masked || '—' }}</TableCell>
            <TableCell><Button variant="link" size="sm" @click="active = r">{{ label('details') }}</Button></TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <div v-if="!rows.length" class="flex flex-col items-center gap-3 py-16 text-sm text-muted-foreground" role="status">
        <RefreshCw v-if="busy" class="size-6 animate-spin" />
        <template v-else>
          <Inbox class="size-8" />
          {{ label(failed ? 'error' : search.trim() || kind !== 'all' ? 'noMatch' : 'empty') }}
        </template>
      </div>
      <ListPagination v-if="!failed && paging.total" :page="paging.page" :total-page="paging.total_page"
        :total="paging.total" :page-size="paging.page_size" :page-size-options="[20, 50, 100]"
        @change-page="load" @change-page-size="size => { paging.page_size = size; load() }" />
    </div>
    <Dialog :open="!!active" @update:open="open => { if (!open) active = null }">
      <DialogContent class="max-h-[90vh] overflow-auto">
        <DialogHeader>
          <DialogTitle>{{ label('details') }}</DialogTitle>
          <DialogDescription>{{ active && label(active.kind) }}</DialogDescription>
        </DialogHeader>
        <dl class="divide-y">
          <div v-for="[key, value] in details" :key="key" class="grid grid-cols-[7rem_1fr] gap-3 py-2.5 text-sm">
            <dt class="text-muted-foreground">{{ label(key) }}</dt>
            <dd class="break-all" :class="{ 'font-mono text-xs': key === 'messageId' || key === 'pin' }">{{ value || label('unknown') }}</dd>
          </div>
        </dl>
      </DialogContent>
    </Dialog>
  </div>
</template>
