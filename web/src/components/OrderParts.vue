<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type AvailablePart, type Order, type UsedPart } from '../api'
import { named } from '../i18n'
import { isMaker } from '../session'
import { useTask } from '../useTask'

const props = defineProps<{ order: Order; parts: UsedPart[]; editable: boolean }>()
const emit = defineEmits<{ changed: []; stale: [] }>()
const { t } = useI18n()
const q = ref('')
const found = ref<AvailablePart[]>()
const amounts = reactive<Record<string, number>>({})
const { busy, error, run } = useTask()
const key = (p: UsedPart) => p.part_id + '-' + p.org_id

const fetchParts = async () => {
  found.value = await api.get(`/orders/${props.order.id}/available?${new URLSearchParams({ q: q.value })}`)
}
const move = (p: UsedPart, quantity: number) =>
  run(
    async () => {
      await api.post(`/orders/${props.order.id}/parts`, { version: props.order.version, part_id: p.part_id, org_id: p.org_id, quantity })
      delete amounts[key(p)]
      emit('changed')
      if (found.value) await fetchParts()
    },
    async () => emit('stale'),
  )
</script>

<template>
  <section class="card">
    <h2>{{ t('order.parts') }}</h2>
    <ul v-if="parts.length">
      <li v-for="p in parts" :key="key(p)">
        <span><strong>{{ p.code }}</strong> {{ named(p) }} × {{ p.quantity }} {{ p.unit }}<span v-if="!isMaker" class="hint"> · {{ p.org_name }}</span></span>
        <button v-if="editable" :disabled="busy" @click="move(p, -1)">{{ t('order.putBack') }} 1</button>
      </li>
    </ul>
    <p v-else class="hint">{{ t('none') }}</p>
    <template v-if="editable">
      <form @submit.prevent="run(fetchParts)">
        <label>{{ t('stock.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
      </form>
      <div v-if="error" class="error" role="alert" style="margin-top: 12px">{{ error }}</div>
      <p v-if="found && !found.length" class="hint" style="margin: 12px 0 0">{{ t('order.noStock') }}</p>
      <ul v-if="found?.length" style="margin-top: 8px">
        <li v-for="p in found" :key="key(p)">
          <span><strong>{{ p.code }}</strong> {{ named(p) }} <span v-if="!p.fits" class="tag wait">{{ t('order.fitsNot') }}</span><br /><span class="hint">{{ t('order.inStock', { org: p.org_name, n: p.quantity, unit: p.unit }) }}</span></span>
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
</style>
