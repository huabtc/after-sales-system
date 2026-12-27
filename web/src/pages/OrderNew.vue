<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Customer, type Unit } from '../api'
import { named } from '../i18n'
import { product, session } from '../session'
import { useTask } from '../useTask'

interface Known {
  product_id: number
  serial: string
  purchase_date: string
  purchase_order: string
  customer: Customer
  repairs: number
}

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const centers = ref<Unit[]>([])
const query = ref('')
const found = ref<Known[]>()
const { busy, error, run } = useTask()
const search = useTask()

const from = route.query // filled in when the order starts from a return request
const f = reactive({
  org_id: Number(from.org_id) || 0,
  product_id: Number(from.product_id) || 0,
  serial: String(from.serial ?? ''),
  purchase_date: '',
  purchase_order: '',
  mode: 'mail' as 'onsite' | 'mail',
  fault: String(from.fault ?? ''),
  tracking: String(from.tracking ?? ''),
  customer: { name: '', phone: '', email: '', address: '' } as Customer,
  return_id: Number(from.return_id) || null,
})
const chosen = computed(() => product(f.product_id))
watch(chosen, (p) => { if (p && !f.return_id) f.mode = p.default_mode }, { immediate: true })

void run(async () => {
  const units = await api.get<Unit[]>('/orgs?for=order.create')
  centers.value = units.filter((u) => u.active && (u.kind === 'center' || u.kind === 'partner'))
  if (centers.value.length === 1) f.org_id = centers.value[0]!.id
})

const lookup = () => search.run(async () => (found.value = await api.get(`/devices?${new URLSearchParams({ q: query.value })}`)))
function use(k: Known) {
  const { name, phone, email, address } = k.customer
  Object.assign(f, { product_id: k.product_id, serial: k.serial, purchase_date: k.purchase_date, purchase_order: k.purchase_order, customer: { name, phone, email, address } })
  found.value = undefined
}
const submit = () =>
  run(async () => {
    const made = await api.post<{ id: number }>('/orders', f)
    await router.push('/orders/' + made.id)
  })
</script>

<template>
  <div class="head"><h1>{{ t('menu.orderNew') }}</h1></div>
  <div class="stack" style="max-width: 900px">
    <form class="card" @submit.prevent="lookup">
      <h2>{{ t('order.lookup') }}</h2>
      <label>{{ t('order.lookupHint') }}
        <span class="row" style="flex-wrap: nowrap"><input v-model="query" type="search" minlength="4" required /><button :disabled="search.busy.value">{{ t('search') }}</button></span>
      </label>
      <div v-if="search.error.value" class="error" role="alert" style="margin-top: 12px">{{ search.error.value }}</div>
      <p v-if="found && !found.length" class="hint" style="margin: 12px 0 0">{{ t('order.lookupNone') }}</p>
      <ul v-if="found?.length">
        <li v-for="k in found" :key="k.product_id + k.serial"><button type="button" class="link" @click="use(k)">{{ named(product(k.product_id)) }} · {{ k.serial }}</button> {{ k.customer.name }}, {{ t('order.repairs', { n: k.repairs }) }}</li>
      </ul>
    </form>
    <form class="stack" @submit.prevent="submit">
      <div v-if="from.return_number" class="note">{{ t('order.fromReturn', { n: from.return_number }) }}</div>
      <section class="card">
        <h2>{{ t('field.customer') }}</h2>
        <div class="fields">
          <label>{{ t('field.person') }}<input v-model="f.customer.name" required /></label>
          <label>{{ t('field.phone') }}<input v-model="f.customer.phone" type="tel" required /></label>
          <label>{{ t('field.email') }} ({{ t('optional') }})<input v-model="f.customer.email" type="email" /></label>
          <label class="wide">{{ t('field.address') }}<input v-model="f.customer.address" :required="f.mode === 'onsite'" /></label>
        </div>
      </section>
      <section class="card">
        <h2>{{ t('order.product') }}</h2>
        <div class="fields">
          <label>{{ t('field.product_id') }}
            <select v-model.number="f.product_id" required :disabled="!!f.return_id"><option :value="0" disabled>{{ t('choose') }}</option><option v-for="p in session.catalog.products.filter((x) => x.active)" :key="p.id" :value="p.id">{{ named(p) }}</option></select>
          </label>
          <label>{{ t(chosen && !chosen.has_serial ? 'field.internal_id' : 'field.serial') }}<input v-model="f.serial" :required="chosen?.has_serial" /></label>
          <label>{{ t('field.purchase_date') }}<input v-model="f.purchase_date" type="date" required /></label>
          <label>{{ t('field.purchase_order') }} ({{ t('optional') }})<input v-model="f.purchase_order" /></label>
        </div>
        <p v-if="chosen && !chosen.has_serial" class="hint" style="margin: 10px 0 0">{{ t('order.internal') }}</p>
      </section>
      <section class="card">
        <h2>{{ t('order.info') }}</h2>
        <div class="fields">
          <label>{{ t('field.org_id') }}
            <select v-model.number="f.org_id" required :disabled="!!f.return_id"><option :value="0" disabled>{{ t('choose') }}</option><option v-for="c in centers" :key="c.id" :value="c.id">{{ named(c) }}</option></select>
          </label>
          <label>{{ t('field.mode') }}<select v-model="f.mode"><option value="onsite">{{ t('mode.onsite') }}</option><option value="mail">{{ t('mode.mail') }}</option></select></label>
          <label v-if="f.mode === 'mail'">{{ t('field.tracking') }} ({{ t('optional') }})<input v-model="f.tracking" /></label>
          <label class="wide">{{ t('field.fault') }}<textarea v-model="f.fault" rows="3" required></textarea></label>
        </div>
      </section>
      <div v-if="error" class="error" role="alert">{{ error }}</div>
      <div><button class="main" :disabled="busy || !f.org_id || !f.product_id">{{ t('save') }}</button></div>
    </form>
  </div>
</template>
