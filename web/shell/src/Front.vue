<script setup lang="ts">
import { folderIcon } from './ui'

// The cover of a folder: the one of the first file that has one. down: taken down since, and nothing of it may be shown.
defineProps<{ cover: string | null; down?: boolean }>()
</script>

<template>
  <div class="front">
    <img v-if="cover" v-picture="cover" alt="" />
    <span v-else-if="down">已下架</span>
    <svg v-else class="icon" viewBox="0 0 24 24" aria-hidden="true"><path :d="folderIcon" /></svg>
  </div>
</template>

<style>
.front { position: relative; display: flex; align-items: center; justify-content: center; aspect-ratio: 1; overflow: hidden; border-radius: 8px; background: #efece4; color: var(--muted); font-size: 13px; }
.front img { position: absolute; width: 100%; height: 100%; object-fit: cover; }
/* A light picture has an edge too. */
.front::after { content: ''; position: absolute; inset: 0; border: 1px solid rgba(31, 30, 29, .08); border-radius: inherit; }
</style>
