<script setup lang="ts">
// A video's cover at the drive's 16:9, or the placeholder users see when there is none.
defineProps<{ url: string | null; small?: boolean }>()
</script>

<template>
  <div class="cover" :class="{ small }">
    <img v-if="url" :src="url" alt="封面" loading="lazy" />
    <svg v-else viewBox="0 0 10 10" width="12" height="12" aria-label="无封面"><path d="M2.5 1.5l6 3.5-6 3.5z" fill="currentColor" /></svg>
  </div>
</template>
