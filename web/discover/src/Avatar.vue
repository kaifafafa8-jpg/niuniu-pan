<script setup lang="ts">
import type { Kol } from './api'

defineProps<{ kol: Kol }>()
</script>

<template>
  <img v-if="kol.avatar_url" class="avatar" v-picture="kol.avatar_url" alt="" />
  <span v-else class="avatar" aria-hidden="true">{{ [...kol.name][0] }}</span>
</template>

<style>
.avatar {
  --size: 40px;
  display: flex; align-items: center; justify-content: center; width: var(--size); height: var(--size);
  border-radius: 50%; object-fit: cover; background: #e9e5da; color: var(--muted); font: 600 calc(var(--size) * .42)/1 var(--serif);
}
</style>
