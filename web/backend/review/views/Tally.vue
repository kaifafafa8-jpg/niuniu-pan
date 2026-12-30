<script setup lang="ts">
import { computed } from 'vue'
import { gradeName } from '../../shared/grades'
import { kinds, type Kind } from '../../shared/kinds'
import type { Tally } from '../types'

// The one table of numbers, for what the reviewer has judged today and for what a KOL has posted on a day. Every share is of
// the posts of its own row, rounded by itself. here: the kind of the post beside it.
const { n } = defineProps<{ title: string; n: Tally; here?: Kind }>()
const names = Object.keys(kinds) as Kind[]
const rows = computed(() => {
  const all = [0, 1, 2, 3, 4].map(i => names.reduce((sum, k) => sum + n[k][i], 0))
  return [{ kind: undefined, name: '总共', n: all }, ...names.map(kind => ({ kind, name: kinds[kind], n: n[kind] }))]
    .map(({ n: [posts, no, top, mid, npc], ...r }) => ({ ...r, posts, cells: [top + mid, top, mid, npc, no].map(n => ({ n, share: posts ? `${Math.round((n / posts) * 100)}%` : '' })) }))
})
</script>

<template>
  <table class="tally">
    <tr><th>{{ title }}</th><th>发帖</th><th>进推荐</th><th v-for="g in [1, 2, 3, 0]" :key="g">{{ gradeName(g) }}</th></tr>
    <tr v-for="r in rows" :key="r.name" :class="{ here: here && r.kind === here }">
      <td>{{ r.name }}</td><td :class="{ zero: !r.posts }">{{ r.posts }}</td>
      <td v-for="(c, i) in r.cells" :key="i" :class="{ zero: !c.n }">{{ c.n }}<small>{{ c.share }}</small></td>
    </tr>
  </table>
</template>

<style>
table.tally { width: 100%; margin: 0; border-collapse: collapse; font-size: 14px; line-height: 1.35; font-variant-numeric: tabular-nums; }
.tally th, .tally td { padding: 4px 0; border: none; text-align: right; vertical-align: top; white-space: nowrap; }
.tally th { font-size: 12px; }
.tally th:first-child, .tally td:first-child { text-align: left; }
.tally small { display: block; min-height: 15px; color: var(--muted); font-size: 11px; }
.tally tr:hover td { background: none; }
.tally tr:nth-child(2) td { padding-bottom: 6px; border-bottom: 1px solid var(--line); font-weight: 600; }
.tally tr:nth-child(3) td { padding-top: 8px; }
.tally tr:nth-child(2) small { font-weight: 400; }
.tally .here td:first-child { font-weight: 600; }
.tally .zero, .tally .zero small { color: #b9b6aa; }
</style>
