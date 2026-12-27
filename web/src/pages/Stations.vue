<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Station } from '../api'
import { dateTime, named } from '../i18n'
import { useTask } from '../useTask'

const { t } = useI18n()
const list = ref<Station[]>()
const centers = ref<{ id: number; name: string; name_en: string }[]>([])
const f = reactive({ org_id: 0, name: '', login: '' })
const token = ref('')
const { busy, error, run } = useTask()
const ready = computed(() => f.org_id && f.name.trim() && f.login.trim())

const fetchList = async () => {
  ;[list.value, centers.value] = await Promise.all([api.get<Station[]>('/stations'), api.get<typeof centers.value>('/returns/centers')])
}
void run(fetchList)
const add = () =>
  run(async () => {
    token.value = (await api.post<{ token: string }>('/stations', f)).token
    Object.assign(f, { org_id: 0, name: '', login: '' })
    await fetchList()
  })
const set = (s: Station) =>
  run(async () => {
    await api.put(`/stations/${s.id}`, { active: !s.active })
    await fetchList()
  })
</script>

<template>
  <div class="head"><h1>{{ t('menu.stations') }}</h1></div>
  <p class="hint">{{ t('station.hint') }}</p>
  <div v-if="error" class="error" role="alert" style="margin-bottom: 16px">{{ error }}</div>
  <div v-if="token" class="note" style="margin-bottom: 16px">
    <strong>{{ t('station.token') }}</strong>
    <p style="margin: 6px 0; font-family: monospace; font-size: 20px; overflow-wrap: anywhere">{{ token }}</p>
    <button @click="token = ''">{{ t('station.copied') }}</button>
  </div>
  <div class="split">
    <div v-if="list" class="table">
      <table>
        <thead><tr><th>{{ t('field.name') }}</th><th>{{ t('field.org_id') }}</th><th>{{ t('station.person') }}</th><th>{{ t('station.seen') }}</th><th></th></tr></thead>
        <tbody>
          <tr v-for="s in list" :key="s.id">
            <td>{{ s.name }}</td><td>{{ s.org_name }}</td><td>{{ s.person }}</td><td>{{ s.last_seen ? dateTime(s.last_seen) : '-' }}</td>
            <td><button :disabled="busy" @click="set(s)">{{ t(s.active ? 'station.off' : 'station.on') }}</button></td>
          </tr>
        </tbody>
      </table>
      <div v-if="!list.length" class="empty">{{ t('none') }}</div>
    </div>
    <form class="card stack" @submit.prevent="add">
      <h2 style="margin: 0">{{ t('add') }}</h2>
      <label>{{ t('field.org_id') }}<select v-model.number="f.org_id" required><option :value="0" disabled>{{ t('choose') }}</option><option v-for="c in centers" :key="c.id" :value="c.id">{{ named(c) }}</option></select></label>
      <label>{{ t('field.name') }}<input v-model="f.name" required /></label>
      <label>{{ t('station.login') }}<input v-model="f.login" required autocapitalize="none" autocomplete="off" /></label>
      <button class="main" :disabled="busy || !ready">{{ t('save') }}</button>
    </form>
  </div>
</template>
