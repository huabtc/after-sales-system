<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api, ApiError } from '../api'
import { loadSession } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const router = useRouter()
const login = ref('')
const password = ref('')
const code = ref('')
const askCode = ref(false)
const field = ref<HTMLInputElement>()
const { busy, error, run } = useTask()

const submit = () =>
  run(async () => {
    try {
      await api.post('/login', { login: login.value, password: password.value, code: code.value })
    } catch (e) {
      if (!(e instanceof ApiError) || e.code !== 'code_required') throw e
      askCode.value = true
      await nextTick()
      field.value?.focus()
      return
    }
    await loadSession()
    await router.push('/')
  })
</script>

<template>
  <form class="card stack" @submit.prevent="submit">
    <h1>{{ t('app') }}</h1>
    <label>{{ t('field.login') }}<input v-model="login" autocomplete="username" autocapitalize="none" required /></label>
    <label>{{ t('field.password') }}<input v-model="password" type="password" autocomplete="current-password" required /></label>
    <label v-if="askCode">{{ t('field.signCode') }}<input ref="field" v-model="code" autocomplete="one-time-code" autocapitalize="characters" required /></label>
    <div v-if="error" class="error" role="alert">{{ error }}</div>
    <button class="main" :disabled="busy">{{ t('login') }}</button>
  </form>
</template>
