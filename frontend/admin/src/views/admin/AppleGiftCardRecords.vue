<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDebounceFn } from '@vueuse/core'
import { Inbox, RefreshCw, Search } from 'lucide-vue-next'
import { buildMailPreview } from '@/utils/appleMailPreview'
import { adminAPI } from '@/api/admin'
import { RouterLink, useRoute } from 'vue-router'
import type { AdminProduct } from '@/api/types'
import { formatCurrentLocaleSkuSpec } from '@/utils/sku'
import { notifyError, notifySuccess } from '@/utils/notify'
import { useAdminAuthStore } from '@/stores/auth'
import { formatDate, getLocalizedText } from '@/utils/format'
import ListPagination from '@/components/ListPagination.vue'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { Input } from '@/components/ui/input'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

interface Mapping {
  amount: string
  product_id: number
  sku_id: number
  label: string
  enabled: boolean
  valid: boolean
}
interface GiftRecord {
  verified: boolean
  stock_status: string
  stock_id: number
  product_id: number
  sku_id: number
  stock_label: string
  processed_by: number
  processed_at?: string
  id: number
  kind: 'sent' | 'received'
  sender_name?: string
  quoted_recipient?: string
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

const { t, locale } = useI18n()
const stockText = (key: string) => t('admin.appleStock.' + key)
const auth = useAdminAuthStore()
const route = useRoute()
const exactId = ref(Number(route.query.id) || 0)
const mappings = ref<Mapping[]>([])
const bindingDialog = ref(false)
const pending = ref(false)
const strictReview = ref<boolean | null>(null)
const needsReview = (r: GiftRecord) => !r.verified && strictReview.value !== false
const maySetReview = computed(() => auth.hasPermission('PUT:/admin/apple-gift-card-review'))
async function changeReview(strict: boolean) {
  if (pending.value || busy.value || !maySetReview.value || strictReview.value === null || strict === strictReview.value) return
  if (!strict && !window.confirm(stockText('strictConfirm'))) return
  pending.value = true
  try {
    const { data } = await adminAPI.setAppleReview(strict)
    if (data.data?.strict_review !== strict) throw new Error('Missing review setting')
    strictReview.value = strict
    notifySuccess(stockText('reviewSaved'))
  } catch {
    notifyError(stockText('reviewSaveError'))
  } finally {
    await load(paging.value.page)
    pending.value = false
  }
}
const amount = ref('')
const productQuery = ref('')
const productId = ref(0)
const skuId = ref(0)
const choices = ref<AdminProduct[]>([])
const targetProduct = computed(() => choices.value.find(p => p.id === productId.value))
const normalizedAmount = computed(() => {
  const value = amount.value.trim()
  if (!/^(0|[1-9]\d{0,7})(\.\d{1,2})?$/.test(value) || Number(value) <= 0) return ''
  return Number(value).toFixed(2)
})
const mapping = (r: GiftRecord) => mappings.value.find(b => b.amount === r.amount)
const state = (r: GiftRecord) => {
  if (r.kind !== 'received') return 'notice'
  if (r.stock_id) return r.stock_status
  const b = mapping(r)
  if (!b) return 'unbound'
  if (!b.enabled) return 'disabled'
  if (!b.valid) return 'invalid'
  return needsReview(r) ? 'review' : 'pending'
}
const target = (r: GiftRecord) => {
  if (r.kind === 'sent') return ''
  const b = mapping(r)
  if (r.stock_id) return [r.stock_label, 'SKU ID #' + r.sku_id].filter(Boolean).join(' · ')
  return b?.enabled && b.valid ? b.label + ' · SKU ID #' + b.sku_id : ''
}
let productSearch = 0
async function findProducts() {
  const token = ++productSearch
  try {
    const result = await adminAPI.getProducts({ page: 1, page_size: 100, search: productQuery.value.trim(), fulfillment_type: 'auto', is_active: true })
    if (token !== productSearch) return
    choices.value = (result.data.data || []).filter((p: AdminProduct) => p.is_active && !p.is_mapped && p.fulfillment_type === 'auto')
    productId.value = 0
    skuId.value = 0
  } catch { notifyError(label('error')) }
}
function configure(value = '') {
  amount.value = value
  productQuery.value = ''
  productId.value = skuId.value = 0
  bindingDialog.value = true
  void findProducts()
}
async function saveBinding(toggle?: Mapping) {
  const data = toggle ? { amount: toggle.amount, product_id: toggle.product_id, sku_id: toggle.sku_id, enabled: !toggle.enabled }
    : { amount: normalizedAmount.value, product_id: productId.value, sku_id: skuId.value, enabled: true }
  if (!data.amount || !data.product_id || !data.sku_id || pending.value) return
  const previous = mappings.value.find(b => b.amount === data.amount)
  if (previous && previous.sku_id !== data.sku_id && !window.confirm(t('admin.appleStock.rebind', { amount: data.amount, old: previous.sku_id, next: data.sku_id }))) return
  pending.value = true
  try {
    await adminAPI.saveAppleBinding(data)
    await load(paging.value.page)
    amount.value = ''
    notifySuccess(stockText('saved'))
  } catch { notifyError(stockText('saveError')) }
  finally { pending.value = false }
}
async function unbind(b: Mapping) {
  if (pending.value || !window.confirm(t('admin.appleStock.unbindConfirm', { amount: b.amount, sku: b.sku_id }))) return
  pending.value = true
  try {
    await adminAPI.unbindAppleGift(b.amount, b.sku_id)
    await load(paging.value.page)
    notifySuccess(stockText('unboundDone'))
  } catch {
    notifyError(stockText('changed'))
    await load(paging.value.page)
  } finally { pending.value = false }
}
async function restock(r: GiftRecord) {
  const b = mapping(r)
  if (!b?.enabled || !b.valid || pending.value) return
  if (!window.confirm(t('admin.appleStock.' + (needsReview(r) ? 'approve' : 'confirm'), { amount: r.amount, pin: r.pin_masked, target: target(r) }))) return
  pending.value = true
  try {
    const res = await adminAPI.stockAppleGift(r.id, b.sku_id, needsReview(r))
    const status = res.data.data.status
    if (status === 'stocked' || status === 'duplicate') notifySuccess(stockText(status))
    else notifyError(stockText(status))
    await load(paging.value.page)
  } catch { notifyError(stockText('stockError')) }
  finally { pending.value = false }
}

const label = (key: string) => t('admin.appleGiftRecords.' + key)
const rows = ref<GiftRecord[]>([])
const partyFields = ['sender', 'recipient', 'forwardTarget'] as const
function partyValue(r: GiftRecord, field: typeof partyFields[number]) {
  if (field === 'sender') return r.sender || r.sender_name || ''
  if (field === 'recipient') {
    // For an unverified receipt the outer To alone cannot identify the original recipient.
    return r.quoted_recipient || (r.kind === 'sent' || r.verified ? r.recipient : '')
  }
  if (r.kind !== 'received' || r.verified) return ''
  return r.mail_to || r.recipient
}
function partyHint(r: GiftRecord, field: string) {
  if (field === 'sender' && !r.sender && r.sender_name) return label('nonEmail')
  if (field === 'recipient' && r.quoted_recipient) return label('quoted')
  if (field === 'forwardTarget' && !r.quoted_recipient && partyValue(r, field)) return label('mailToOnly')
  return ''
}
const active = ref<GiftRecord | null>(null)
interface MailDetail {
  pin?: string
  preview?: { subject: string; text: string; html?: string; truncated: boolean }
}
const canRead = computed(() => auth.hasPermission('GET:/admin/apple-gift-card-records/:id'))
const mail = ref<MailDetail | null>(null)
const mailError = ref(false)
const showImages = ref(false)
const plainText = ref(false)
const rendered = computed(() => mail.value?.preview?.html ? buildMailPreview(mail.value.preview.html, showImages.value) : null)
let mailRequest = 0
async function openMail(r: GiftRecord | null) {
  const request = ++mailRequest
  mail.value = null
  mailError.value = showImages.value = plainText.value = false
  active.value = r
  if (!r || !canRead.value) return
  try {
    const { data } = await adminAPI.getAppleGiftDetail(r.id)
    if (request === mailRequest) mail.value = data.data
  } catch {
    if (request === mailRequest) mailError.value = true
  }
}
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
    const [{ data }, bindings, review] = await Promise.all([adminAPI.getAppleGiftRecords({
      id: exactId.value || undefined,
      page, page_size: paging.value.page_size,
      kind: kind.value === 'all' ? undefined : kind.value,
      q: search.value.trim() || undefined,
    }), adminAPI.getAppleBindings(),
      auth.hasPermission('GET:/admin/apple-gift-card-review') ? adminAPI.getAppleReview().catch(() => null) : null,
    ])
    if (current !== sequence) return
    const strict = review?.data?.data?.strict_review
    strictReview.value = typeof strict === 'boolean' ? strict : null
    mappings.value = (bindings.data.data || []).sort((a: Mapping, b: Mapping) => Number(a.amount) - Number(b.amount))
    rows.value = data.data || []
    paging.value = data.pagination || paging.value
  } catch {
    if (current !== sequence) return
    strictReview.value = null
    failed.value = true
    rows.value = []
  } finally {
    if (current === sequence) busy.value = false
  }
}
const searchLater = useDebounceFn(() => { exactId.value = 0; void load() }, 300)
watch(search, () => searchLater())
watch(kind, () => { exactId.value = 0; void load() })
onMounted(() => load())
const details = computed(() => {
  const r = active.value
  if (!r) return []
  const fields: Array<[string, string]> = [
    ['messageId', r.message_id], ['date', r.sent_at ? formatDate(r.sent_at) : ''],
    ['logged', formatDate(r.created_at)], ['from', r.mail_from], ['to', r.mail_to],
    ['sender', partyValue(r, 'sender')], ['recipient', partyValue(r, 'recipient')],
    ['amount', r.currency + ' ' + r.amount],
  ]
  if (r.kind === 'received') {
    fields.push(['pin', mail.value?.pin || r.pin_masked], ['verification', stockText(r.verified ? 'verified' : 'unverified')],
      ['stock', stockText(state(r))], ['target', target(r)], ['stockId', r.stock_id ? '#' + r.stock_id : ''],
      ['stockTime', r.processed_at ? formatDate(r.processed_at) : ''])
  }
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
      <div class="flex flex-wrap gap-2">
      <Button v-if="auth.hasPermission('PUT:/admin/apple-gift-card-bindings')" @click="configure()">{{ stockText('configure') }}</Button>
      <Button variant="outline" :disabled="busy" @click="load(paging.page)">
        <RefreshCw class="size-4" :class="{ 'animate-spin': busy }" />{{ label('refresh') }}
      </Button>
      </div>
    </div>
    <p v-if="strictReview === false" role="status" class="rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-2 text-sm text-amber-800 dark:text-amber-300">{{ stockText('strictOff') }}</p>
    <Button v-if="exactId" variant="outline" @click="exactId = 0; load()">#{{ exactId }} · {{ label('all') }}</Button>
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
            <TableHead v-for="field in ['date','type',...partyFields,'amount','qty','order','pin','stock','target','details']"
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
            <TableCell v-for="field in partyFields" :key="field" class="px-4">
              <div class="w-max max-w-56 whitespace-normal leading-5 [overflow-wrap:anywhere]">
                <template v-for="(part, i) in (partyValue(r, field) || '—').split(/(?=@)/)" :key="i"><wbr v-if="i">{{ part }}</template>
              </div>
              <span v-if="partyHint(r, field)" class="mt-1 inline-block whitespace-nowrap rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">{{ partyHint(r, field) }}</span>
            </TableCell>
            <TableCell class="whitespace-nowrap px-4 font-medium tabular-nums">{{ r.currency }} {{ r.amount }}</TableCell>
            <TableCell class="px-4 tabular-nums">{{ r.quantity || '—' }}</TableCell>
            <TableCell class="px-4 font-mono text-xs">{{ r.order_number || '—' }}</TableCell>
            <TableCell class="px-4 font-mono text-xs">{{ r.pin_masked || '—' }}</TableCell>
            <TableCell class="whitespace-nowrap px-4 text-xs">
              <span class="rounded-md px-2 py-1" :class="r.stock_id ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400' : 'bg-muted'">{{ stockText(state(r)) }}</span>
              <div v-if="r.kind === 'received'" class="mt-2">
                <RouterLink v-if="r.stock_id" class="text-primary hover:underline" :to="{ path: '/card-secrets', query: { id: r.stock_id, product_id: r.product_id, sku_id: r.sku_id } }">{{ label('stockId') }} #{{ r.stock_id }} ↗</RouterLink>
                <button v-else-if="['pending','review'].includes(state(r)) && auth.hasPermission('POST:/admin/apple-gift-card-records/:id/stock')" class="font-medium text-primary hover:underline" :disabled="pending" @click="restock(r)">{{ stockText(needsReview(r) ? 'reviewAction' : 'restock') }}</button>
                <button v-else-if="auth.hasPermission('PUT:/admin/apple-gift-card-bindings')" class="text-primary hover:underline" @click="configure(r.amount)">{{ stockText('bind') }}</button>
              </div>
            </TableCell>
            <TableCell class="min-w-48 px-4 text-xs">{{ target(r) || '—' }}</TableCell>
            <TableCell><Button variant="link" size="sm" @click="openMail(r)">{{ label('details') }}</Button></TableCell>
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
    <Dialog v-model:open="bindingDialog">
      <DialogContent class="max-h-[88vh] overflow-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ stockText('configure') }}</DialogTitle>
          <DialogDescription>{{ stockText('hint') }}</DialogDescription>
        </DialogHeader>
        <div v-if="maySetReview" class="flex items-center gap-4 rounded-lg border p-4">
          <div class="flex-1 space-y-1">
            <label for="apple-strict-review" class="text-sm font-medium">{{ stockText('strict') }}</label>
            <p id="apple-review-hint" class="text-xs leading-5" :class="strictReview === false ? 'text-amber-700 dark:text-amber-300' : 'text-muted-foreground'">
              {{ stockText(strictReview === null ? 'reviewLoadError' : strictReview ? 'strictOn' : 'strictOff') }}
            </p>
          </div>
          <Switch id="apple-strict-review" :aria-label="stockText('strict')" aria-describedby="apple-review-hint"
            :model-value="strictReview !== false" :disabled="pending || busy || strictReview === null" @update:model-value="changeReview" />
        </div>
        <div class="space-y-3 rounded-lg border p-4">
          <div class="flex flex-wrap items-end gap-2">
            <label class="w-32 text-xs">{{ label('amount') }} (USD)<Input v-model="amount" inputmode="decimal" placeholder="25.00" class="mt-1" /></label>
            <label class="flex-1 text-xs">{{ stockText('product') }}<Input v-model="productQuery" class="mt-1" @keyup.enter="findProducts" /></label>
            <Button variant="outline" @click="findProducts">{{ t('admin.common.search') }}</Button>
          </div>
          <select v-model.number="productId" :aria-label="stockText('product')" class="h-10 w-full rounded-md border bg-background px-3 text-sm" @change="skuId = 0">
            <option :value="0">{{ stockText('product') }}</option>
            <option v-for="p in choices" :key="p.id" :value="p.id">#{{ p.id }} · {{ getLocalizedText(p.title) || p.slug }}</option>
          </select>
          <select v-model.number="skuId" :disabled="!targetProduct" :aria-label="label('target')" class="h-10 w-full rounded-md border bg-background px-3 text-sm">
            <option :value="0">{{ label('target') }}</option>
            <option v-for="s in targetProduct?.skus?.filter(x => x.is_active)" :key="s.id" :value="s.id">{{ s.sku_code }} · {{ formatCurrentLocaleSkuSpec(s.spec_values, locale) }} · SKU ID #{{ s.id }}</option>
          </select>
          <Button :disabled="pending || !normalizedAmount || !skuId || !productId" @click="saveBinding()">{{ stockText('save') }}</Button>
        </div>
        <div class="divide-y">
          <div v-for="b in mappings" :key="b.amount" class="flex flex-wrap items-center gap-2 py-3 text-sm">
            <strong class="whitespace-nowrap tabular-nums">USD {{ b.amount }}</strong>
            <div class="min-w-0 flex-1 break-words">{{ b.label }}<p class="text-xs text-muted-foreground">SKU ID #{{ b.sku_id }} · {{ stockText(!b.valid ? 'invalid' : b.enabled ? 'enabled' : 'disabled') }}</p></div>
            <Button variant="outline" size="sm" @click="amount = b.amount">{{ stockText('edit') }}</Button>
            <Button variant="outline" size="sm" :disabled="pending || (!b.enabled && !b.valid)" @click="saveBinding(b)">{{ stockText(b.enabled ? 'disable' : 'enable') }}</Button>
            <Button v-if="auth.hasPermission('DELETE:/admin/apple-gift-card-bindings/:amount/:sku')" variant="ghost" class="text-destructive" size="sm" :disabled="pending" @click="unbind(b)">{{ stockText('unbind') }}</Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
    <Dialog :open="!!active" @update:open="open => { if (!open) openMail(null) }">
      <DialogContent class="max-h-[90vh] overflow-auto" :class="canRead ? 'sm:max-w-5xl' : ''">
        <DialogHeader>
          <DialogTitle>{{ label('details') }}</DialogTitle>
          <DialogDescription class="break-words pr-5">{{ mail?.preview?.subject || (active && label(active.kind)) }}</DialogDescription>
        </DialogHeader>
        <div class="grid min-w-0 gap-5" :class="canRead ? 'lg:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]' : ''">
          <dl class="min-w-0 divide-y">
            <div v-for="[key, value] in details" :key="key" class="grid grid-cols-[7rem_1fr] gap-3 py-2.5 text-sm">
              <dt class="text-muted-foreground">{{ label(key) }}</dt>
              <dd class="break-all" :class="{ 'font-mono text-xs': key === 'messageId', 'font-mono font-semibold select-all': key === 'pin' }">
                {{ value || label('unknown') }}
                <span v-if="active && partyHint(active, key)" class="ml-1 inline-block whitespace-nowrap rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">{{ partyHint(active, key) }}</span>
              </dd>
            </div>
          </dl>
          <section v-if="canRead" class="min-w-0 space-y-3">
            <div class="flex flex-wrap items-center gap-2">
              <h3 class="mr-auto text-sm font-semibold">{{ label('body') }}</h3>
              <Button v-if="rendered" size="sm" variant="outline" @click="plainText = !plainText">{{ label(plainText ? 'formatted' : 'plainText') }}</Button>
              <Button v-if="rendered?.remote && !plainText" size="sm" variant="outline" @click="showImages = !showImages">{{ label(showImages ? 'hideImages' : 'images') }}</Button>
            </div>
            <div v-if="mailError" class="text-sm text-destructive">{{ label('error') }} <Button variant="link" @click="openMail(active)">{{ label('refresh') }}</Button></div>
            <p v-else-if="!mail" role="status" class="text-sm text-muted-foreground">{{ label('loadingMail') }}</p>
            <p v-else-if="!mail.preview" class="rounded-lg border border-dashed p-5 text-sm text-muted-foreground">{{ label('missingBody') }}</p>
            <template v-else>
              <p v-if="rendered?.remote && !plainText && !showImages" class="text-xs text-muted-foreground">{{ label('imageWarning') }}</p>
              <p v-if="mail.preview.truncated" class="text-xs text-muted-foreground">{{ label('truncated') }}</p>
              <iframe v-if="rendered && !plainText" :title="label('body')" sandbox="" referrerpolicy="no-referrer" :srcdoc="rendered.html" class="h-[60vh] w-full rounded-lg border bg-white" />
              <pre v-else class="max-h-[60vh] overflow-auto whitespace-pre-wrap break-words rounded-lg border bg-muted/30 p-4 font-sans text-sm leading-relaxed">{{ mail.preview.text }}</pre>
            </template>
          </section>
        </div>
      </DialogContent>
    </Dialog>
  </div>
</template>
