<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type OrderDetail } from '../api'
import OrderParts from '../components/OrderParts.vue'
import Photos from '../components/Photos.vue'
import Status from '../components/Status.vue'
import { currencyOf, dateTime, fromSmallest, money, named, toSmallest } from '../i18n'
import { faultCode, product, session } from '../session'
import { useTask } from '../useTask'

const { t, te } = useI18n()
const path = '/orders/' + useRoute().params.id
const d = ref<OrderDetail>()
const people = ref<{ id: number; name: string; open: number }[]>([])
const techId = ref(0)
const quote = ref<number>()
const note = ref('')
const tracking = ref('')
const asking = ref('') // the action waiting for a reason
const rec = reactive({ machine_code: '', fault_code_id: null as number | null, checks: '', cause: '', action: '', minutes: null as number | null })
const { busy, error, run } = useTask()

const o = computed(() => d.value!.order)
const may = (action: string) => !!d.value?.actions.includes(action)
const codes = computed(() => session.catalog.fault_codes.filter((f) => f.product_id === o.value.product_id && (f.active || f.id === rec.fault_code_id)))
const showRecord = computed(() => !!d.value && (!!d.value.record || may('record') || d.value.photos.length > 0))
const showParts = computed(() => !!d.value && (may('parts') || d.value.parts.length > 0))

/** Reloads what other parts of the page changed, and keeps text being typed. */
async function refresh() {
  const fresh = await api.get<OrderDetail>(path)
  d.value = { ...fresh, record: d.value!.record }
}

async function load() {
  d.value = await api.get<OrderDetail>(path)
  const r = d.value.record
  Object.assign(rec, { machine_code: r?.machine_code ?? '', fault_code_id: r?.fault_code_id ?? null, checks: r?.checks ?? '', cause: r?.cause ?? '', action: r?.action ?? '', minutes: r?.minutes ?? null })
  techId.value = o.value.technician_id ?? 0
  quote.value = o.value.quote_amount && o.value.quote_currency ? fromSmallest(o.value.quote_amount, o.value.quote_currency) : undefined
  if (may('assign')) people.value = await api.get(path + '/technicians')
}
void run(load)

const recordBody = () => ({ ...rec, minutes: rec.minutes || null, version: o.value.version })
/** True when the form holds text that has not been saved yet. */
const dirty = computed(() => {
  const r = d.value?.record
  return may('record') && (Object.keys(rec) as (keyof typeof rec)[]).some((k) => (rec[k] || null) !== (r?.[k] || null))
})

const change = (fn: () => Promise<unknown>) => run(async () => { await fn(); await load() }, load)
const assign = () => change(() => api.put(path + '/technician', { version: o.value.version, technician_id: techId.value }))
const setQuote = () => change(() => api.put(path + '/quote', { version: o.value.version, amount: toSmallest(quote.value!, currencyOf(o.value.number)) }))
const saveRecord = () => change(() => api.put(path + '/record', recordBody()))

const act = (action: string) =>
  change(async () => {
    if (action === 'advance' && dirty.value) {
      await api.put(path + '/record', recordBody())
      o.value.version++
    }
    await api.post(path + '/actions', { action, version: o.value.version, note: note.value, tracking: tracking.value })
    note.value = tracking.value = asking.value = ''
  })

function upload(stage: string, e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])]
  input.value = ''
  return run(async () => {
    try {
      for (const file of files) {
        const form = new FormData()
        form.append('stage', stage)
        form.append('file', file)
        await api.post(path + '/photos', form)
      }
    } finally {
      await refresh()
    }
  })
}

const nextLabel = computed(() => {
  const to = d.value!.next_to
  if (o.value.status === 'quote' && to === 'repair') return t('to.repairFromQuote')
  return te('to.' + to) ? t('to.' + to) : t('act.advance')
})
// Saving the record happens together with the step, so it does not block the button.
const blocked = computed(() => (d.value!.blocked === 'needs_record' && dirty.value && rec.fault_code_id && rec.cause && rec.action ? '' : d.value!.blocked))
</script>

