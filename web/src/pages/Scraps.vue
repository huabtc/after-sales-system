<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Page, type Part, type Place, type Scrap } from '../api'
import Pager from '../components/Pager.vue'
import PartPicker from '../components/PartPicker.vue'
import Status from '../components/Status.vue'
import { dateTime, money, named, toSmallest } from '../i18n'
import { can } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const status = ref(String(useRoute().query.status ?? ''))
const q = ref('')
const page = ref(1)
const list = ref<Page<Scrap>>()
const places = ref<Place[]>([])
const openId = ref<number>()
const adding = ref(false)
const part = ref<Part>()
const f = reactive({ org_id: 0, source: 'stock', condition: 'new', quantity: undefined as number | undefined, order_number: '', reason: '', loss: undefined as number | undefined })
const note = ref('')
const { busy, error, run } = useTask()
const row = computed(() => list.value?.items.find((x) => x.id === openId.value))
const currency = computed(() => places.value.find((p) => p.id === f.org_id)?.currency)

const fetchList = async () => {
  list.value = await api.get(`/scraps?${new URLSearchParams({ status: status.value, q: q.value, page: String(page.value) })}`)
}
const load = () => run(fetchList)
const restart = () => (page.value === 1 ? load() : (page.value = 1))
watch(status, restart)
watch(page, load)
watch(openId, () => (note.value = ''))
void run(async () => {
  places.value = await api.get('/stock/places')
  await fetchList()
})

function start() {
  error.value = ''
  openId.value = part.value = undefined
  Object.assign(f, { org_id: places.value.length === 1 ? places.value[0]!.id : 0, source: 'stock', condition: 'new', quantity: undefined, order_number: '', reason: '', loss: undefined })
  adding.value = true
}
const save = () =>
  run(async () => {
    const stock = f.source === 'stock'
    const made = await api.post<{ id: number }>('/scraps', {
      org_id: f.org_id, source: f.source, part_id: stock ? part.value!.id : 0, condition: stock ? f.condition : '', quantity: stock ? f.quantity : 1,
      order_number: stock ? '' : f.order_number, reason: f.reason, loss: typeof f.loss === 'number' && currency.value ? toSmallest(f.loss, currency.value) : null,
    })
    adding.value = false
    status.value = q.value = ''
    page.value = 1
    await fetchList()
    openId.value = made.id
  })
const act = (path: string, body: object) =>
  run(async () => {
    await api.post(`/scraps/${openId.value}/${path}`, { note: note.value, ...body })
    note.value = ''
    await fetchList()
  }, fetchList)
function upload(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])]
  input.value = ''
  return run(async () => {
    try {
      for (const file of files) {
        const form = new FormData()
        form.append('file', file)
        await api.post(`/scraps/${openId.value}/photos`, form)
      }
    } finally {
      await fetchList()
    }
  })
}
</script>

