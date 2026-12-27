<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Page, type Part, type Place, type StockCount } from '../api'
import Pager from '../components/Pager.vue'
import PartPicker from '../components/PartPicker.vue'
import Status from '../components/Status.vue'
import { dateTime, named } from '../i18n'
import { can } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const list = ref<Page<StockCount>>()
const places = ref<Place[]>([])
const page = ref(1)
const openId = ref<number>()
const adding = ref(false)
const orgId = ref(0)
const lines = ref<{ part: Part; condition: 'new' | 'refurb'; counted: number | undefined }[]>([])
const note = ref('')
const { busy, error, run } = useTask()
const row = computed(() => list.value?.items.find((c) => c.id === openId.value))

const fetchList = async () => {
  list.value = await api.get('/stock/counts?page=' + page.value)
}
watch(page, () => run(fetchList))
watch(openId, () => (note.value = ''))
void run(async () => {
  places.value = await api.get('/stock/places')
  await fetchList()
})

function start() {
  error.value = ''
  openId.value = undefined
  adding.value = true
  lines.value = []
  orgId.value = places.value.length === 1 ? places.value[0]!.id : 0
}
function add(part: Part) {
  // A part can be added twice, once for new and once for refurbished ones.
  const has = (c: string) => lines.value.some((l) => l.part.id === part.id && l.condition === c)
  if (!has('new')) lines.value.push({ part, condition: 'new', counted: undefined })
  else if (part.kind === 'part' && !has('refurb')) lines.value.push({ part, condition: 'refurb', counted: undefined })
}
const send = () =>
  run(async () => {
    const made = await api.post<{ id: number }>('/stock/counts', { org_id: orgId.value, lines: lines.value.map((l) => ({ part_id: l.part.id, condition: l.condition, counted: l.counted })) })
    adding.value = false
    page.value = 1
    await fetchList()
    openId.value = made.id
  })
const review = (c: StockCount, status: string) =>
  run(async () => {
    await api.post(`/stock/counts/${c.id}/review`, { status, note: note.value })
    await fetchList()
  }, fetchList)
const signed = (n: number) => (n > 0 ? '+' : '') + n
</script>

<template>
  <div class="head"><h1>{{ t('menu.counts') }}</h1><button v-if="places.length" class="main" @click="start">{{ t('stock.newCount') }}</button></div>
  <div v-if="list && !places.length" class="note" style="margin-bottom: 16px">{{ t('stock.noPlace') }}</div>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <form v-if="adding" class="card stack" style="max-width: 760px; margin-bottom: 18px" @submit.prevent="send">
    <h2 style="margin: 0">{{ t('stock.newCount') }}</h2>
    <p class="hint" style="margin: 0">{{ t('stock.countHint') }}</p>
    <label>{{ t('field.place') }}<select v-model="orgId" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="p in places" :key="p.id" :value="p.id">{{ named(p) }}</option></select></label>
    <PartPicker @pick="add" />
    <div v-for="(l, i) in lines" :key="l.part.id + l.condition" class="line">
      <span><strong>{{ l.part.code }}</strong> {{ named(l.part) }}<span v-if="l.part.kind === 'part'" class="hint"> · {{ t('condition.' + l.condition) }}</span></span>
      <label>{{ t('field.counted') }} ({{ l.part.unit }})<input v-model.number="l.counted" type="number" min="0" max="1000000" required /></label>
      <button type="button" class="link" @click="lines.splice(i, 1)">{{ t('stock.remove') }}</button>
    </div>
    <span class="row"><button class="main" :disabled="busy || !lines.length || !orgId">{{ t('stock.send') }}</button><button type="button" @click="adding = false">{{ t('cancel') }}</button></span>
  </form>
  <div v-if="list" :class="{ split: row }">
    <div style="min-width: 0">
      <div class="table">
        <table>
          <thead><tr><th>{{ t('field.number') }}</th><th>{{ t('field.place') }}</th><th>{{ t('field.user') }}</th><th>{{ t('field.at') }}</th><th>{{ t('field.status') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in list.items" :key="c.id" :class="{ on: c.id === openId }">
              <td><button class="link" @click="(adding = false), (openId = c.id)">{{ c.number }}</button></td><td>{{ c.org_name }}</td><td>{{ c.created_by }}</td><td>{{ dateTime(c.created_at) }}</td><td><Status prefix="countStatus" :value="c.status" /></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
      </div>
      <Pager v-model="page" :total="list.total" />
    </div>
    <aside v-if="row" class="card stack">
      <div class="row" style="justify-content: space-between"><h2 style="margin: 0">{{ row.number }}</h2><button @click="openId = undefined">{{ t('close') }}</button></div>
      <table>
        <thead><tr><th>{{ t('field.part_id') }}</th><th class="n">{{ t('field.recorded') }}</th><th class="n">{{ t('field.counted') }}</th><th class="n">{{ t('stock.difference') }}</th></tr></thead>
        <tbody><tr v-for="l in row.lines" :key="l.part_id + l.condition"><td>{{ l.code }}<div class="hint">{{ named(l) }}<template v-if="l.condition === 'refurb'"> · {{ t('condition.refurb') }}</template></div></td><td class="n">{{ l.recorded }}</td><td class="n">{{ l.counted }}</td><td class="n"><strong>{{ signed(l.counted - l.recorded) }}</strong></td></tr></tbody>
      </table>
      <p v-if="row.reviewer" class="hint" style="margin: 0">{{ t('countStatus.' + row.status) }} · {{ row.reviewer }}<template v-if="row.note"><br />{{ row.note }}</template></p>
      <template v-if="row.status === 'review'">
        <p v-if="row.mine" class="hint" style="margin: 0">{{ t('stock.ownCount') }}</p>
        <template v-else-if="can('stock.approve')">
          <label>{{ t('stock.sendBackWhy') }}<textarea v-model="note" rows="2"></textarea></label>
          <span class="row"><button class="main" :disabled="busy" @click="review(row, 'approved')">{{ t('stock.accept') }}</button><button :disabled="busy || !note.trim()" @click="review(row, 'rejected')">{{ t('stock.sendBack') }}</button></span>
        </template>
      </template>
    </aside>
  </div>
</template>

<style scoped>
.n { text-align: right; }
aside th, aside td { padding: 8px 6px; }
.line { display: grid; grid-template-columns: 1fr 170px auto; gap: 12px; align-items: center; border-top: 1px solid var(--line); padding-top: 12px; }
@media (max-width: 600px) { .line { grid-template-columns: 1fr auto; } .line span { grid-column: 1 / -1; } }
</style>
