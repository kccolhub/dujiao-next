<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { adminAPI } from '@/api/admin'
import type { AdminProduct } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Card, CardContent } from '@/components/ui/card'
import { notifyError, notifySuccess } from '@/utils/notify'

const { t, locale } = useI18n()
interface Credential {
  id: number
  name: string
  accounts: string
  skus: string
  enabled: boolean
  expires_at: string | null
}
const path = '/admin/external-fulfillment'
const credentials = ref<Credential[]>([])
const products = ref<AdminProduct[]>([])
const busy = ref(false)
const editing = ref(false)
const form = ref({ id: 0, name: '', accounts: '', skus: '', enabled: true, expiry: '' })
const issuedToken = ref('')
const skuQuery = ref('')
const selectedSKU = ref('')

const skuOptions = computed(() => products.value.flatMap(product => (product.skus || []).filter(sku => sku.is_active).map(sku => ({
  id: sku.id,
  label: `${product.title?.[locale.value] || product.title?.['zh-CN'] || product.slug} / ${sku.sku_code} (#${sku.id})`,
}))))

async function refresh() {
  try {
    const res = await api.get(path)
    credentials.value = res.data.data || []
  } catch {
    notifyError(t('externalFulfillment.failed'))
  }
}

function open(entry?: Credential) {
  issuedToken.value = ''
  form.value = entry ? {
    id: entry.id,
    name: entry.name,
    accounts: entry.accounts,
    skus: entry.skus,
    enabled: entry.enabled,
    expiry: entry.expires_at ? new Date(entry.expires_at).toLocaleDateString('en-CA') : '',
  } : { id: 0, name: '', accounts: '', skus: '', enabled: true, expiry: '' }
  editing.value = true
  selectedSKU.value = ''
}

async function searchProducts() {
  try {
    const res = await adminAPI.getProducts({ page: 1, page_size: 100, search: skuQuery.value, fulfillment_type: 'auto', is_active: true })
    products.value = (res.data.data || []).filter((product: AdminProduct) => product.fulfillment_type === 'auto' && product.is_active && !product.is_mapped)
  } catch {
    notifyError(t('externalFulfillment.failed'))
  }
}

function appendSKU() {
  if (!selectedSKU.value) return
  form.value.skus = Array.from(new Set([...form.value.skus.split(/[,\s]+/).filter(Boolean), selectedSKU.value])).join(',')
  selectedSKU.value = ''
}

async function save() {
  busy.value = true
  try {
    const payload = {
      name: form.value.name.trim(),
      accounts: form.value.accounts,
      skus: form.value.skus,
      enabled: form.value.enabled,
      expires_at: form.value.expiry ? new Date(`${form.value.expiry}T23:59:59`).toISOString() : null,
    }
    if (form.value.id) {
      await api.put(`${path}/${form.value.id}`, payload)
    } else {
      const res = await api.post(path, payload)
      issuedToken.value = res.data.data.token
    }
    editing.value = false
    notifySuccess(t('externalFulfillment.saved'))
    await refresh()
  } catch {
    notifyError(t('externalFulfillment.failed'))
  } finally {
    busy.value = false
  }
}

async function rotate(credential: Credential) {
  if (!window.confirm(t('externalFulfillment.rotateConfirm'))) return
  busy.value = true
  try {
    const res = await api.post(`${path}/${credential.id}/rotate`)
    issuedToken.value = res.data.data.token
    notifySuccess(t('externalFulfillment.saved'))
    await refresh()
  } catch {
    notifyError(t('externalFulfillment.failed'))
  } finally {
    busy.value = false
  }
}

async function copy() {
  try {
    await navigator.clipboard.writeText(issuedToken.value)
    notifySuccess(t('externalFulfillment.copied'))
  } catch {
    notifyError(t('externalFulfillment.failed'))
  }
}
onMounted(refresh)
</script>

