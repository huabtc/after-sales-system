<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Page, type ReturnRequest } from '../api'
import Pager from '../components/Pager.vue'
import Status from '../components/Status.vue'
import { dateTime, named } from '../i18n'
import { can, product, session } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const statuses = ['requested', 'approved', 'transit', 'received', 'closed', 'rejected']
const query = useRoute().query
const status = ref(String(query.status ?? ''))
const q = ref(String(query.q ?? ''))
const page = ref(1)
const list = ref<Page<ReturnRequest>>()
const openId = ref<number>()
const centers = ref<{ id: number; name: string; name_en: string }[]>([])
const adding = ref(false)
const blank = () => ({ org_id: 0, product_id: 0, order_number: '', serial: '', reason: 'fault', resolution: 'repair', description: '', tracking: '' })
const f = reactive(blank())
const note = ref('')
const tracking = ref('')
const { busy, error, run } = useTask()

const row = computed(() => list.value?.items.find((x) => x.id === openId.value))
const fetchList = async () => {
  list.value = await api.get(`/returns?${new URLSearchParams({ status: status.value, q: q.value, page: String(page.value) })}`)
}
const load = () => run(fetchList)
const restart = () => (page.value === 1 ? load() : (page.value = 1))
watch(status, restart)
watch(page, load)
watch(openId, () => {
  note.value = ''
  tracking.value = row.value?.tracking ?? ''
})

const startAdding = () =>
  run(async () => {
    centers.value = await api.get('/returns/centers')
    Object.assign(f, blank())
    if (centers.value.length === 1) f.org_id = centers.value[0]!.id
    if (session.catalog.products.length === 1) f.product_id = session.catalog.products[0]!.id
    openId.value = undefined
    adding.value = true
  })
// Coming from a parcel nobody announced: the new return claims it.
void load().then(async () => {
  if (!query.tracking || !can('return.create')) return
  await startAdding()
  Object.assign(f, { tracking: String(query.tracking), org_id: Number(query.org_id) || f.org_id })
})
const submit = () =>
  run(async () => {
    const made = await api.post<{ id: number }>('/returns', f)
    adding.value = false
    status.value = q.value = ''
    page.value = 1
    await fetchList()
    openId.value = made.id
  })
const act = (x: ReturnRequest, action: string) =>
  run(async () => {
    await api.post(`/returns/${x.id}/actions`, { action, version: x.version, note: note.value, tracking: tracking.value })
    note.value = tracking.value = ''
    await fetchList()
  }, fetchList)
const orderQuery = (x: ReturnRequest) => ({ return_id: x.id, return_number: x.number, org_id: x.org_id, product_id: x.product_id, serial: x.serial, tracking: x.tracking, fault: x.description })
</script>