<template>
  <div class="head"><h1>{{ t('menu.scraps') }}</h1><button v-if="places.length" class="main" @click="start">{{ t('scrap.add') }}</button></div>
  <form class="fields" style="margin-bottom: 16px" @submit.prevent="restart">
    <label>{{ t('field.status') }}<select v-model="status"><option value="">{{ t('all') }}</option><option v-for="s in ['requested', 'approved', 'disposed', 'rejected']" :key="s" :value="s">{{ t('scrapStatus.' + s) }}</option></select></label>
    <label class="find">{{ t('scrap.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
  </form>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div :class="{ split: row || adding }">
    <div v-if="list" style="min-width: 0">
      <div class="table">
        <table>
          <thead><tr><th>{{ t('field.number') }}</th><th>{{ t('field.item') }}</th><th>{{ t('field.source') }}</th><th class="n">{{ t('field.quantity') }}</th><th>{{ t('field.place') }}</th><th>{{ t('field.scrap_reason') }}</th><th>{{ t('field.status') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in list.items" :key="x.id" :class="{ on: x.id === openId }">
              <td><button class="link" @click="(adding = false), (openId = x.id)">{{ x.number }}</button></td><td>{{ x.code ?? named(x) }}<div class="hint">{{ x.code ? named(x) : x.serial }}</div></td>
              <td>{{ t('scrapSource.' + x.source) }}</td><td class="n">{{ x.quantity }}</td><td>{{ x.org_name }}</td><td>{{ x.reason }}</td><td><Status prefix="scrapStatus" :value="x.status" /></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
      </div>
      <Pager v-model="page" :total="list.total" />
    </div>

    <form v-if="adding" class="card stack" @submit.prevent="save">
      <h2 style="margin: 0">{{ t('scrap.add') }}</h2>
      <p class="hint" style="margin: 0">{{ t('scrap.hint') }}</p>
      <label>{{ t('scrap.what') }}<select v-model="f.source"><option value="stock">{{ t('scrapSource.stock') }}</option><option value="product">{{ t('scrapSource.product') }}</option></select></label>
      <label>{{ t('field.place') }}<select v-model="f.org_id" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="p in places" :key="p.id" :value="p.id">{{ named(p) }}</option></select></label>
      <template v-if="f.source === 'stock'">
        <p v-if="part" style="margin: 0"><strong>{{ part.code }}</strong> {{ named(part) }} <button type="button" class="link" @click="part = undefined">{{ t('edit') }}</button></p>
        <PartPicker v-else @pick="part = $event" />
        <label v-if="part?.kind === 'part'">{{ t('field.condition') }}<select v-model="f.condition"><option value="new">{{ t('condition.new') }}</option><option value="refurb">{{ t('condition.refurb') }}</option></select></label>
        <label>{{ t('field.quantity') }}<template v-if="part"> ({{ part.unit }})</template><input v-model.number="f.quantity" type="number" min="1" max="1000000" required /></label>
      </template>
      <label v-else>{{ t('field.order_number') }}<input v-model="f.order_number" required /></label>
      <label>{{ t('field.scrap_reason') }}<textarea v-model="f.reason" rows="2" required></textarea></label>
      <label v-if="currency">{{ t('field.loss') }} ({{ currency }}, {{ t('optional') }})<input v-model.number="f.loss" type="number" min="0" step="any" /></label>
      <span class="row"><button class="main" :disabled="busy || !f.org_id || (f.source === 'stock' && !part)">{{ t('save') }}</button><button type="button" @click="adding = false">{{ t('cancel') }}</button></span>
    </form>

    <aside v-else-if="row" class="card stack">
      <div class="row" style="justify-content: space-between"><h2 style="margin: 0">{{ row.number }}</h2><button @click="openId = undefined">{{ t('close') }}</button></div>
      <div><Status prefix="scrapStatus" :value="row.status" /></div>
      <dl class="one">
        <div><dt>{{ t('field.item') }}</dt><dd>{{ row.code }} {{ named(row) }} {{ row.serial }} × {{ row.quantity }}<template v-if="row.condition === 'refurb'"> · {{ t('condition.refurb') }}</template></dd></div>
        <div><dt>{{ t('field.place') }}</dt><dd>{{ row.org_name }}</dd></div>
        <div v-if="row.order_id"><dt>{{ t('field.order_number') }}</dt><dd><RouterLink :to="'/orders/' + row.order_id">{{ row.order_number }}</RouterLink></dd></div>
        <div><dt>{{ t('field.scrap_reason') }}</dt><dd>{{ row.reason }}</dd></div>
        <div v-if="row.loss !== null"><dt>{{ t('field.loss') }}</dt><dd>{{ money(row.loss, row.currency!) }}</dd></div>
        <div><dt>{{ t('field.user') }}</dt><dd>{{ row.created_by }}, {{ dateTime(row.created_at) }}</dd></div>
        <div v-if="row.reviewer"><dt>{{ t('ret.decision') }}</dt><dd>{{ row.reviewer }} {{ row.review_note }}</dd></div>
        <div v-if="row.disposal"><dt>{{ t('field.disposal') }}</dt><dd>{{ row.disposal }}</dd></div>
      </dl>
      <div v-if="row.photos.length" class="photos"><a v-for="id in row.photos" :key="id" :href="'/api/scrap-photos/' + id" target="_blank" rel="noopener"><img :src="'/api/scrap-photos/' + id" :alt="t('scrap.photoAlt') + ' ' + id" loading="lazy" /></a></div>
      <label v-if="['requested', 'approved'].includes(row.status)" class="button upload">{{ t('scrap.photo') }}<input type="file" accept="image/jpeg,image/png" multiple :disabled="busy" @change="upload" /></label>
      <template v-if="row.status === 'requested'">
        <p v-if="row.mine" class="hint" style="margin: 0">{{ t('scrap.own') }}</p>
        <template v-else-if="can('stock.approve')">
          <label>{{ t('scrap.decision') }}<textarea v-model="note" rows="2"></textarea></label>
          <span class="row"><button class="main" :disabled="busy" @click="act('review', { status: 'approved' })">{{ t('scrap.approve') }}</button><button :disabled="busy || !note.trim()" @click="act('review', { status: 'rejected' })">{{ t('scrap.reject') }}</button></span>
        </template>
      </template>
      <form v-if="row.status === 'approved'" class="stack" @submit.prevent="act('dispose', {})">
        <label>{{ t('scrap.disposeHow') }}<textarea v-model="note" rows="2" required></textarea></label>
        <button class="main" :disabled="busy">{{ t('scrap.dispose') }}</button>
      </form>
    </aside>
  </div>
</template>

<style scoped>
.n { text-align: right; }
.photos { display: grid; grid-template-columns: repeat(auto-fill, minmax(110px, 1fr)); gap: 10px; }
img { display: block; width: 100%; aspect-ratio: 4 / 3; object-fit: cover; border-radius: 6px; }
@media (min-width: 900px) { .find { grid-column: span 3; } }
</style>
