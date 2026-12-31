<script setup lang="ts">
import type { Video } from './api'
import Blank from './Blank.vue'
import { duration } from './ui'

// busy: this video was tapped and the server has not answered yet. still: it cannot be played from here.
defineProps<{ video: Video; busy?: boolean; still?: boolean }>()
</script>

<template>
  <div class="cover">
    <img v-if="video.cover_url" v-picture="video.cover_url" alt="" />
    <Blank v-else />
    <span v-if="!still" class="disc" aria-hidden="true"><i :class="busy ? 'spin' : 'tri'" /></span>
    <span v-if="video.duration_sec !== null" class="time">{{ duration(video.duration_sec) }}</span>
  </div>
</template>

<style>
/* --disc is the size of the round play mark; everything inside follows it. */
.cover {
  --disc: 52px;
  position: relative; aspect-ratio: 16 / 9; overflow: hidden; border-radius: 10px;
  border: 1px solid var(--line); background: #efece4;
}
.cover img { position: absolute; width: 100%; height: 100%; object-fit: cover; }
.disc {
  position: absolute; left: 50%; top: 50%; width: var(--disc); height: var(--disc);
  margin: calc(var(--disc) / -2) 0 0 calc(var(--disc) / -2);
  display: flex; align-items: center; justify-content: center; border-radius: 50%; background: rgba(31, 30, 29, .55);
}
.disc .spin { width: calc(var(--disc) * .46); height: calc(var(--disc) * .46); }
.tri {
  margin-left: calc(var(--disc) * .06); border-style: solid; border-color: transparent transparent transparent #fff;
  border-width: calc(var(--disc) * .19) 0 calc(var(--disc) * .19) calc(var(--disc) * .3);
}
.time {
  position: absolute; right: 8px; bottom: 8px; padding: 1px 8px; border-radius: 6px;
  background: rgba(31, 30, 29, .6); color: #fff; font-size: 13px; font-variant-numeric: tabular-nums;
}
</style>
