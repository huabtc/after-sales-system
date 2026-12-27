<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { loadSession, session } from '../session'
import { useTask } from '../useTask'

const { t } = useI18n()
const router = useRouter()
const current = ref('')
const fresh = ref('')
const { busy, error, run } = useTask()

const submit = () =>
  run(async () => {
    await api.post('/me/password', { current: current.value, new: fresh.value })
    await loadSession()
    await router.push('/')
  })
</script>

<template>
  <form class="card stack" style="max-width: 420px" @submit.prevent="submit">
    <h1>{{ t('password_.title') }}</h1>
    <div v-if="session.me?.must_change_password" class="note">{{ t('password_.first') }}</div>
    <input type="text" autocomplete="username" :value="session.me?.login" hidden />
    <label>{{ t('field.current') }}<input v-model="current" type="password" autocomplete="current-password" required /></label>
    <label>{{ t('field.new') }}<input v-model="fresh" type="password" autocomplete="new-password" minlength="10" required /></label>
    <div v-if="error" class="error" role="alert">{{ error }}</div>
    <button class="main" :disabled="busy">{{ t('save') }}</button>
  </form>
</template>
