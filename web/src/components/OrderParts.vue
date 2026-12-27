<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type AvailablePart, type Order, type OrderOldPart, type UsedPart } from '../api'
import { unregistered } from '../gaps'
import { named } from '../i18n'
import { isMaker } from '../session'
import { useTask } from '../useTask'

const props = defineProps<{ order: Order; parts: UsedPart[]; old: OrderOldPart[]; editable: boolean }>()
const emit = defineEmits<{ changed: []; stale: [] }>()
const { t } = useI18n()
const q = ref('')
const found = ref<AvailablePart[]>()
const amounts = reactive<Record<string, number>>({})
const { busy, error, run } = useTask()
const key = (p: UsedPart | AvailablePart) => p.part_id + '-' + p.org_id + p.condition

const fetchParts = async () => {
  found.value = await api.get(`/orders/${props.order.id}/available?${new URLSearchParams({ q: q.value })}`)
}
const move = (p: UsedPart | AvailablePart, quantity: number) =>
  run(
    async () => {
      await api.post(`/orders/${props.order.id}/parts`, { version: props.order.version, part_id: p.part_id, org_id: p.org_id, condition: p.condition, quantity })
      delete amounts[key(p)]
      emit('changed')
      if (found.value) await fetchParts()
    },
    async () => emit('stale'),
  )

const missing = computed(() => unregistered(props.parts, props.old))
const fate = reactive<Record<number, string>>({})
const why = reactive<Record<number, string>>({})
const change = (path: string, body: object) =>
  run(
    async () => {
      await api.post(`/orders/${props.order.id}/old-parts${path}`, { version: props.order.version, ...body })
      emit('changed')
    },
    async () => emit('stale'),
  )
const register = async (p: UsedPart) => {
  if (await change('', { part_id: p.part_id, quantity: p.quantity, status: fate[p.part_id] ?? 'judge', note: why[p.part_id] ?? '' })) delete why[p.part_id]
}
</script>

<template>
  <section class="card">
    <h2>{{ t('order.parts') }}</h2>
    <ul v-if="parts.length">
      <li v-for="p in parts" :key="key(p)">
        <span><strong>{{ p.code }}</strong> {{ named(p) }} × {{ p.quantity }} {{ p.unit }}<span v-if="p.condition === 'refurb'" class="hint"> · {{ t('condition.refurb') }}</span><span v-if="!isMaker" class="hint"> · {{ p.org_name }}</span></span>
        <button v-if="editable" :disabled="busy" @click="move(p, -1)">{{ t('order.putBack') }} 1</button>
      </li>
    </ul>
    <p v-else class="hint">{{ t('none') }}</p>
    <div v-if="error" class="error" role="alert" style="margin: 12px 0">{{ error }}</div>
    <template v-if="old.length || (editable && missing.length)">
      <h3>{{ t('old.title') }}</h3>
      <p v-if="editable" class="hint">{{ t('old.hint') }}</p>
      <ul>
        <li v-for="x in old" :key="x.id">
          <span><strong>{{ x.code }}</strong> {{ named(x) }} × {{ x.quantity }} <span class="tag">{{ t('oldStatus.' + x.status) }}</span><br /><span class="hint">{{ x.number }}<template v-if="x.note"> · {{ x.note }}</template></span></span>
          <button v-if="editable && ['judge', 'customer', 'absent'].includes(x.status)" :disabled="busy" @click="change(`/${x.id}/void`, {})">{{ t('old.undo') }}</button>
        </li>
        <li v-for="p in editable ? missing : []" :key="'m' + p.part_id" class="due">
          <span><strong>{{ p.code }}</strong> {{ named(p) }}<br /><span class="tag wait">{{ t('old.missing', { n: p.quantity }) }}</span></span>
          <form class="row" @submit.prevent="register(p)">
            <select :value="fate[p.part_id] ?? 'judge'" :aria-label="t('old.title')" @change="fate[p.part_id] = ($event.target as HTMLSelectElement).value">
              <option v-for="s in ['judge', 'customer', 'absent']" :key="s" :value="s">{{ t('old.to_' + s) }}</option>
            </select>
            <input v-if="fate[p.part_id] === 'absent'" v-model="why[p.part_id]" class="why" :placeholder="t('old.absentWhy')" :aria-label="t('old.absentWhy')" required />
            <button :disabled="busy">{{ t('old.register') }}</button>
          </form>
        </li>
      </ul>
    </template>
    <template v-if="editable">
      <form @submit.prevent="run(fetchParts)">
        <label>{{ t('stock.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
      </form>
      <p v-if="found && !found.length" class="hint" style="margin: 12px 0 0">{{ t('order.noStock') }}</p>
      <ul v-if="found?.length" style="margin-top: 8px">
        <li v-for="p in found" :key="key(p)">
          <span><strong>{{ p.code }}</strong> {{ named(p) }} <span v-if="p.condition === 'refurb'" class="tag">{{ t('condition.refurb') }}</span> <span v-if="!p.fits" class="tag wait">{{ t('order.fitsNot') }}</span><br /><span class="hint">{{ t('order.inStock', { org: p.org_name, n: p.quantity, unit: p.unit }) }}</span></span>
          <form class="row" @submit.prevent="move(p, amounts[key(p)] || 1)">
            <input v-model.number="amounts[key(p)]" type="number" min="1" :max="p.quantity" placeholder="1" :aria-label="t('field.quantity')" />
            <button :disabled="busy">{{ t('order.addPart') }}</button>
          </form>
        </li>
      </ul>
    </template>
  </section>
</template>

<style scoped>
ul { list-style: none; margin: 0 0 12px; padding: 0; }
li { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 8px 16px; padding: 8px 0; border-bottom: 1px solid #e6eae9; }
li input:not([type='checkbox']) { width: 84px; margin: 0; }
li input.why:not([type='checkbox']) { width: 240px; }
li select { width: auto; margin: 0; }
h3 { font-size: 16px; margin: 16px 0 4px; }
</style>
