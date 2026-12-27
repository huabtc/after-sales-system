<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { loadSession } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const router = useRouter()
const login = ref('')
const password = ref('')
const { busy, error, run } = useTask()

const submit = () =>
  run(async () => {
    await api.post('/login', { login: login.value, password: password.value })
    await loadSession()
    await router.push('/')
  })
</script>

<template>
  <form class="card stack" @submit.prevent="submit">
    <h1>{{ t('app') }}</h1>
    <label>{{ t('field.login') }}<input v-model="login" autocomplete="username" autocapitalize="none" required /></label>
    <label>{{ t('field.password') }}<input v-model="password" type="password" autocomplete="current-password" required /></label>
    <div v-if="error" class="error" role="alert">{{ error }}</div>
    <button class="main" :disabled="busy">{{ t('login') }}</button>
  </form>
</template>
