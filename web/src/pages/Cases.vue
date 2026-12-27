<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type Page, type RepairCase } from '../api'
import Pager from '../components/Pager.vue'
import Photos from '../components/Photos.vue'
import Status from '../components/Status.vue'
import { named } from '../i18n'
import { can, faultCode, product, session } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const tone: Record<string, string> = { review: 'wait', approved: 'good' }
const status = ref(String(useRoute().query.status ?? ''))
const productId = ref('')
const page = ref(1)
const list = ref<Page<RepairCase>>()
const openId = ref<number>()
const note = ref('')
const { busy, error, run } = useTask()
const row = computed(() => list.value?.items.find((c) => c.order_id === openId.value))

const load = () =>
  run(async () => {
    list.value = await api.get(`/cases?${new URLSearchParams({ status: status.value, product_id: productId.value, page: String(page.value) })}`)
  })
watch([status, productId], () => (page.value === 1 ? load() : (page.value = 1)))
watch(page, load)
watch(openId, () => (note.value = ''))
void load()

const review = async (c: RepairCase, to: string) => {
  if (await run(() => api.post(`/cases/${c.order_id}/review`, { status: to, note: note.value }))) await load()
}
</script>

<template>
  <div class="head"><h1>{{ t('menu.cases') }}</h1></div>
  <p class="hint">{{ t('case.hint') }}</p>
  <div class="fields" style="margin-bottom: 16px">
    <label>{{ t('field.status') }}<select v-model="status"><option value="">{{ t('all') }}</option><option v-for="s in ['review', 'approved', 'excluded']" :key="s" :value="s">{{ t('caseStatus.' + s) }}</option></select></label>
    <label>{{ t('field.product_id') }}<select v-model="productId"><option value="">{{ t('all') }}</option><option v-for="p in session.catalog.products" :key="p.id" :value="String(p.id)">{{ named(p) }}</option></select></label>
  </div>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div v-if="list" :class="{ split: row }">
    <div style="min-width: 0">
      <div class="table">
        <table>
          <thead><tr><th>{{ t('field.number') }}</th><th>{{ t('field.product_id') }}</th><th>{{ t('field.fault_code_id') }}</th><th>{{ t('field.cause') }}</th><th>{{ t('order.photos') }}</th><th>{{ t('field.status') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in list.items" :key="c.order_id" :class="{ on: c.order_id === openId }">
              <td><button class="link" @click="openId = c.order_id">{{ c.number }}</button></td>
              <td>{{ named(product(c.product_id)) }}</td><td>{{ faultCode(c.fault_code_id)?.code }} {{ named(faultCode(c.fault_code_id)) }}</td><td>{{ c.cause }}</td><td>{{ c.photos.length }}</td>
              <td><Status prefix="caseStatus" :value="c.status" /></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
      </div>
      <Pager v-model="page" :total="list.total" />
    </div>
    <aside v-if="row" class="card stack">
      <div class="row" style="justify-content: space-between"><h2 style="margin: 0"><RouterLink :to="'/orders/' + row.order_id">{{ row.number }}</RouterLink></h2><button @click="openId = undefined">{{ t('close') }}</button></div>
      <span class="tag" :class="tone[row.status]" style="justify-self: start">{{ t('caseStatus.' + row.status) }}</span>
      <dl class="one">
        <div><dt>{{ t('field.fault') }}</dt><dd>{{ row.fault }}</dd></div>
        <div><dt>{{ t('field.fault_code_id') }}</dt><dd>{{ faultCode(row.fault_code_id)?.code }} {{ named(faultCode(row.fault_code_id)) }}</dd></div>
        <div v-if="row.machine_code"><dt>{{ t('field.machine_code') }}</dt><dd>{{ row.machine_code }}</dd></div>
        <div v-if="row.checks"><dt>{{ t('field.checks') }}</dt><dd>{{ row.checks }}</dd></div>
        <div><dt>{{ t('field.cause') }}</dt><dd>{{ row.cause }}</dd></div>
        <div><dt>{{ t('field.action') }}</dt><dd>{{ row.action }}</dd></div>
        <div v-if="row.parts.length"><dt>{{ t('order.parts') }}</dt><dd><div v-for="x in row.parts" :key="x.part_id + '-' + x.org_id + x.condition">{{ x.code }} {{ named(x) }} × {{ x.quantity }}</div></dd></div>
        <div v-if="row.note"><dt>{{ t('field.note') }}</dt><dd>{{ row.note }}</dd></div>
      </dl>
      <Photos :photos="row.photos" />
      <template v-if="can('case.review')">
        <template v-if="row.status === 'review'">
          <label>{{ t('case.excludeWhy') }}<textarea v-model="note" rows="2"></textarea></label>
          <span class="row"><button class="main" :disabled="busy" @click="review(row, 'approved')">{{ t('case.approve') }}</button><button :disabled="busy || !note.trim()" @click="review(row, 'excluded')">{{ t('case.exclude') }}</button></span>
        </template>
        <button v-else :disabled="busy" @click="review(row, 'review')">{{ t('case.again') }}</button>
      </template>
    </aside>
  </div>
</template>
