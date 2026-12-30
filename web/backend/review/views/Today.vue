<script setup lang="ts">
import { computed } from 'vue'
import { gradeName } from '../../shared/grades'
import { kinds, type Kind } from '../../shared/kinds'
import { today } from '../queue'

// The verdicts that all reviewers have given today, by the kind of the post: how many in the bar at the top, and what they
// were in the table under it.
const names = Object.keys(kinds) as Kind[]
const sum = (n: number[]) => n.reduce((a, b) => a + b)
const all = computed(() => [0, 1, 2, 3].map(g => sum(names.map(k => today.value[k][g]))))
const rows = computed(() => [{ name: '总共', n: all.value }, ...names.map(k => ({ name: kinds[k], n: today.value[k] }))])
// Each share is rounded by itself: together they may come to 99% or 101%.
const share = (n: number[], g: number) => (sum(n) ? `${Math.round((n[g] / sum(n)) * 100)}%` : '')
</script>

<template>
  <div class="today" tabindex="0">
    <span>今天已审 {{ sum(all) }}：<template v-for="(k, i) in names" :key="k">{{ i ? ' · ' : '' }}{{ kinds[k] }} {{ sum(today[k]) }}</template> <small>▾</small></span>
    <table>
      <tr><th></th><th>已审</th><th v-for="g in [1, 2, 3, 0]" :key="g">{{ gradeName(g) }}</th></tr>
      <tr v-for="r in rows" :key="r.name"><td>{{ r.name }}</td><td>{{ sum(r.n) }}</td><td v-for="g in [1, 2, 3, 0]" :key="g">{{ r.n[g] }}<small>{{ share(r.n, g) }}</small></td></tr>
    </table>
  </div>
</template>

<style>
.today { position: relative; margin-left: auto; line-height: 46px; font-variant-numeric: tabular-nums; cursor: default; }
.today small { margin-left: 4px; color: var(--muted); }
.today table { display: none; position: absolute; z-index: 5; top: 44px; right: 0; width: auto; margin: 0; padding: 10px 18px; border: 1px solid var(--line); border-radius: 8px; border-collapse: separate; border-spacing: 0; background: var(--surface); box-shadow: 0 6px 24px rgba(31, 30, 29, .12); line-height: 1.65; }
.today:hover table, .today:focus table { display: table; }
.today th, .today td { padding: 6px 0 6px 28px; border: none; text-align: right; }
.today th:first-child, .today td:first-child { padding-left: 0; text-align: left; }
.today tr:hover td { background: none; }
.today tr:nth-child(2) td { font-weight: 600; }
</style>
