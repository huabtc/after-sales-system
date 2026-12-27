<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type OldPart, type Page } from '../api'
import Pager from '../components/Pager.vue'
import Status from '../components/Status.vue'
import { dateTime, named } from '../i18n'
import { useTask } from '../useTask'

const { t } = useI18n()
const statuses = ['open', 'judge', 'refurb', 'supplier', 'scrap', 'stocked', 'claimed', 'scrapped', 'customer', 'absent']
const status = ref(String(useRoute().query.status ?? 'open'))
const q = ref('')
const page = ref(1)
const list = ref<Page<OldPart>>()
const openId = ref<number>()
const note = ref('')
const { busy, error, run } = useTask()
const row = computed(() => list.value?.items.find((x) => x.id === openId.value))

const fetchList = async () => {
  list.value = await api.get(`/old-parts?${new URLSearchParams({ status: status.value, q: q.value, page: String(page.value) })}`)
}
const load = () => run(fetchList)
const restart = () => (page.value === 1 ? load() : (page.value = 1))
watch(status, restart)
watch(page, load)
watch(openId, () => (note.value = ''))
void load()

const act = (x: OldPart, action: string) =>
  run(async () => {
    await api.post(`/old-parts/${x.id}/actions`, { action, from: x.status, note: note.value })
    note.value = ''
    await fetchList()
  }, fetchList)
</script>

<template>
  <div class="head"><h1>{{ t('menu.oldParts') }}</h1></div>
  <form class="fields" style="margin-bottom: 16px" @submit.prevent="restart">
    <label>{{ t('field.status') }}<select v-model="status"><option value="">{{ t('all') }}</option><option v-for="s in statuses" :key="s" :value="s">{{ t('oldStatus.' + s) }}</option></select></label>
    <label class="find">{{ t('old.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
  </form>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div v-if="list" :class="{ split: row }">
    <div style="min-width: 0">
      <div class="table">
        <table>
          <thead><tr><th>{{ t('field.number') }}</th><th>{{ t('field.part_id') }}</th><th class="n">{{ t('field.quantity') }}</th><th>{{ t('field.order_number') }}</th><th>{{ t('field.org_id') }}</th><th>{{ t('field.at') }}</th><th>{{ t('field.status') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in list.items" :key="x.id" :class="{ on: x.id === openId }">
              <td><button class="link" @click="openId = x.id">{{ x.number }}</button></td><td>{{ x.code }}<div class="hint">{{ named(x) }}</div></td><td class="n">{{ x.quantity }} {{ x.unit }}</td>
              <td><RouterLink :to="'/orders/' + x.order_id">{{ x.order_number }}</RouterLink></td><td>{{ x.org_name }}</td><td>{{ dateTime(x.created_at) }}</td><td><Status prefix="oldStatus" :value="x.status" /></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
      </div>
      <Pager v-model="page" :total="list.total" />
    </div>
    <aside v-if="row" class="card stack">
      <div class="row" style="justify-content: space-between"><h2 style="margin: 0">{{ row.number }}</h2><button @click="openId = undefined">{{ t('close') }}</button></div>
      <p style="margin: 0"><strong>{{ row.code }}</strong> {{ named(row) }} × {{ row.quantity }}</p>
      <div><Status prefix="oldStatus" :value="row.status" /></div>
      <p v-if="row.note" style="margin: 0">{{ row.note }}</p>
      <template v-if="row.actions.length">
        <label>{{ row.actions.includes('scrap') ? t('old.noteFor') : t('field.note') }}<textarea v-model="note" rows="2"></textarea></label>
        <button v-for="a in row.actions" :key="a" :disabled="busy || (a === 'scrap' && !note.trim())" @click="act(row, a)">{{ t('oldAct.' + a) }}</button>
      </template>
    </aside>
  </div>
</template>

<style scoped>
.n { text-align: right; white-space: nowrap; }
@media (min-width: 900px) { .find { grid-column: span 3; } }
</style>
