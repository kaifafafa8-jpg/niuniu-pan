<script setup lang="ts">
import { computed } from 'vue'
import { kinds, type Kind } from '../../shared/kinds'
import { today } from '../queue'
import Tally from './Tally.vue'

// What this reviewer has judged today: how many in the bar at the top, and with which verdicts in the table under it.
const names = Object.keys(kinds) as Kind[]
const all = computed(() => names.reduce((sum, k) => sum + today.value[k][0], 0))
</script>

<template>
  <div class="today" tabindex="0">
    <span>我今天已审 {{ all }}：<template v-for="(k, i) in names" :key="k">{{ i ? ' · ' : '' }}{{ kinds[k] }} {{ today[k][0] }}</template> <small>▾</small></span>
    <div class="drop"><Tally title="我今天审的" :n="today" /></div>
  </div>
</template>

<style>
.today { position: relative; margin-left: auto; line-height: 46px; font-variant-numeric: tabular-nums; cursor: default; }
.today > span small { color: var(--muted); }
.today .drop { display: none; position: absolute; z-index: 5; top: 44px; right: 0; width: 440px; padding: 12px 18px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); box-shadow: 0 6px 24px rgba(31, 30, 29, .12); }
.today:hover .drop, .today:focus .drop { display: block; }
</style>
