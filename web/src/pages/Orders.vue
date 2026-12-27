<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Order, type Page } from '../api'
import Pager from '../components/Pager.vue'
import Status from '../components/Status.vue'
import { dateTime, named } from '../i18n'
import { can, isMaker, product, session } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const route = useRoute()
const statuses = ['open', 'new', 'assigned', 'transit', 'received', 'quote', 'repair', 'qc', 'ready', 'shipped', 'done', 'cancelled']
const status = ref(String(route.query.status ?? ''))
const productId = ref('')
const q = ref('')
const page = ref(1)
const list = ref<Page<Order>>()
const { busy, error, run } = useTask()

const load = () =>
  run(async () => {
    list.value = await api.get(`/orders?${new URLSearchParams({ status: status.value, product_id: productId.value, q: q.value, page: String(page.value) })}`)
  })
const restart = () => (page.value === 1 ? load() : (page.value = 1))
watch([status, productId], restart)
watch(page, load)
void load()
</script>

<template>
  <div class="head">
    <h1>{{ t('menu.orders') }}</h1>
    <RouterLink v-if="can('order.create')" class="button main" to="/orders/new">{{ t('menu.orderNew') }}</RouterLink>
  </div>
  <form class="fields" style="margin-bottom: 16px" @submit.prevent="restart">
    <label>{{ t('field.status') }}
      <select v-model="status"><option value="">{{ t('all') }}</option><option v-for="s in statuses" :key="s" :value="s">{{ t('status.' + s) }}</option></select>
    </label>
    <label>{{ t('field.product_id') }}
      <select v-model="productId"><option value="">{{ t('all') }}</option><option v-for="p in session.catalog.products" :key="p.id" :value="String(p.id)">{{ named(p) }}</option></select>
    </label>
    <label class="find">{{ t(isMaker ? 'order.searchMaker' : 'order.search') }}
      <span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span>
    </label>
  </form>
  <div v-if="error" class="error" role="alert">{{ error }}</div>
  <template v-if="list">
    <div class="table">
      <table>
        <thead>
          <tr>
            <th>{{ t('field.number') }}</th><th>{{ t('field.product_id') }}</th><th v-if="!isMaker">{{ t('field.customer') }}</th><th>{{ t('field.org_id') }}</th>
            <th>{{ t('field.cover') }}</th><th>{{ t('field.technician_id') }}</th><th>{{ t('field.created_at') }}</th><th>{{ t('field.status') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="o in list.items" :key="o.id">
            <td><RouterLink :to="'/orders/' + o.id">{{ o.number }}</RouterLink></td>
            <td>{{ named(product(o.product_id)) }}<div class="hint">{{ o.serial }}</div></td>
            <td v-if="!isMaker">{{ o.customer?.name }}</td>
            <td>{{ o.org_name }}<div class="hint">{{ t('mode.' + o.mode) }}</div></td>
            <td>{{ t('cover.' + o.cover) }}</td>
            <td>{{ o.technician ?? '-' }}</td>
            <td>{{ dateTime(o.created_at) }}</td>
            <td><Status :value="o.status" /></td>
          </tr>
        </tbody>
      </table>
      <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
    </div>
    <Pager v-model="page" :total="list.total" />
  </template>
</template>

<style scoped>
@media (min-width: 900px) { .find { grid-column: span 2; } }
</style>
