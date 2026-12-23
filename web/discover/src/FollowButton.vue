<script setup lang="ts">
import { computed } from 'vue'
import { follow, followed, follows, type Kol } from './api'

const props = defineProps<{ kol: Kol }>()
const on = computed(() => follows(props.kol.id))
</script>

<template>
  <button v-if="followed" class="follow" :class="{ on }" @click="follow(kol, !on)">{{ on ? '已关注' : '关注' }}</button>
</template>

<style>
.follow { position: relative; flex: none; height: 28px; padding: 0 12px; border-color: var(--ink); border-radius: 14px; background: none; font-size: 13px; font-weight: 600; line-height: 1; }
/* 44px high for a finger. */
.follow::after { content: ''; position: absolute; inset: -9px -8px; }
.follow.on { border-color: var(--line); color: var(--muted); font-weight: 400; }
</style>