<template>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <template v-if="d">
    <div class="head">
      <div><RouterLink to="/orders">{{ t('menu.orders') }}</RouterLink><h1>{{ o.number }}</h1></div>
      <Status :value="o.status" />
    </div>
    <div class="split">
      <div class="stack">
        <section class="card">
          <h2>{{ t('order.info') }}</h2>
          <dl>
            <div><dt>{{ t('field.product_id') }}</dt><dd>{{ named(product(o.product_id)) }}</dd></div>
            <div><dt>{{ t(product(o.product_id)?.has_serial === false ? 'field.internal_id' : 'field.serial') }}</dt><dd>{{ o.serial }}</dd></div>
            <div><dt>{{ t('field.org_id') }}</dt><dd>{{ o.org_name }}</dd></div>
            <div><dt>{{ t('field.mode') }}</dt><dd>{{ t('mode.' + o.mode) }}</dd></div>
            <div><dt>{{ t('field.cover') }}</dt><dd>{{ t('cover.' + o.cover) }}</dd></div>
            <div><dt>{{ t('field.purchase_date') }}</dt><dd>{{ o.purchase_date }}</dd></div>
            <div><dt>{{ t('field.warranty_until') }}</dt><dd>{{ o.warranty_until }}</dd></div>
            <div v-if="o.purchase_order"><dt>{{ t('field.purchase_order') }}</dt><dd>{{ o.purchase_order }}</dd></div>
            <div><dt>{{ t('field.technician_id') }}</dt><dd>{{ o.technician ?? '-' }}</dd></div>
            <div v-if="o.quote_amount && o.quote_currency"><dt>{{ t('order.quote') }}</dt><dd>{{ money(o.quote_amount, o.quote_currency) }}</dd></div>
            <div v-if="o.inbound_tracking"><dt>{{ t('field.inbound') }}</dt><dd>{{ o.inbound_tracking }}</dd></div>
            <div v-if="o.outbound_tracking"><dt>{{ t('field.outbound') }}</dt><dd>{{ o.outbound_tracking }}</dd></div>
            <div v-if="d.return_number"><dt>{{ t('field.return_number') }}</dt><dd>{{ d.return_number }}</dd></div>
            <div v-if="o.outcome"><dt>{{ t('field.outcome') }}</dt><dd>{{ t('outcome.' + o.outcome) }}</dd></div>
            <div class="wide"><dt>{{ t('field.fault') }}</dt><dd>{{ o.fault }}</dd></div>
          </dl>
        </section>

        <section v-if="showRecord" class="card">
          <h2>{{ t('order.record') }}</h2>
          <p v-if="may('record')" class="hint">{{ t('order.recordHint') }}</p>
          <form v-if="may('record')" @submit.prevent="saveRecord">
            <div class="fields">
              <label>{{ t('field.fault_code_id') }}
                <select v-model="rec.fault_code_id"><option :value="null">{{ t('choose') }}</option><option v-for="c in codes" :key="c.id" :value="c.id">{{ c.code }} {{ named(c) }}</option></select>
              </label>
              <label>{{ t('field.machine_code') }}<input v-model="rec.machine_code" /></label>
              <label>{{ t('field.minutes') }}<input v-model.number="rec.minutes" type="number" min="1" /></label>
              <label class="wide">{{ t('field.checks') }}<textarea v-model="rec.checks" rows="2"></textarea></label>
              <label class="wide">{{ t('field.cause') }}<textarea v-model="rec.cause" rows="2"></textarea></label>
              <label class="wide">{{ t('field.action') }}<textarea v-model="rec.action" rows="2"></textarea></label>
            </div>
            <p style="margin: 14px 0 0"><button :disabled="busy || !dirty">{{ t(dirty || !d.record ? 'save' : 'saved') }}</button></p>
          </form>
          <dl v-else-if="d.record">
            <div><dt>{{ t('field.fault_code_id') }}</dt><dd>{{ faultCode(d.record.fault_code_id)?.code }} {{ named(faultCode(d.record.fault_code_id)) }}</dd></div>
            <div v-if="d.record.machine_code"><dt>{{ t('field.machine_code') }}</dt><dd>{{ d.record.machine_code }}</dd></div>
            <div v-if="d.record.minutes"><dt>{{ t('field.minutes') }}</dt><dd>{{ d.record.minutes }}</dd></div>
            <div v-if="d.record.checks" class="wide"><dt>{{ t('field.checks') }}</dt><dd>{{ d.record.checks }}</dd></div>
            <div class="wide"><dt>{{ t('field.cause') }}</dt><dd>{{ d.record.cause }}</dd></div>
            <div class="wide"><dt>{{ t('field.action') }}</dt><dd>{{ d.record.action }}</dd></div>
          </dl>
          <h3>{{ t('order.photos') }}</h3>
          <div v-if="may('record')" class="row" style="margin-bottom: 12px">
            <label v-for="s in ['before', 'opened', 'after']" :key="s" class="button upload">
              {{ t('order.upload') }}: {{ t('stage.' + s) }}
              <input type="file" accept="image/jpeg,image/png" multiple :disabled="busy" @change="upload(s, $event)" />
            </label>
          </div>
          <Photos v-if="d.photos.length" :photos="d.photos" />
          <p v-else class="hint">{{ t('none') }}</p>
        </section>
        <OrderParts v-if="showParts" :order="o" :parts="d.parts" :editable="may('parts')" @changed="refresh" @stale="load" />
      </div>

      <div class="stack">
        <section v-if="may('advance') || may('cancel') || may('decline') || may('set_quote') || may('assign')" class="card stack next">
          <h2 style="margin: 0">{{ t('order.next') }}</h2>
          <form v-if="may('assign')" @submit.prevent="assign">
            <label>{{ t('order.assignTo') }}
              <select v-model.number="techId" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="p in people" :key="p.id" :value="p.id">{{ p.name }} ({{ t('order.load', { n: p.open }) }})</option></select>
            </label>
            <p v-if="!people.length" class="hint" style="margin: 8px 0 0">{{ t('order.noTech') }}</p>
            <button :class="{ main: o.status === 'new' }" style="margin-top: 10px" :disabled="busy || !techId || techId === o.technician_id">{{ t('order.assign') }}</button>
          </form>
          <form v-if="may('set_quote')" @submit.prevent="setQuote">
            <label>{{ t('field.amount') }} ({{ currencyOf(o.number) }})<input v-model.number="quote" type="number" min="0.01" step="any" required /></label>
            <button style="margin-top: 10px" :disabled="busy">{{ t('order.setQuote') }}</button>
          </form>
          <form v-if="may('advance') && !(o.status === 'new')" @submit.prevent="act('advance')">
            <label v-if="d.next_to === 'shipped'" style="margin-bottom: 10px">{{ t('field.outbound') }}<input v-model="tracking" required /></label>
            <button class="main" :disabled="busy || !!blocked">{{ nextLabel }}</button>
          </form>
          <p v-if="blocked && o.status !== 'new' && !o.outcome" class="hint" style="margin: 0">{{ t('error.' + blocked) }}</p>
          <button v-if="may('decline')" :disabled="busy" @click="act('decline')">{{ t('act.decline') }}</button>
          <template v-for="a in ['fail_qc', 'cancel']" :key="a">
            <button v-if="may(a) && asking !== a" :disabled="busy" @click="asking = a">{{ t('act.' + a) }}</button>
          </template>
          <form v-if="asking" @submit.prevent="act(asking)">
            <label>{{ t('field.note') }}<textarea v-model="note" rows="2" required></textarea></label>
            <span class="row" style="margin-top: 10px"><button class="main" :disabled="busy">{{ t('act.' + asking) }}</button><button type="button" @click="asking = ''">{{ t('close') }}</button></span>
          </form>
        </section>
        <section v-if="o.customer" class="card">
          <h2>{{ t('field.customer') }}</h2>
          <dl class="one">
            <div><dt>{{ t('field.person') }}</dt><dd>{{ o.customer.name }}</dd></div>
            <div><dt>{{ t('field.phone') }}</dt><dd><a :href="'tel:' + o.customer.phone">{{ o.customer.phone }}</a></dd></div>
            <div v-if="o.customer.email"><dt>{{ t('field.email') }}</dt><dd>{{ o.customer.email }}</dd></div>
            <div v-if="o.customer.address"><dt>{{ t('field.address') }}</dt><dd>{{ o.customer.address }}</dd></div>
          </dl>
        </section>
        <section class="card">
          <h2>{{ t('order.history') }}</h2>
          <ol>
            <li v-for="(e, i) in d.events" :key="i">
              <strong>{{ t('act.' + e.action) }}</strong><template v-if="e.to && e.to !== e.from">: {{ t('status.' + e.to) }}</template>
              <div class="hint">{{ dateTime(e.at) }}<template v-if="e.user"> · {{ e.user }}</template></div>
              <div v-if="e.note && e.action !== 'set_quote'">{{ e.note }}</div>
            </li>
          </ol>
        </section>
      </div>
    </div>
  </template>
  <p v-else-if="!error" class="empty">{{ t('loading') }}</p>
</template>

<style scoped>
h3 { font-size: 16px; margin: 20px 0 10px; }
.next { border: 2px solid var(--brand); }
.next button { width: 100%; }
.next .row button { flex: 1; width: auto; }
ol { list-style: none; margin: 0; padding: 0; display: grid; gap: 12px; }
.upload { position: relative; color: var(--ink); font-size: 16px; }
.upload input { position: absolute; inset: 0; min-height: 0; margin: 0; opacity: 0; cursor: pointer; }
.upload:focus-within { outline: 3px solid #e0912f; outline-offset: 2px; }
</style>
