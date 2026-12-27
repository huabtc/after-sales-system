<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Unit } from '../api'
import { named } from '../i18n'
import { treeOf } from '../tree'
import { useTask } from '../useTask'

const { t } = useI18n()
const kinds = ['region', 'country', 'center', 'warehouse', 'team', 'partner']
const units = ref<Unit[]>([])
const tree = computed(() => treeOf(units.value))
const selected = ref<Unit>()
const mode = ref<'edit' | 'add' | 'move'>('edit')
const f = reactive({ kind: 'center', name: '', name_en: '', country: '', timezone: '', active: true })
const parentId = ref(0)
const { busy, error, run } = useTask()

const load = async () => {
  units.value = await api.get('/orgs?for=org.manage')
}
void run(load)

function open(u: Unit, m: typeof mode.value) {
  selected.value = u
  mode.value = m
  error.value = ''
  parentId.value = 0
  Object.assign(f, m === 'edit' ? { ...u, country: u.country ?? '', timezone: u.timezone ?? '' } : { kind: 'center', name: '', name_en: '', country: '', timezone: '', active: true })
}
const save = () =>
  run(async () => {
    const u = selected.value!
    const body = { kind: f.kind, name: f.name, name_en: f.name_en, country: f.country.toUpperCase(), timezone: f.timezone, active: f.active }
    if (mode.value === 'add') await api.post('/orgs', { ...body, parent_id: u.id })
    else if (mode.value === 'edit') await api.put('/orgs/' + u.id, body)
    else await api.post(`/orgs/${u.id}/move`, { parent_id: parentId.value })
    await load()
    selected.value = undefined
  })
const targets = computed(() => tree.value.filter((n) => !n.unit.path.includes(selected.value!.id) && n.unit.active && n.unit.id !== selected.value!.parent_id))
const topLevel = (u: Unit) => u.parent_id === null
</script>

<template>
  <div class="head"><h1>{{ t('menu.orgs') }}</h1></div>
  <p class="hint">{{ t('org.hint') }}</p>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div :class="{ split: selected }">
    <ul class="card">
      <li v-for="n in tree" :key="n.unit.id" :class="{ on: n.unit.id === selected?.id }" :style="{ paddingLeft: Math.min(n.depth, 12) * 24 + 8 + 'px' }">
        <span class="name"><strong>{{ named(n.unit) }}</strong> <span class="hint">{{ t('kind.' + n.unit.kind) }}</span> <span v-if="!n.unit.active" class="tag">{{ t('inactive') }}</span></span>
        <span class="row">
          <button class="link" @click="open(n.unit, 'edit')">{{ t('edit') }}</button>
          <button v-if="n.unit.active" class="link" @click="open(n.unit, 'add')">{{ t('org.addUnder') }}</button>
          <button v-if="!topLevel(n.unit)" class="link" @click="open(n.unit, 'move')">{{ t('org.move') }}</button>
        </span>
      </li>
    </ul>
    <form v-if="selected" class="card stack" @submit.prevent="save">
      <h2 style="margin: 0">{{ t(mode === 'add' ? 'org.addUnder' : mode === 'move' ? 'org.move' : 'edit') }}: {{ named(selected) }}</h2>
      <label v-if="mode === 'move'">{{ t('org.moveTo') }}<select v-model.number="parentId" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="n in targets" :key="n.unit.id" :value="n.unit.id">{{ '　'.repeat(n.depth) }}{{ named(n.unit) }}</option></select></label>
      <template v-else>
        <label>{{ t('field.name') }}<input v-model="f.name" required /></label>
        <label>{{ t('field.name_en') }} ({{ t('optional') }})<input v-model="f.name_en" /></label>
        <label v-if="f.kind !== 'hq'">{{ t('field.kind') }}<select v-model="f.kind"><option v-for="k in kinds" :key="k" :value="k">{{ t('kind.' + k) }}</option></select></label>
        <label>{{ t('field.country') }}<input v-model="f.country" maxlength="2" :placeholder="t('org.inherit')" /></label>
        <label>{{ t('field.timezone') }}<input v-model="f.timezone" :placeholder="t('org.inherit')" /></label>
        <label v-if="mode === 'edit' && !topLevel(selected)" class="check"><input v-model="f.active" type="checkbox" />{{ t('active') }}</label>
      </template>
      <span class="row"><button class="main" :disabled="busy || (mode === 'move' && !parentId)">{{ t('save') }}</button><button type="button" @click="selected = undefined">{{ t('cancel') }}</button></span>
    </form>
  </div>
</template>

<style scoped>
ul { list-style: none; margin: 0; padding: 8px; overflow-x: auto; }
li { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 6px 16px; align-items: center; min-height: 46px; padding-right: 10px; border-bottom: 1px solid #e6eae9; }
li:last-child { border-bottom: 0; }
li.on { background: var(--pick); }
</style>