<template>
  <div class="space-y-4">
    <div class="flex items-center justify-between gap-3">
      <h2 class="text-2xl font-bold tracking-tight">{{ t('externalFulfillment.title') }}</h2>
      <Button @click="open()">{{ t('externalFulfillment.create') }}</Button>
    </div>
    <Card v-if="issuedToken">
      <CardContent class="p-4 space-y-3">
        <Label>{{ t('externalFulfillment.token') }}</Label>
        <p class="text-sm text-muted-foreground">{{ t('externalFulfillment.tokenHint') }}</p>
        <Textarea :model-value="issuedToken" readonly class="font-mono" />
        <div class="flex gap-2">
          <Button @click="copy">{{ t('externalFulfillment.copy') }}</Button>
          <Button variant="outline" @click="issuedToken = ''">{{ t('externalFulfillment.close') }}</Button>
        </div>
      </CardContent>
    </Card>
    <Card v-if="editing">
      <CardContent class="p-4">
        <form class="space-y-3" @submit.prevent="save">
          <div class="space-y-1"><Label>{{ t('externalFulfillment.name') }}</Label><Input v-model="form.name" required maxlength="128" /></div>
          <div class="space-y-1"><Label>{{ t('externalFulfillment.accounts') }}</Label><Textarea v-model="form.accounts" required placeholder="2207960036711" /></div>
          <div class="space-y-1">
            <Label>{{ t('externalFulfillment.skus') }}</Label>
            <Textarea v-model="form.skus" required placeholder="123,456" />
            <div class="flex flex-wrap gap-2">
              <Input v-model="skuQuery" :placeholder="t('externalFulfillment.search')" class="max-w-xs" @keydown.enter.prevent="searchProducts" />
              <Button type="button" variant="outline" @click="searchProducts">{{ t('externalFulfillment.search') }}</Button>
            </div>
            <div v-if="skuOptions.length" class="flex flex-wrap gap-2">
              <select v-model="selectedSKU" class="max-w-full rounded-md border bg-background px-3 py-2 text-sm">
                <option value="">{{ t('externalFulfillment.selectSKU') }}</option>
                <option v-for="sku in skuOptions" :key="sku.id" :value="String(sku.id)">{{ sku.label }}</option>
              </select>
              <Button type="button" variant="outline" @click="appendSKU">{{ t('externalFulfillment.addSKU') }}</Button>
            </div>
          </div>
          <div class="space-y-1"><Label>{{ t('externalFulfillment.expiry') }}</Label><Input v-model="form.expiry" type="date" class="max-w-xs" /></div>
          <label class="flex gap-2 items-center text-sm"><input v-model="form.enabled" type="checkbox" />{{ t('externalFulfillment.enabled') }}</label>
          <div class="flex gap-2"><Button type="submit" :disabled="busy">{{ t('externalFulfillment.save') }}</Button><Button type="button" variant="outline" @click="editing = false">{{ t('externalFulfillment.close') }}</Button></div>
        </form>
      </CardContent>
    </Card>
    <Card>
      <CardContent class="overflow-x-auto p-0">
        <table class="w-full text-sm text-left">
          <thead class="border-b"><tr><th class="p-3">{{ t('externalFulfillment.name') }}</th><th class="p-3">{{ t('externalFulfillment.accounts') }}</th><th class="p-3">{{ t('externalFulfillment.skus') }}</th><th class="p-3">{{ t('externalFulfillment.expiry') }}</th><th class="p-3">{{ t('externalFulfillment.status') }}</th><th class="p-3">{{ t('externalFulfillment.actions') }}</th></tr></thead>
          <tbody>
            <tr v-for="entry in credentials" :key="entry.id" class="border-b">
              <td class="p-3">{{ entry.name }}</td><td class="p-3 break-all">{{ entry.accounts }}</td><td class="p-3 break-all">{{ entry.skus }}</td><td class="p-3">{{ entry.expires_at ? new Date(entry.expires_at).toLocaleString() : '—' }}</td><td class="p-3">{{ t(entry.enabled ? 'externalFulfillment.enabled' : 'externalFulfillment.disabled') }}</td>
              <td class="p-3"><div class="flex gap-2"><Button size="sm" variant="outline" @click="open(entry)">{{ t('externalFulfillment.edit') }}</Button><Button size="sm" variant="outline" :disabled="busy" @click="rotate(entry)">{{ t('externalFulfillment.rotate') }}</Button></div></td>
            </tr>
            <tr v-if="!credentials.length"><td colspan="6" class="p-8 text-center text-muted-foreground">{{ t('externalFulfillment.empty') }}</td></tr>
          </tbody>
        </table>
      </CardContent>
    </Card>
  </div>
</template>
