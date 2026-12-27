<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const props = defineProps<{ value: string; prefix?: string }>()
const { t } = useI18n()
const tones: Record<string, string> = {
  new: 'wait', received: 'wait', quote: 'wait', qc: 'wait', ready: 'wait', requested: 'wait', review: 'wait', judge: 'wait', supplier: 'busy', refurb: 'busy', scrap: 'wait', stocked: 'good', claimed: 'good', scrapped: '', disposed: 'good',
  assigned: 'busy', transit: 'busy', repair: 'busy', approved: 'good', shipped: 'good', done: 'good', rejected: 'bad', cancelled: '',
}
</script>

<template>
  <span class="tag" :class="tones[props.value]">{{ t((prefix ?? 'status') + '.' + value) }}</span>
</template>
