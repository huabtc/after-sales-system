<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { PAGE_SIZE } from '../api'

defineProps<{ total: number }>()
const page = defineModel<number>({ required: true })
const { t } = useI18n()
</script>

<template>
  <div class="row" style="margin-top: 12px">
    <span class="hint">{{ t('total', { n: total }) }}</span>
    <template v-if="total > PAGE_SIZE">
      <button :disabled="page <= 1" @click="page--">{{ t('prev') }}</button>
      <span>{{ page }} / {{ Math.ceil(total / PAGE_SIZE) }}</span>
      <button :disabled="page * PAGE_SIZE >= total" @click="page++">{{ t('next') }}</button>
    </template>
  </div>
</template>
