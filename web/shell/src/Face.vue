<script setup lang="ts">
// The picture of a KOL. Without one, the first letter of the name.
defineProps<{ kol: { name: string; avatar_url: string | null } }>()
</script>

<template>
  <span class="face"><img v-if="kol.avatar_url" v-picture="kol.avatar_url" alt="" /><template v-else>{{ [...kol.name][0] }}</template></span>
</template>

<style>
.face { --size: 40px; flex: none; display: flex; align-items: center; justify-content: center; width: var(--size); height: var(--size); overflow: hidden; border-radius: 50%; background: #e9e5da; color: var(--muted); font: 600 calc(var(--size) * .42)/1 var(--serif); }
.face img { width: 100%; height: 100%; object-fit: cover; }
</style>
