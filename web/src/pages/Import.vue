<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type ImportResult, type Place } from '../api'
import { codeText, named } from '../i18n'
import { can } from '../session'
import { useTask } from '../useTask'

const { t, te } = useI18n()
const kinds = ['parts', 'stock', 'devices'].filter((k) => k !== 'parts' || can('part.manage'))
const kind = ref(kinds[0]!)
const places = ref<Place[]>([])
const orgId = ref(0)
const file = ref<File>()
const result = ref<ImportResult>()
const input = ref<HTMLInputElement>()
const { busy, error, run } = useTask()
const shown = computed(() => places.value.filter((p) => kind.value === 'stock' || p.kind !== 'warehouse'))
const ready = computed(() => !!file.value && (kind.value === 'parts' || !!orgId.value))

void run(async () => {
  places.value = await api.get('/stock/places')
})
watch(orgId, () => (result.value = undefined))
watch(kind, () => {
  orgId.value = 0
  error.value = ''
  clear()
})
function clear() {
  file.value = result.value = undefined
  if (input.value) input.value.value = ''
}
function choose(e: Event) {
  file.value = (e.target as HTMLInputElement).files?.[0]
  result.value = undefined
  error.value = ''
}
const send = (save: boolean) =>
  run(async () => {
    const form = new FormData()
    form.append('org_id', String(orgId.value))
    if (save) form.append('save', '1')
    form.append('file', file.value!)
    result.value = await api.post<ImportResult>('/imports/' + kind.value, form)
  })
// "code" is the part code in these files.
const column = (field: string) => (field === 'code' ? t('field.part_code') : te('field.' + field) ? t('field.' + field) : field)
</script>

<template>
  <div class="head"><h1>{{ t('menu.imports') }}</h1></div>
  <div class="row" style="margin-bottom: 16px"><button v-for="k in kinds" :key="k" :aria-pressed="kind === k" :class="{ main: kind === k }" :disabled="busy" @click="kind = k">{{ t('import.' + k) }}</button></div>
  <div class="card stack" style="max-width: 860px">
    <p style="margin: 0">{{ t('import.' + kind + 'Hint') }}</p>
    <div><a class="button" :href="`/api/imports/${kind}/template`" download>{{ t('import.template') }}</a></div>
    <label v-if="kind !== 'parts'">{{ t(kind === 'stock' ? 'field.place' : 'field.org_id') }}<select v-model="orgId" :disabled="busy"><option :value="0" disabled>{{ t('choose') }}</option><option v-for="p in shown" :key="p.id" :value="p.id">{{ named(p) }}</option></select></label>
    <label>{{ t('import.file') }}<input ref="input" type="file" accept=".xlsx" :disabled="busy" @change="choose" /></label>
    <div v-if="error" class="error" role="alert">{{ error }}</div>
    <template v-if="result">
      <div v-if="result.saved" class="note" role="status">{{ t('import.done', { n: result.rows }) }}</div>
      <div v-else-if="!result.problems.length" class="note" role="status">{{ t('import.ok', { n: result.rows }) }}</div>
      <template v-else>
        <div class="error" role="alert">{{ t('import.bad') }}</div>
        <table>
          <thead><tr><th>{{ t('field.line') }}</th><th>{{ t('field.problem') }}</th></tr></thead>
          <tbody><tr v-for="(p, i) in result.problems" :key="i"><td>{{ p.line }}</td><td>{{ p.field ? column(p.field) + ': ' : '' }}{{ codeText(p.code) }}</td></tr></tbody>
        </table>
        <p v-if="result.more" class="hint">{{ t('import.more') }}</p>
      </template>
    </template>
    <span v-if="!result?.saved" class="row">
      <button v-if="result && !result.problems.length" class="main" :disabled="busy" @click="send(true)">{{ t('import.save', { n: result.rows }) }}</button>
      <button v-else :class="{ main: !result }" :disabled="busy || !ready" @click="send(false)">{{ t('import.check') }}</button>
    </span>
    <span v-else><button @click="clear">{{ t('import.another') }}</button></span>
  </div>
</template>
