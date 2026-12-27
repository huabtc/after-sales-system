<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Role, type Unit, type User } from '../api'
import { named } from '../i18n'
import { can, maker, session } from '../session'
import { treeOf } from '../tree'
import { useTask } from '../useTask'

const { t } = useI18n()
const tab = ref<'staff' | 'maker'>(can('user.manage') ? 'staff' : 'maker')
const users = ref<User[]>([])
const roles = ref<Role[]>([])
const units = ref<Unit[]>([])
const editing = ref<User>()
const cleared = ref('')
const temporary = ref<{ login: string; password: string }>()
const { busy, error, run } = useTask()
const f = reactive({ login: '', name: '', maker_id: null as number | null, active: true, assignments: [] as { role_id: number; org_id: number | null }[] })

const load = async () => {
  users.value = await api.get('/users')
}
void run(async () => {
  await load()
  roles.value = await api.get('/roles')
  units.value = await api.get('/orgs?for=user.manage')
})
const shown = computed(() => users.value.filter((u) => (u.maker_id !== null) === (tab.value === 'maker')))
const choices = computed(() => roles.value.filter((r) => r.kind === tab.value))
const tree = computed(() => treeOf(units.value).filter((n) => n.unit.active || f.assignments.some((a) => a.org_id === n.unit.id)))
const roleName = (id: number) => named(roles.value.find((r) => r.id === id))
const unitName = (id: number | null) => named(units.value.find((u) => u.id === id))
const empty = () => ({ role_id: 0, org_id: tab.value === 'maker' ? null : 0 })

function open(u?: User) {
  error.value = ''
  temporary.value = undefined
  cleared.value = ''
  editing.value = u ?? { id: 0, login: '', name: '', maker_id: null, active: true, two_step: false, assignments: [empty()] }
  const { login, name, maker_id, active, assignments } = editing.value
  Object.assign(f, { login, name, maker_id, active, assignments: assignments.map((a) => ({ ...a })) })
}
function show(kind: 'staff' | 'maker') {
  tab.value = kind
  editing.value = temporary.value = undefined
  cleared.value = ''
}
const save = () =>
  run(async () => {
    if (editing.value!.id) await api.put('/users/' + editing.value!.id, f)
    else {
      const made = await api.post<{ password: string }>('/users', f)
      temporary.value = { login: f.login.trim().toLowerCase(), password: made.password }
    }
    editing.value = undefined
    await load()
  })
const reset = () =>
  run(async () => {
    const made = await api.post<{ password: string }>(`/users/${editing.value!.id}/password`)
    temporary.value = { login: editing.value!.login, password: made.password }
    editing.value = undefined
  })
const clearTwoStep = () =>
  run(async () => {
    await api.post(`/users/${editing.value!.id}/two-step/reset`)
    cleared.value = editing.value!.login
    editing.value = undefined
    await load()
  })
const complete = computed(() => f.assignments.length > 0 && f.assignments.every((a) => a.role_id && a.org_id !== 0) && (tab.value === 'staff' || !!f.maker_id))
</script>

<template>
  <div class="head">
    <h1>{{ t('menu.users') }}</h1>
    <button class="main" @click="open()">{{ t('add') }}</button>
  </div>
  <div v-if="can('user.manage') && can('maker.manage')" class="row" style="margin-bottom: 16px">
    <button :aria-pressed="tab === 'staff'" :class="{ main: tab === 'staff' }" @click="show('staff')">{{ t('user.staff') }}</button>
    <button :aria-pressed="tab === 'maker'" :class="{ main: tab === 'maker' }" @click="show('maker')">{{ t('user.makers') }}</button>
  </div>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div v-if="temporary" class="note" role="status" style="margin-bottom: 16px">
    <p>{{ t('field.login') }}: <strong>{{ temporary.login }}</strong><br />{{ t('user.temp') }}: <strong>{{ temporary.password }}</strong></p>
    {{ t('user.tempHint') }}
  </div>
  <div v-if="cleared" class="note" role="status" style="margin-bottom: 16px">{{ t('user.cleared', { login: cleared }) }}</div>
  <div :class="{ split: editing }">
    <div class="table">
      <table>
        <thead><tr><th>{{ t('field.login') }}</th><th>{{ t('field.person') }}</th><th v-if="tab === 'maker'">{{ t('field.maker_id') }}</th><th>{{ t('field.assignments') }}</th><th>{{ t('user.twoStep') }}</th><th>{{ t('field.status') }}</th></tr></thead>
        <tbody>
          <tr v-for="u in shown" :key="u.id" :class="{ on: u.id === editing?.id }">
            <td><button v-if="u.id !== session.me?.id" class="link" @click="open(u)">{{ u.login }}</button><template v-else>{{ u.login }}</template></td>
            <td>{{ u.name }}</td><td v-if="tab === 'maker'">{{ named(maker(u.maker_id)) }}</td>
            <td><div v-for="(a, i) in u.assignments" :key="i">{{ roleName(a.role_id) }}<template v-if="a.org_id"> · {{ unitName(a.org_id) }}</template></div></td>
            <td>{{ t(u.two_step ? 'user.on' : 'user.off') }}</td>
            <td><span class="tag" :class="{ good: u.active }">{{ t(u.active ? 'active' : 'inactive') }}</span></td>
          </tr>
        </tbody>
      </table>
      <div v-if="!shown.length" class="empty">{{ t('none') }}</div>
    </div>
    <form v-if="editing" class="card stack" @submit.prevent="save">
      <h2 style="margin: 0">{{ editing.id ? editing.login : t('add') }}</h2>
      <label>{{ t('field.login') }}<input v-model="f.login" autocomplete="off" autocapitalize="none" required /></label>
      <label>{{ t('field.person') }}<input v-model="f.name" autocomplete="off" required /></label>
      <label v-if="tab === 'maker'">{{ t('field.maker_id') }}<select v-model="f.maker_id" required :disabled="!!editing.id"><option :value="null" disabled>{{ t('choose') }}</option><option v-for="m in session.catalog.makers" :key="m.id" :value="m.id">{{ named(m) }}</option></select></label>
      <fieldset v-for="(a, i) in f.assignments" :key="i">
        <label>{{ t('field.role') }}<select v-model="a.role_id" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="r in choices" :key="r.id" :value="r.id">{{ named(r) }}</option></select></label>
        <label v-if="tab === 'staff'">{{ t('field.scope') }}<select v-model="a.org_id" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="n in tree" :key="n.unit.id" :value="n.unit.id">{{ '　'.repeat(n.depth) }}{{ named(n.unit) }}</option></select></label>
        <button v-if="f.assignments.length > 1" type="button" class="link" @click="f.assignments.splice(i, 1)">{{ t('close') }}</button>
      </fieldset>
      <button v-if="tab === 'staff'" type="button" @click="f.assignments.push(empty())">{{ t('user.addRole') }}</button>
      <label class="check"><input v-model="f.active" type="checkbox" />{{ t('active') }}</label>
      <span class="row"><button class="main" :disabled="busy || !complete">{{ t('save') }}</button><button type="button" @click="editing = undefined">{{ t('cancel') }}</button><button v-if="editing.id" type="button" :disabled="busy" @click="reset">{{ t('user.reset') }}</button><button v-if="editing.two_step" type="button" :disabled="busy" @click="clearTwoStep">{{ t('user.clearTwoStep') }}</button></span>
    </form>
  </div>
</template>

<style scoped>
fieldset { display: grid; gap: 12px; margin: 0; padding: 12px; border: 1px solid var(--line); border-radius: 6px; min-width: 0; }
</style>