<template>
  <div class="head">
    <h1>{{ t('menu.returns') }}</h1>
    <button v-if="can('return.create')" class="main" :disabled="busy" @click="startAdding">{{ t('add') }}</button>
  </div>
  <form class="fields" style="margin-bottom: 16px" @submit.prevent="restart">
    <label>{{ t('field.status') }}<select v-model="status"><option value="">{{ t('all') }}</option><option v-for="s in statuses" :key="s" :value="s">{{ t('status.' + s) }}</option></select></label>
    <label class="find">{{ t('ret.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
  </form>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div :class="{ split: row || adding }">
    <div v-if="list" style="min-width: 0">
      <div class="table">
        <table>
          <thead><tr><th>{{ t('field.number') }}</th><th>{{ t('field.product_id') }}</th><th>{{ t('field.org_id') }}</th><th>{{ t('field.reason') }}</th><th>{{ t('field.resolution') }}</th><th>{{ t('field.status') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in list.items" :key="x.id" :class="{ on: x.id === openId }">
              <td><button class="link" @click="(adding = false), (openId = x.id)">{{ x.number }}</button><div v-if="x.by_maker" class="hint">{{ t('ret.byMaker') }}</div></td>
              <td>{{ named(product(x.product_id)) }}<div class="hint">{{ x.serial }}</div></td>
              <td>{{ x.org_name }}</td><td>{{ t('reason.' + x.reason) }}</td><td>{{ t('resolution.' + x.resolution) }}</td><td><Status :value="x.status" /></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
      </div>
      <Pager v-model="page" :total="list.total" />
    </div>

    <form v-if="adding" class="card stack" @submit.prevent="submit">
      <h2 style="margin: 0">{{ t('add') }}</h2>
      <label>{{ t('field.product_id') }}<select v-model.number="f.product_id" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="p in session.catalog.products.filter((x) => x.active)" :key="p.id" :value="p.id">{{ named(p) }}</option></select></label>
      <label>{{ t('field.org_id') }}<select v-model.number="f.org_id" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="c in centers" :key="c.id" :value="c.id">{{ named(c) }}</option></select></label>
      <label>{{ t('field.serial') }} ({{ t('optional') }})<input v-model="f.serial" /></label>
      <label>{{ t('field.reason') }}<select v-model="f.reason"><option v-for="r in ['fault', 'quality', 'transit_damage', 'unwanted']" :key="r" :value="r">{{ t('reason.' + r) }}</option></select></label>
      <label>{{ t('field.resolution') }}<select v-model="f.resolution"><option v-for="r in ['repair', 'replace', 'to_maker']" :key="r" :value="r">{{ t('resolution.' + r) }}</option></select></label>
      <label>{{ t('field.tracking') }} ({{ t('optional') }})<input v-model="f.tracking" :placeholder="t('ret.trackingHint')" /></label>
      <label>{{ t('field.order_number') }}<input v-model="f.order_number" :placeholder="t('ret.orderHint')" /></label>
      <label>{{ t('field.description') }} ({{ t('optional') }})<textarea v-model="f.description" rows="3"></textarea></label>
      <span class="row"><button class="main" :disabled="busy || !f.org_id || !f.product_id">{{ t('save') }}</button><button type="button" @click="adding = false">{{ t('cancel') }}</button></span>
    </form>

    <aside v-else-if="row" class="card stack">
      <div class="row" style="justify-content: space-between"><h2 style="margin: 0">{{ row.number }}</h2><button @click="openId = undefined">{{ t('close') }}</button></div>
      <dl class="one">
        <div><dt>{{ t('field.product_id') }}</dt><dd>{{ named(product(row.product_id)) }} {{ row.serial }}</dd></div>
        <div><dt>{{ t('field.org_id') }}</dt><dd>{{ row.org_name }}</dd></div>
        <div><dt>{{ t('field.reason') }}</dt><dd>{{ t('reason.' + row.reason) }}</dd></div>
        <div><dt>{{ t('field.resolution') }}</dt><dd>{{ t('resolution.' + row.resolution) }}</dd></div>
        <div v-if="row.description"><dt>{{ t('field.description') }}</dt><dd>{{ row.description }}</dd></div>
        <div v-if="row.tracking"><dt>{{ t('field.tracking') }}</dt><dd>{{ row.tracking }}</dd></div>
        <div v-if="row.order_id"><dt>{{ t('field.order_number') }}</dt><dd><RouterLink :to="'/orders/' + row.order_id">{{ row.order_number }}</RouterLink></dd></div>
        <div v-if="row.decision_note"><dt>{{ t('ret.decision') }}</dt><dd>{{ row.decision_note }}</dd></div>
        <div><dt>{{ t('field.created_at') }}</dt><dd>{{ dateTime(row.created_at) }}</dd></div>
      </dl>
      <label v-if="row.actions.includes('approve')">{{ t('ret.decision') }}<textarea v-model="note" rows="2"></textarea></label>
      <label v-if="row.actions.includes('ship')">{{ t('field.tracking') }}<input v-model="tracking" /></label>
      <span class="row">
        <button v-for="a in row.actions" :key="a" :class="{ main: a !== 'reject' }" :disabled="busy || (a === 'reject' && !note.trim()) || (a === 'ship' && !tracking.trim())" @click="act(row, a)">{{ t('act.' + a) }}</button>
        <RouterLink v-if="can('order.create') && row.resolution === 'repair' && !row.order_id && ['approved', 'transit'].includes(row.status)" class="button" :to="{ path: '/orders/new', query: orderQuery(row) }">{{ t('ret.makeOrder') }}</RouterLink>
      </span>
    </aside>
  </div>
</template>

<style scoped>
@media (min-width: 900px) { .find { grid-column: span 3; } }
</style>
