<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Page, type Part } from '../api'
import { errorText, named } from '../i18n'

const props = defineProps<{ kind?: string }>()
const emit = defineEmits<{ pick: [part: Part] }>()
const { t } = useI18n()
const q = ref('')
const found = ref<Part[]>()
const error = ref('')
let timer = 0
let asked = 0

watch(q, (text) => {
  clearTimeout(timer)
  const turn = ++asked // an older, slower answer must not replace a newer one
  if (!text.trim()) return void (found.value = undefined)
  timer = window.setTimeout(async () => {
    try {
      const page = await api.get<Page<Part>>(`/parts?${new URLSearchParams({ q: text, active: '1', kind: props.kind ?? '' })}`)
      if (turn === asked) [found.value, error.value] = [page.items.slice(0, 8), '']
    } catch (e) {
      error.value = errorText(e)
    }
  }, 250)
})
function pick(p: Part) {
  emit('pick', p)
  q.value = ''
}
</script>

<template>
  <div>
    <label>{{ t('stock.find') }}<input v-model="q" type="search" autocomplete="off" @keydown.enter.prevent="found?.[0] && pick(found[0])" /></label>
    <div v-if="error" class="error" role="alert">{{ error }}</div>
    <ul v-if="found?.length">
      <li v-for="p in found" :key="p.id"><button type="button" @click="pick(p)">{{ p.code }} · {{ named(p) }}</button></li>
    </ul>
    <p v-else-if="found" class="hint" style="margin: 6px 0 0">{{ t('stock.noPart') }}</p>
  </div>
</template>

<style scoped>
ul { list-style: none; margin: 4px 0 0; padding: 0; border: 1px solid var(--line); border-radius: 6px; overflow: hidden; }
button { width: 100%; border: 0; border-radius: 0; justify-content: flex-start; font-weight: 400; white-space: normal; text-align: left; }
button:hover:not(:disabled) { background: var(--pick); }
</style>
