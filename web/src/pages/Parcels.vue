<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Page, type Parcel, type ParcelItem } from '../api'
import Pager from '../components/Pager.vue'
import Status from '../components/Status.vue'
import { dateTime, named } from '../i18n'
import { can, isMaker, product } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const statuses = ['open', 'unclaimed', 'waiting', 'problem', 'received', 'closed', 'forward', 'void']
const kinds = ['missing', 'wrong_product', 'damaged', 'incomplete', 'other']
const query = useRoute().query
const status = ref(String(query.status ?? 'open'))
const q = ref(String(query.q ?? ''))
const page = ref(1)
const list = ref<Page<Parcel>>()
const openId = ref<number>()
const number = ref('')
const note = ref('')
const extra = ref('')
const rows = reactive<Record<number, { problems: string[]; serial: string; note: string; resolution: string }>>({})
const { busy, error, run } = useTask()

const row = computed(() => list.value?.items.find((x) => x.id === openId.value))
const may = (action: string) => !!row.value?.actions.includes(action)
const shown = computed(() => statuses.filter((s) => !isMaker.value || (s !== 'void' && s !== 'forward')))
const fetchList = async () => {
  list.value = await api.get(`/parcels?${new URLSearchParams({ status: status.value, q: q.value, page: String(page.value) })}`)
}
const load = () => run(fetchList)
const restart = () => (page.value === 1 ? load() : (page.value = 1))
watch(status, restart)
watch(page, load)
watch([openId, () => row.value?.version], () => {
  number.value = note.value = extra.value = ''
  for (const i of row.value?.items ?? []) rows[i.id] = { problems: [], serial: '', note: '', resolution: '' }
})
void load()

const act = (action: string, body: object) =>
  run(async () => {
    const x = row.value!
    await api.post(`/parcels/${x.id}/${action}`, isMaker.value ? body : { version: x.version, ...body })
    await fetchList()
  }, fetchList)
const same = (a: string, b: string) => a.trim().toUpperCase() === b.trim().toUpperCase()
const absent = (i: ParcelItem) => rows[i.id]!.problems.some((p) => p === 'missing' || p === 'wrong_product')
const wrongSerial = (i: ParcelItem) => !!i.serial && !absent(i) && !!rows[i.id]!.serial.trim() && !same(rows[i.id]!.serial, i.serial)
const differs = computed(() => !!extra.value.trim() || !!row.value?.items.some((i) => rows[i.id]?.problems.length || (rows[i.id] && wrongSerial(i))))
const checkReady = computed(() =>
  row.value?.items.every((i) => {
    const r = rows[i.id]
    return r && (!i.serial || r.problems.length || r.serial.trim()) && (!r.problems.includes('other') || r.note.trim())
  }),
)
const check = () => act('check', { extra: extra.value, items: row.value!.items.map((i) => ({ id: i.id, problems: rows[i.id]!.problems, serial: rows[i.id]!.serial, note: rows[i.id]!.note })) })
const bad = computed(() => row.value?.items.filter((i) => i.problems?.length) ?? [])
const choices = (i: ParcelItem) => (i.problems!.includes('missing') ? ['wait', 'refuse'] : ['accept', 'refuse'])
const resolve = () => act('resolve', { note: note.value, items: Object.fromEntries(bad.value.map((i) => [i.id, rows[i.id]!.resolution])) })
const upload = (e: Event) =>
  run(async () => {
    const input = e.target as HTMLInputElement
    for (const file of input.files ?? []) {
      const form = new FormData()
      form.append('file', file)
      await api.post(`/parcels/${row.value!.id}/photos`, form)
    }
    input.value = ''
    await fetchList()
  }, fetchList)
</script>

