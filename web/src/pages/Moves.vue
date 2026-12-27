<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Page, type StockMove } from '../api'
import Pager from '../components/Pager.vue'
import { dateTime, money, named } from '../i18n'
import { useTask } from '../useTask'

const { t } = useI18n()
const kinds = ['opening', 'receive', 'use', 'unuse', 'issue', 'count', 'refurb', 'scrap']
const kind = ref('')
const q = ref('')
const page = ref(1)
const list = ref<Page<StockMove>>()
const { busy, error, run } = useTask()
const load = () =>
  run(async () => {
    list.value = await api.get(`/stock/moves?${new URLSearchParams({ kind: kind.value, q: q.value, page: String(page.value) })}`)
  })
const restart = () => (page.value === 1 ? load() : (page.value = 1))
watch(kind, restart)
watch(page, load)
void load()
</script>

<template>
  <div class="head"><h1>{{ t('menu.moves') }}</h1></div>
  <form class="fields" style="margin-bottom: 16px" @submit.prevent="restart">
    <label>{{ t('field.kind') }}<select v-model="kind"><option value="">{{ t('all') }}</option><option v-for="k in kinds" :key="k" :value="k">{{ t('move.' + k) }}</option></select></label>
    <label class="find">{{ t('stock.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
  </form>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <template v-if="list">
    <div class="table">
      <table>
        <thead><tr><th>{{ t('field.at') }}</th><th>{{ t('field.kind') }}</th><th>{{ t('field.part_id') }}</th><th>{{ t('field.place') }}</th><th class="n">{{ t('field.quantity') }}</th><th class="n">{{ t('field.balance') }}</th><th>{{ t('field.reference') }}</th><th>{{ t('field.user') }}</th></tr></thead>
        <tbody>
          <tr v-for="m in list.items" :key="m.id">
            <td>{{ dateTime(m.at) }}</td><td>{{ t('move.' + m.kind) }}</td><td>{{ m.code }}<div class="hint">{{ named(m) }}<template v-if="m.condition === 'refurb'"> · {{ t('condition.refurb') }}</template></div></td><td>{{ m.org_name }}</td>
            <td class="n"><strong>{{ m.quantity > 0 ? '+' : '' }}{{ m.quantity }}</strong></td><td class="n">{{ m.balance }}</td>
            <td>
              <RouterLink v-if="m.order_id" :to="'/orders/' + m.order_id">{{ m.reference }}</RouterLink><template v-else>{{ m.reference }}</template>
              <div v-if="m.supplier || m.unit_cost !== null">{{ m.supplier }} <template v-if="m.unit_cost !== null">{{ money(m.unit_cost, m.currency!) }}</template></div>
              <div v-if="m.note" class="hint">{{ m.note }}</div>
            </td>
            <td>{{ m.user }}</td>
          </tr>
        </tbody>
      </table>
      <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
    </div>
    <Pager v-model="page" :total="list.total" />
  </template>
</template>

<style scoped>
.n { text-align: right; }
@media (min-width: 900px) { .find { grid-column: span 3; } }
</style>
