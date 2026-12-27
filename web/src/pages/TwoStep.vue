<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api } from '../api'
import QrCode from '../components/QrCode.vue'
import { loadSession, session } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const router = useRouter()
const password = ref('')
const code = ref('')
const secret = ref<{ key: string; uri: string }>()
const recovery = ref<string[]>()
const { busy, error, run } = useTask()

const start = () =>
  run(async () => {
    secret.value = await api.post('/me/two-step', { password: password.value, code: code.value })
    password.value = code.value = ''
  })
const confirm = () =>
  run(async () => {
    const done = await api.post<{ recovery_codes: string[] }>('/me/two-step/confirm', { code: code.value })
    recovery.value = done.recovery_codes
  })
const finish = () =>
  run(async () => {
    await loadSession()
    await router.push('/')
  })
</script>

<template>
  <div class="card stack" style="max-width: 420px">
    <h1>{{ t('twoStep.title') }}</h1>
    <template v-if="recovery">
      <p>{{ t('twoStep.recovery') }}</p>
      <ul class="codes"><li v-for="c in recovery" :key="c">{{ c }}</li></ul>
      <div v-if="error" class="error" role="alert">{{ error }}</div>
      <button class="main" :disabled="busy" @click="finish">{{ t('twoStep.saved') }}</button>
    </template>
    <form v-else-if="secret" class="stack" @submit.prevent="confirm">
      <p>{{ t('twoStep.scan') }}</p>
      <QrCode :text="secret.uri" :label="t('twoStep.qr')" />
      <p>{{ t('twoStep.key') }}<br /><strong class="key">{{ secret.key.match(/.{1,4}/g)!.join(' ') }}</strong></p>
      <label>{{ t('field.code6') }}<input v-model="code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" required /></label>
      <div v-if="error" class="error" role="alert">{{ error }}</div>
      <button class="main" :disabled="busy">{{ t('twoStep.confirm') }}</button>
    </form>
    <form v-else class="stack" @submit.prevent="start">
      <div v-if="session.me?.needs_two_step" class="note">{{ t('twoStep.first') }}</div>
      <p>{{ t(session.me?.two_step ? 'twoStep.on' : 'twoStep.intro') }}</p>
      <input type="text" autocomplete="username" :value="session.me?.login" hidden />
      <label>{{ t('field.password') }}<input v-model="password" type="password" autocomplete="current-password" required /></label>
      <label v-if="session.me?.two_step">{{ t('twoStep.current') }}<input v-model="code" autocomplete="one-time-code" required /></label>
      <div v-if="error" class="error" role="alert">{{ error }}</div>
      <button class="main" :disabled="busy">{{ t('twoStep.start') }}</button>
    </form>
  </div>
</template>

<style scoped>
p { margin: 0; }
.key { overflow-wrap: anywhere; }
.codes { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; margin: 0; padding: 0; list-style: none; font: 600 17px ui-monospace, monospace; }
</style>
