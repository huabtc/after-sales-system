<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const props = defineProps<{ value: string; prefix?: string }>()
const { t } = useI18n()
const tones: Record<string, string> = {
  new: 'wait', received: 'wait', quote: 'wait', qc: 'wait', ready: 'wait', requested: 'wait', review: 'wait', judge: 'wait', supplier: 'busy', refurb: 'busy', scrap: 'wait', stocked: 'good', claimed: 'good', scrapped: '', disposed: 'good',
  assigned: 'busy', transit: 'busy', repair: 'busy', approved: 'good', shipped: 'good', done: 'good', rejected: 'bad', cancelled: '',
  unclaimed: 'bad', waiting: 'wait', problem: 'bad', forward: 'wait', pending: 'wait', accepted: 'good', 'parcelStatus.received': 'good', 'parcelStatus.closed': 'good',
}
</script>

<template>
  <span class="tag" :class="tones[prefix + '.' + value] ?? tones[props.value]">{{ t((prefix ?? 'status') + '.' + value) }}</span>
</template>
