<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Figures } from './figures'

// One line for each KOL or each period, and above them all of them together. grades: only from the admin. They must not
// be imported here: that would put them into the script of the KOL back office.
type Row = Figures & { name: string; to?: string }
const { rows, grades } = defineProps<{ rows: Row[]; first: string; grades?: { name: string }[] }>()

type Column = { name: string; of: (f: Figures) => number | null; percent?: boolean }
const columns = computed<Column[]>(() => [
  { name: '发帖', of: f => f.posts },
  { name: '通过率', of: f => (f.passed + f.rejected ? f.passed / (f.passed + f.rejected) : null), percent: true },
  { name: '通过', of: f => f.passed },
  ...(grades ?? []).map((g, i): Column => ({ name: g.name, of: f => f.grades![i] })),
  { name: '不通过', of: f => f.rejected },
  { name: '待审', of: f => f.posts - f.passed - f.rejected },
  { name: '新增粉丝', of: f => f.fans },
  { name: '被保存', of: f => f.saves },
])
const show = (c: Column, f: Figures) => {
  const n = c.of(f)
  return n === null ? '–' : c.percent ? `${Math.round(n * 100)}%` : n.toLocaleString()
}

const sum = (of: (f: Figures) => number) => rows.reduce((n, f) => n + of(f), 0)
const total = computed<Row>(() => ({
  name: '合计', posts: sum(f => f.posts), passed: sum(f => f.passed), rejected: sum(f => f.rejected), fans: sum(f => f.fans),
  saves: sum(f => f.saves), grades: grades?.map((_, i) => sum(f => f.grades![i])),
}))

// A click on a column puts its highest number on top, a second click gives the first order back.
const by = ref<string>()
const sorted = computed(() => {
  const column = columns.value.find(c => c.name === by.value)
  return column ? rows.toSorted((a, b) => (column.of(b) ?? -1) - (column.of(a) ?? -1)) : rows
})
</script>

<template>
  <div class="scroll"><table class="figures">
    <tr>
      <th>{{ first }}</th>
      <th v-for="c in columns" :key="c.name" :aria-sort="by === c.name ? 'descending' : undefined">
        <button class="quiet" @click="by = by === c.name ? undefined : c.name">{{ c.name }}{{ by === c.name ? ' ↓' : '' }}</button>
      </th>
    </tr>
    <tr v-for="row in [total, ...sorted]" :key="row.name" :class="{ total: row === total }">
      <td><RouterLink v-if="row.to" :to="row.to">{{ row.name }}</RouterLink><template v-else>{{ row.name }}</template></td>
      <td v-for="c in columns" :key="c.name">{{ show(c, row) }}</td>
    </tr>
  </table></div>
  <p class="muted">
    发帖：这段时间里第一次提交的帖子，编辑和加视频不算。通过和不通过：这些帖子现在的结果，事后下架会改动它提交那天的数字。
    通过率 = 通过 ÷（通过 + 不通过），待审的不算。北京时间，一周从周一开始。
  </p>
</template>

<style>
.figures th:not(:first-child), .figures td:not(:first-child) { text-align: right; }
.figures th button.quiet { font-size: 13px; text-decoration: none; }
.figures .total td { font-weight: 600; }
</style>
