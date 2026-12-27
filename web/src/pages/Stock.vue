<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Page, type Part, type Place, type StockItem } from '../api'
import Pager from '../components/Pager.vue'
import PartPicker from '../components/PartPicker.vue'
import { named, toSmallest } from '../i18n'
import { can } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const list = ref<Page<StockItem>>()
const places = ref<Place[]>([])
const orgId = ref('')
const q = ref('')
const low = ref(useRoute().query.low === '1')
const page = ref(1)
const form = ref<'receive' | 'issue' | 'minimum'>()
const part = ref<{ id: number; code: string; name: string; name_en: string; unit: string }>()
const f = reactive({ org_id: 0, quantity: undefined as number | undefined, cost: undefined as number | undefined, supplier: '', note: '' })
const { busy, error, run } = useTask()
const currency = computed(() => places.value.find((p) => p.id === f.org_id)?.currency)

const fetchList = async () => {
  list.value = await api.get(`/stock?${new URLSearchParams({ org_id: orgId.value, q: q.value, low: low.value ? '1' : '', page: String(page.value) })}`)
}
const load = () => run(fetchList)
const restart = () => (page.value === 1 ? load() : (page.value = 1))
watch([orgId, low], restart)
watch(page, load)
void run(async () => {
  if (can('stock.manage')) places.value = await api.get('/stock/places')
  await fetchList()
})

function open(kind: NonNullable<typeof form.value>, x?: StockItem) {
  error.value = ''
  form.value = kind
  part.value = x && { id: x.part_id, code: x.code, name: x.name, name_en: x.name_en, unit: x.unit }
  Object.assign(f, { org_id: x?.org_id ?? (Number(orgId.value) || (places.value.length === 1 ? places.value[0]!.id : 0)), quantity: kind === 'minimum' ? x?.minimum : undefined, cost: undefined, supplier: '', note: '' })
}
const pick = (p: Part) => (part.value = p)
const save = () =>
  run(async () => {
    const base = { org_id: f.org_id, part_id: part.value!.id }
    if (form.value === 'minimum') await api.put('/stock/minimum', { ...base, minimum: f.quantity })
    else if (form.value === 'issue') await api.post('/stock/issue', { ...base, quantity: f.quantity, note: f.note })
    else await api.post('/stock/receive', { ...base, quantity: f.quantity, unit_cost: typeof f.cost === 'number' && currency.value ? toSmallest(f.cost, currency.value) : null, supplier: f.supplier, note: f.note })
    form.value = undefined
    await fetchList()
  })
const titles = { receive: 'stock.receive', issue: 'stock.issue', minimum: 'stock.setMinimum' }
</script>

<template>
  <div class="head">
    <h1>{{ t('menu.stock') }}</h1>
    <span v-if="places.length" class="row"><button @click="open('issue')">{{ t('stock.issue') }}</button><button class="main" @click="open('receive')">{{ t('stock.receive') }}</button></span>
  </div>
  <div v-if="can('stock.manage') && list && !places.length" class="note" style="margin-bottom: 16px">{{ t('stock.noPlace') }}</div>
  <form class="fields" style="margin-bottom: 16px" @submit.prevent="restart">
    <label v-if="places.length > 1">{{ t('field.place') }}<select v-model="orgId"><option value="">{{ t('stock.allPlaces') }}</option><option v-for="p in places" :key="p.id" :value="String(p.id)">{{ named(p) }}</option></select></label>
    <label class="find">{{ t('stock.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
    <label class="check" style="align-self: end"><input v-model="low" type="checkbox" />{{ t('stock.low') }}</label>
  </form>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div :class="{ split: form }">
    <div v-if="list" style="min-width: 0">
      <div class="table">
        <table>
          <thead><tr><th>{{ t('field.part_code') }}</th><th>{{ t('field.name') }}</th><th class="n">{{ t('field.quantity') }}</th><th class="n">{{ t('field.minimum') }}</th><th>{{ t('field.place') }}</th><th v-if="can('stock.manage')"></th></tr></thead>
          <tbody>
            <tr v-for="x in list.items" :key="x.part_id + '-' + x.org_id + x.condition">
              <td>{{ x.code }}</td>
              <td>{{ named(x) }}<div v-if="x.kind === 'consumable'" class="hint">{{ t('partKind.consumable') }}</div><div v-if="x.condition === 'refurb'" class="hint">{{ t('condition.refurb') }}</div></td>
              <td class="n"><span v-if="x.low" class="tag bad">{{ t('stock.lowTag') }}</span> <strong>{{ x.quantity }}</strong> {{ x.unit }}</td>
              <td class="n">{{ x.condition === 'new' ? x.minimum : '' }}</td>
              <td>{{ x.org_name }}</td>
              <td v-if="can('stock.manage')"><span v-if="x.condition === 'new'" class="row" style="flex-wrap: nowrap"><button class="link" @click="open('receive', x)">{{ t('stock.receive') }}</button><button class="link" @click="open('minimum', x)">{{ t('stock.setMinimum') }}</button></span></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
      </div>
      <Pager v-model="page" :total="list.total" />
    </div>
    <form v-if="form" class="card stack" @submit.prevent="save">
      <h2 style="margin: 0">{{ t(titles[form]) }}</h2>
      <p v-if="part" style="margin: 0"><strong>{{ part.code }}</strong> {{ named(part) }} <button v-if="form !== 'minimum'" type="button" class="link" @click="part = undefined">{{ t('edit') }}</button></p>
      <PartPicker v-else :key="form" :kind="form === 'issue' ? 'consumable' : ''" @pick="pick" />
      <label>{{ t('field.place') }}<select v-model="f.org_id" required :disabled="form === 'minimum'"><option :value="0" disabled>{{ t('choose') }}</option><option v-for="p in places" :key="p.id" :value="p.id">{{ named(p) }}</option></select></label>
      <label>{{ t(form === 'minimum' ? 'field.minimum' : 'field.quantity') }}<template v-if="part"> ({{ part.unit }})</template><input v-model.number="f.quantity" type="number" :min="form === 'minimum' ? 0 : 1" max="1000000" step="1" required /></label>
      <template v-if="form === 'receive'">
        <label v-if="currency">{{ t('field.unit_cost') }} ({{ currency }}, {{ t('optional') }})<input v-model.number="f.cost" type="number" min="0" step="any" /></label>
        <label>{{ t('field.supplier') }} ({{ t('optional') }})<input v-model="f.supplier" /></label>
        <label>{{ t('field.note') }} ({{ t('optional') }})<input v-model="f.note" /></label>
      </template>
      <label v-if="form === 'issue'">{{ t('stock.issueNote') }}<input v-model="f.note" required /></label>
      <span class="row"><button class="main" :disabled="busy || !part || !f.org_id">{{ t('save') }}</button><button type="button" @click="form = undefined">{{ t('cancel') }}</button></span>
    </form>
  </div>
</template>

<style scoped>
.n { text-align: right; white-space: nowrap; }
@media (max-width: 800px) { .table table { min-width: 620px; } }
@media (min-width: 900px) { .find { grid-column: span 2; } }
</style>
