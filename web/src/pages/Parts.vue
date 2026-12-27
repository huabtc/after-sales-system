<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Page, type Part } from '../api'
import Pager from '../components/Pager.vue'
import { named } from '../i18n'
import { can, product, session } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const q = ref('')
const productId = ref('')
const page = ref(1)
const list = ref<Page<Part>>()
const editing = ref<number>() // 0 while adding
const blank = { code: '', name: '', name_en: '', kind: 'part', unit: '', active: true, products: [] as number[] }
const f = reactive({ ...blank })
const { busy, error, run } = useTask()

const fetchList = async () => {
  list.value = await api.get(`/parts?${new URLSearchParams({ q: q.value, product_id: productId.value, page: String(page.value) })}`)
}
const load = () => run(fetchList)
const restart = () => (page.value === 1 ? load() : (page.value = 1))
watch(productId, restart)
watch(page, load)
void load()

function open(x?: Part) {
  error.value = ''
  editing.value = x?.id ?? 0
  const { code, name, name_en, kind, unit, active, products } = x ?? blank
  Object.assign(f, { code, name, name_en, kind, unit, active, products: [...products] })
}
const save = () =>
  run(async () => {
    if (editing.value) await api.put('/parts/' + editing.value, f)
    else await api.post('/parts', f)
    editing.value = undefined
    await fetchList()
  })
</script>

<template>
  <div class="head"><h1>{{ t('menu.parts') }}</h1><button v-if="can('part.manage')" class="main" @click="open()">{{ t('add') }}</button></div>
  <form class="fields" style="margin-bottom: 16px" @submit.prevent="restart">
    <label>{{ t('field.products') }}<select v-model="productId"><option value="">{{ t('all') }}</option><option v-for="p in session.catalog.products" :key="p.id" :value="String(p.id)">{{ named(p) }}</option></select></label>
    <label class="find">{{ t('stock.search') }}<span class="row" style="flex-wrap: nowrap"><input v-model="q" type="search" /><button :disabled="busy">{{ t('search') }}</button></span></label>
  </form>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div :class="{ split: editing !== undefined }">
    <div v-if="list" style="min-width: 0">
      <div class="table">
        <table>
          <thead><tr><th>{{ t('field.part_code') }}</th><th>{{ t('field.name') }}</th><th>{{ t('field.part_kind') }}</th><th>{{ t('field.unit') }}</th><th>{{ t('field.products') }}</th><th>{{ t('field.status') }}</th><th v-if="can('part.manage')"></th></tr></thead>
          <tbody>
            <tr v-for="x in list.items" :key="x.id" :class="{ on: x.id === editing }">
              <td>{{ x.code }}</td><td>{{ named(x) }}</td><td>{{ t('partKind.' + x.kind) }}</td><td>{{ x.unit }}</td><td>{{ x.products.map((id) => named(product(id))).join(', ') || '-' }}</td>
              <td><span class="tag" :class="{ good: x.active }">{{ t(x.active ? 'active' : 'inactive') }}</span></td>
              <td v-if="can('part.manage')"><button class="link" @click="open(x)">{{ t('edit') }}</button></td>
            </tr>
          </tbody>
        </table>
        <div v-if="!list.items.length" class="empty">{{ t('none') }}</div>
      </div>
      <Pager v-model="page" :total="list.total" />
    </div>
    <form v-if="editing !== undefined" class="card stack" @submit.prevent="save">
      <h2 style="margin: 0">{{ t(editing ? 'edit' : 'add') }}</h2>
      <label>{{ t('field.part_code') }}<input v-model="f.code" maxlength="40" required /></label>
      <label>{{ t('field.name') }}<input v-model="f.name" required /></label>
      <label>{{ t('field.name_en') }} ({{ t('optional') }})<input v-model="f.name_en" /></label>
      <label>{{ t('field.part_kind') }}<select v-model="f.kind"><option value="part">{{ t('partKind.part') }}</option><option value="consumable">{{ t('partKind.consumable') }}</option></select></label>
      <label>{{ t('field.unit') }}<input v-model="f.unit" required /></label>
      <fieldset v-if="f.kind === 'part'">
        <legend>{{ t('field.products') }}</legend>
        <label v-for="p in session.catalog.products" :key="p.id" class="check"><input v-model="f.products" type="checkbox" :value="p.id" />{{ named(p) }}</label>
      </fieldset>
      <label class="check"><input v-model="f.active" type="checkbox" />{{ t('active') }}</label>
      <span class="row"><button class="main" :disabled="busy">{{ t('save') }}</button><button type="button" @click="editing = undefined">{{ t('cancel') }}</button></span>
    </form>
  </div>
</template>

<style scoped>
fieldset { margin: 0; padding: 4px 12px; border: 1px solid var(--line); border-radius: 6px; min-width: 0; }
legend { font-size: 14px; color: var(--soft); }
@media (min-width: 900px) { .find { grid-column: span 3; } }
</style>
