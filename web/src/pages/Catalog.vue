<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type FaultCode, type Maker, type Product } from '../api'
import { named } from '../i18n'
import { can, loadCatalog, maker, product, session } from '../session'
import { useTask } from '../useTask'

type Kind = 'makers' | 'products' | 'fault_codes'
const { t } = useI18n()
const kind = ref<Kind>('makers')
const editing = ref<number>() // 0 while adding
const { busy, error, run } = useTask()
const blank = { name: '', name_en: '', code: '', maker_id: 0, product_id: 0, default_mode: 'mail', has_serial: true, warranty_months: 12, active: true }
const f = reactive({ ...blank })
const tabs: { key: Kind; label: string }[] = [{ key: 'makers', label: 'cat.makers' }, { key: 'products', label: 'cat.products' }, { key: 'fault_codes', label: 'cat.codes' }]
const rows = computed(() => session.catalog[kind.value] as (Maker & Partial<Product> & Partial<FaultCode>)[])
const mayEdit = computed(() => can(kind.value === 'makers' ? 'maker.manage' : 'catalog.manage'))

function show(k: Kind) {
  kind.value = k
  editing.value = undefined
}
function open(x?: Partial<typeof blank> & { id: number }) {
  error.value = ''
  editing.value = x?.id ?? 0
  Object.assign(f, blank, x)
}
const save = () =>
  run(async () => {
    const base = { name: f.name, name_en: f.name_en, active: f.active }
    const body =
      kind.value === 'makers' ? base
      : kind.value === 'products' ? { ...base, code: f.code, maker_id: f.maker_id, default_mode: f.default_mode, has_serial: f.has_serial, warranty_months: f.warranty_months }
      : { ...base, code: f.code, product_id: f.product_id }
    const path = '/' + kind.value.replace('_', '-')
    if (editing.value) await api.put(`${path}/${editing.value}`, body)
    else await api.post(path, body)
    await loadCatalog()
    editing.value = undefined
  })
</script>

<template>
  <div class="head">
    <h1>{{ t('menu.catalog') }}</h1>
    <button v-if="mayEdit" class="main" @click="open()">{{ t('add') }}</button>
  </div>
  <div class="row" style="margin-bottom: 16px"><button v-for="x in tabs" :key="x.key" :aria-pressed="kind === x.key" :class="{ main: kind === x.key }" @click="show(x.key)">{{ t(x.label) }}</button></div>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div :class="{ split: editing !== undefined }">
    <div class="table">
      <table>
        <thead>
          <tr>
            <th v-if="kind !== 'makers'">{{ t('field.code') }}</th><th>{{ t('field.name') }}</th><th v-if="kind === 'products'">{{ t('field.maker_id') }}</th><th v-if="kind === 'products'">{{ t('field.default_mode') }}</th>
            <th v-if="kind === 'products'">{{ t('field.has_serial') }}</th><th v-if="kind === 'products'">{{ t('field.warranty_months') }}</th><th v-if="kind === 'fault_codes'">{{ t('field.product_id') }}</th><th>{{ t('field.status') }}</th><th v-if="mayEdit"></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="x in rows" :key="x.id" :class="{ on: x.id === editing }">
            <td v-if="kind !== 'makers'">{{ x.code }}</td><td>{{ x.name }}<div class="hint">{{ x.name_en }}</div></td>
            <template v-if="kind === 'products'"><td>{{ named(maker(x.maker_id!)) }}</td><td>{{ t('mode.' + x.default_mode) }}</td><td>{{ t(x.has_serial ? 'yes' : 'no') }}</td><td>{{ x.warranty_months }}</td></template>
            <td v-if="kind === 'fault_codes'">{{ named(product(x.product_id!)) }}</td>
            <td><span class="tag" :class="{ good: x.active }">{{ t(x.active ? 'active' : 'inactive') }}</span></td>
            <td v-if="mayEdit"><button class="link" @click="open(x)">{{ t('edit') }}</button></td>
          </tr>
        </tbody>
      </table>
      <div v-if="!rows.length" class="empty">{{ t('none') }}</div>
    </div>
    <form v-if="editing !== undefined" class="card stack" @submit.prevent="save">
      <h2 style="margin: 0">{{ t(editing ? 'edit' : 'add') }}</h2>
      <label v-if="kind === 'products'">{{ t('field.maker_id') }}<select v-model="f.maker_id" required :disabled="!!editing"><option :value="0" disabled>{{ t('choose') }}</option><option v-for="m in session.catalog.makers" :key="m.id" :value="m.id">{{ named(m) }}</option></select></label>
      <label v-if="kind === 'fault_codes'">{{ t('field.product_id') }}<select v-model="f.product_id" required :disabled="!!editing"><option :value="0" disabled>{{ t('choose') }}</option><option v-for="p in session.catalog.products" :key="p.id" :value="p.id">{{ named(p) }}</option></select></label>
      <label v-if="kind !== 'makers'">{{ t('field.code') }}<input v-model="f.code" required /></label>
      <label>{{ t('field.name') }}<input v-model="f.name" required /></label>
      <label>{{ t('field.name_en') }} ({{ t('optional') }})<input v-model="f.name_en" /></label>
      <template v-if="kind === 'products'">
        <label>{{ t('field.default_mode') }}<select v-model="f.default_mode"><option value="mail">{{ t('mode.mail') }}</option><option value="onsite">{{ t('mode.onsite') }}</option></select></label>
        <label>{{ t('field.warranty_months') }}<input v-model.number="f.warranty_months" type="number" min="0" max="120" required /></label>
        <label class="check"><input v-model="f.has_serial" type="checkbox" />{{ t('field.has_serial') }}</label>
      </template>
      <label class="check"><input v-model="f.active" type="checkbox" />{{ t('active') }}</label>
      <span class="row"><button class="main" :disabled="busy || (kind === 'products' && !f.maker_id) || (kind === 'fault_codes' && !f.product_id)">{{ t('save') }}</button><button type="button" @click="editing = undefined">{{ t('cancel') }}</button></span>
    </form>
  </div>
</template>
