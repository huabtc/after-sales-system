<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Photo } from '../api'

defineProps<{ photos: Photo[] }>()
const { t } = useI18n()
</script>

<template>
  <div class="photos">
    <a v-for="p in photos" :key="p.id" :href="'/api/photos/' + p.id" target="_blank" rel="noopener">
      <img :src="'/api/photos/' + p.id" :alt="t('stage.' + p.stage) + ' ' + p.caption" loading="lazy" />
      <span>{{ t('stage.' + p.stage) }} · {{ p.id }}</span>
    </a>
  </div>
</template>

<style scoped>
.photos { display: grid; grid-template-columns: repeat(auto-fill, minmax(130px, 1fr)); gap: 12px; }
img { display: block; width: 100%; aspect-ratio: 4 / 3; object-fit: cover; border-radius: 6px; background: #e6eae9; }
span { font-size: 14px; }
</style>