<template>
  <div class="head">
    <h1>{{ t('menu.parcels') }}</h1>
    <RouterLink v-if="can('user.manage')" class="button" to="/stations">{{ t('menu.stations') }}</RouterLink>
  </div>
  <p v-if="isMaker" class="hint">{{ t('parcel.makerHint') }}</p>
  <form class="fields" style="margin-bottom: 16px" @submit.prevent="restart">
    <label>{{ t('field.status') }}<select v-model="status"><option value="">{{ t('all') }}</option><option v-for="s in shown" :key="s" :value="s">{{ t('parcelStatus.' + s) }}</option></select></label>
    <label class="find">{{ t('parcel.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
  </form>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div v-if="list" class="layout" :class="{ split: row }">
    <div style="min-width: 0">
      <div class="table">
        <table>
          <thead><tr><th>{{ t('field.tracking') }}</th><th>{{ t('parcel.number') }}</th><th>{{ t('field.org_id') }}</th><th>{{ t('parcel.arrived') }}</th><th>{{ t('field.status') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in list.items" :key="x.id" :class="{ on: x.id === openId }">
              <td><button class="link" @click="openId = x.id">{{ x.tracking }}</button><div class="hint">{{ x.carrier }}</div></td>
              <td>{{ x.number }}<div v-if="x.status === 'unclaimed' && x.claims.some((c) => c.status === 'pending')" class="hint">{{ t(isMaker ? 'parcel.youClaimed' : 'parcel.claimed') }}</div></td>
              <td>{{ x.org_name }}</td><td>{{ dateTime(x.arrived_at) }}</td><td><Status prefix="parcelStatus" :value="x.status" /></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
      </div>
      <Pager v-model="page" :total="list.total" />
    </div>

    <aside v-if="row" class="card stack">
      <div class="row" style="justify-content: space-between"><h2 style="margin: 0; overflow-wrap: anywhere">{{ row.number ?? row.tracking }}</h2><button @click="openId = undefined">{{ t('close') }}</button></div>
      <div><Status prefix="parcelStatus" :value="row.status" /></div>
      <dl class="one">
        <div><dt>{{ t('field.tracking') }}</dt><dd>{{ row.carrier }} {{ row.tracking }}</dd></div>
        <div><dt>{{ t('field.org_id') }}</dt><dd>{{ row.org_name }}<template v-if="row.station"> · {{ row.station }}</template></dd></div>
        <div v-if="row.forward_to"><dt>{{ t('parcel.forwardTo') }}</dt><dd>{{ row.forward_to }}</dd></div>
        <div v-if="row.extra"><dt>{{ t('parcel.extra') }}</dt><dd>{{ row.extra }}</dd></div>
        <div v-if="row.note"><dt>{{ t('parcel.decision') }}</dt><dd>{{ row.note }}</dd></div>
      </dl>

      <div v-if="row.photos.length" class="photos"><a v-for="id in row.photos" :key="id" :href="'/api/parcel-photos/' + id" target="_blank" rel="noopener"><img :src="'/api/parcel-photos/' + id" :alt="t('parcel.photoAlt') + ' ' + id" loading="lazy" /></a></div>
      <div v-if="may('photo')">
        <label class="button upload">{{ t('scrap.photo') }}<input type="file" accept="image/jpeg,image/png" multiple :disabled="busy" @change="upload" /></label>
        <p class="hint" style="margin: 6px 0 0">{{ t('parcel.photoHint') }}</p>
      </div>

      <section v-for="i in row.items" :key="i.id" class="item">
        <strong>{{ named(product(i.product_id)) }}</strong>
        <div>{{ i.maker }}</div>
        <div><RouterLink v-if="i.return_number" :to="{ path: '/returns', query: { q: i.return_number } }">{{ i.return_number }}</RouterLink> <RouterLink v-if="i.order_id" :to="'/orders/' + i.order_id">{{ i.order_number }}</RouterLink></div>
        <div v-if="i.serial">{{ t('parcel.expected') }} {{ i.serial }}</div>
        <div v-if="i.description" class="hint">{{ i.description }}</div>
        <p v-if="i.blocked && row.status === 'waiting'" class="note" style="margin: 0">{{ t('error.' + i.blocked) }}</p>
        <template v-if="i.problems">
          <div class="row"><span v-if="!i.problems.length" class="tag good">{{ t('parcel.same') }}</span><span v-for="p in i.problems" :key="p" class="tag bad">{{ t('problem.' + p) }}</span></div>
          <div v-if="i.found_serial">{{ t('parcel.found') }} {{ i.found_serial }}</div>
          <div v-if="i.note">{{ i.note }}</div>
          <div v-if="i.resolution"><strong>{{ t('resolve.' + i.resolution) }}</strong></div>
        </template>
        <template v-if="may('check') && rows[i.id]">
          <label>{{ t('parcel.found') }}<input v-model="rows[i.id]!.serial" autocomplete="off" /></label>
          <span v-if="wrongSerial(i)" class="tag bad">{{ t('problem.wrong_serial') }}</span>
          <div><label v-for="k in kinds" :key="k" class="check"><input v-model="rows[i.id]!.problems" type="checkbox" :value="k" />{{ t('problem.' + k) }}</label></div>
          <label>{{ t('field.note') }}<input v-model="rows[i.id]!.note" /></label>
        </template>
        <label v-if="may('resolve') && i.problems?.length && rows[i.id]">{{ t('parcel.decide') }}<select v-model="rows[i.id]!.resolution"><option value="" disabled>{{ t('choose') }}</option><option v-for="c in choices(i)" :key="c" :value="c">{{ t('resolve.' + c) }}</option></select></label>
      </section>

      <template v-if="may('check')">
        <label>{{ t('parcel.extra') }} ({{ t('optional') }})<input v-model="extra" /></label>
        <button class="main" :disabled="busy || !checkReady" @click="check">{{ t(differs ? 'parcel.register' : 'act.receive') }}</button>
      </template>
      <form v-if="may('resolve')" class="stack" @submit.prevent="resolve">
        <label>{{ t('parcel.decision') }}<textarea v-model="note" rows="2" required></textarea></label>
        <button class="main" :disabled="busy || bad.some((i) => !rows[i.id]?.resolution)">{{ t('parcel.finish') }}</button>
      </form>

      <section v-for="c in row.claims" :key="c.id" class="item">
        <strong>{{ t('parcel.claimBy', { m: c.maker }) }}</strong>
        <div><RouterLink :to="{ path: '/returns', query: { q: c.return_number } }">{{ c.return_number }}</RouterLink> · {{ named(product(c.product_id)) }} {{ c.serial }}</div>
        <div v-if="c.description" class="hint">{{ c.description }}</div>
        <div v-if="c.note">{{ c.note }}</div>
        <Status prefix="claimStatus" :value="c.status" />
        <div v-if="c.answer">{{ c.answer }}</div>
        <span v-if="may('link') && c.status === 'pending'" class="row">
          <button class="main" :disabled="busy" @click="act('claims/' + c.id, { accept: true, note })">{{ t('parcel.accept') }}</button>
          <button :disabled="busy || !note.trim()" @click="act('claims/' + c.id, { accept: false, note })">{{ t('scrap.reject') }}</button>
        </span>
      </section>

      <form v-if="may('claim') && !row.claims.some((c) => c.status === 'pending')" class="stack" @submit.prevent="act('claims', { number, note })">
        <label>{{ t('parcel.claimNumber') }}<input v-model="number" required placeholder="RMA-000001" /></label>
        <label>{{ t('field.note') }} ({{ t('optional') }})<input v-model="note" /></label>
        <span class="row"><button class="main" :disabled="busy || !number.trim()">{{ t('parcel.claim') }}</button><RouterLink class="button" :to="{ path: '/returns', query: { tracking: row.tracking, org_id: row.org_id } }">{{ t('parcel.claimNew') }}</RouterLink></span>
      </form>
      <form v-if="may('link')" class="stack" @submit.prevent="act('link', { number })">
        <label>{{ t('parcel.linkNumber') }}<input v-model="number" /></label>
        <button :disabled="busy || !number.trim()">{{ t('parcel.link') }}</button>
      </form>
      <div v-if="may('void')" class="stack">
        <label>{{ t(may('link') ? 'parcel.rejectNote' : 'parcel.voidNote') }}<input v-model="note" /></label>
        <span class="row">
          <button v-if="may('reprint')" :disabled="busy || !row.printed" @click="act('reprint', {})">{{ t('parcel.reprint') }}</button>
          <button :disabled="busy || !note.trim()" @click="act('void', { note })">{{ t('parcel.void') }}</button>
        </span>
        <p v-if="may('reprint') && !row.printed" class="hint" style="margin: 0">{{ t('parcel.reprintHint') }}</p>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.item { display: grid; gap: 8px; padding-top: 14px; border-top: 1px solid var(--line); }
.item .tag { justify-self: start; }
.photos { display: grid; grid-template-columns: repeat(auto-fill, minmax(110px, 1fr)); gap: 10px; }
img { display: block; width: 100%; aspect-ratio: 4 / 3; object-fit: cover; border-radius: 6px; }
@media (min-width: 1001px) { .layout.split { grid-template-columns: minmax(0, 1fr) 400px; } }
@media (min-width: 900px) { .find { grid-column: span 3; } }
</style>
