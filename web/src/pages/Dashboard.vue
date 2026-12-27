<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api'
import { can } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const data = ref<{ orders: Record<string, number>; returns: number; cases: number; low: number; counts: number; old_parts: number; scraps: number; parcels: number }>()
const { error, run } = useTask()
void run(async () => (data.value = await api.get('/summary')))

const order = ['new', 'assigned', 'transit', 'received', 'quote', 'repair', 'qc', 'ready', 'shipped']
const bars = computed(() => order.map((s) => ({ s, n: data.value?.orders[s] ?? 0 })))
const most = computed(() => Math.max(1, ...bars.value.map((b) => b.n)))
const total = computed(() => bars.value.reduce((a, b) => a + b.n, 0))
</script>

<template>
  <div class="head">
    <h1>{{ t('menu.dashboard') }}</h1>
    <RouterLink v-if="can('order.create')" class="button main" to="/orders/new">{{ t('menu.orderNew') }}</RouterLink>
  </div>
  <div v-if="error" class="error" role="alert">{{ error }}</div>
  <div v-if="data" class="stack">
    <div class="numbers">
      <RouterLink class="card" to="/orders?status=open"><span>{{ t('dash.openTotal') }}</span><strong>{{ total }}</strong></RouterLink>
      <RouterLink v-if="can('return.approve')" class="card" to="/returns?status=requested"><span>{{ t('dash.returns') }}</span><strong>{{ data.returns }}</strong></RouterLink>
      <RouterLink v-if="can('return.receive')" class="card" to="/parcels?status=open"><span>{{ t('dash.parcels') }}</span><strong>{{ data.parcels }}</strong></RouterLink>
      <RouterLink v-if="can('case.review')" class="card" to="/cases?status=review"><span>{{ t('dash.cases') }}</span><strong>{{ data.cases }}</strong></RouterLink>
      <template v-if="can('stock.manage')">
        <RouterLink class="card" to="/stock?low=1"><span>{{ t('dash.low') }}</span><strong>{{ data.low }}</strong></RouterLink>
        <RouterLink class="card" to="/stock/counts"><span>{{ t('dash.counts') }}</span><strong>{{ data.counts }}</strong></RouterLink>
        <RouterLink class="card" to="/old-parts?status=open"><span>{{ t('dash.old') }}</span><strong>{{ data.old_parts }}</strong></RouterLink>
        <RouterLink class="card" to="/scraps?status=requested"><span>{{ t('dash.scraps') }}</span><strong>{{ data.scraps }}</strong></RouterLink>
      </template>
    </div>
    <section class="card">
      <h2>{{ t('dash.open') }}</h2>
      <RouterLink v-for="b in bars" :key="b.s" class="bar" :to="'/orders?status=' + b.s">
        <span>{{ t('status.' + b.s) }}</span>
        <span><i :style="{ width: (b.n / most) * 100 + '%' }"></i></span>
        <strong>{{ b.n }}</strong>
      </RouterLink>
    </section>
  </div>
</template>

<style scoped>
.numbers { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 14px; }
.numbers a { text-decoration: none; color: var(--ink); }
.numbers a:hover { border-color: var(--brand); }
.numbers span { display: block; font-size: 14px; color: var(--soft); }
.numbers strong { font-size: 30px; line-height: 1.3; }
.bar { display: grid; grid-template-columns: 170px 1fr 48px; gap: 12px; align-items: center; min-height: 40px; color: var(--ink); text-decoration: none; }
.bar:hover { background: var(--pick); }
.bar i { display: block; height: 14px; background: #1c74c4; border-radius: 0 4px 4px 0; }
.bar strong { text-align: right; }
</style>
