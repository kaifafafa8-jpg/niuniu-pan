<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { pager } from '../../shared/client'
import { when } from '../../shared/format'
import { gradeName, grades } from '../../shared/grades'
import { kinds, type Kind } from '../../shared/kinds'
import { sent } from '../queue'
import { labels } from '../types'

// post_id and folder: null once the KOL has deleted the post. The verdict stays. label: of a verdict from the desk (action 1).
// grade 0: a no, to the post or to the one video.
type Row = {
  id: string; post_id: string | null; kind: Kind; at: string; by: string; kol: string; text: string; folder: string | null
  action: 1 | 2 | 3 | 4 | 5; label: keyof typeof labels | null; video: string | null; grade: number | null; reason: string | null
  undone: { at: string; by: string } | null
}
const rows = ref<Row[]>([])
// Also in the address, so that the way back from a post leads to the same rows.
const { query } = useRoute()
const router = useRouter()
const q = ref(String(query.q ?? ''))
const results = [['', '全部结果'], ...grades.map(g => [String(g.grade), g.name]), ['0', '不通过、下架']]
const grade = ref(String(query.grade ?? ''))
const { load, error, more, next, again } = pager(() => `/verdicts?${new URLSearchParams({ q: q.value, ...(grade.value && { grade: grade.value }) })}`, rows)
const result = (r: Row) => ({
  1: r.grade ? gradeName(r.grade) : `不通过：${r.reason}`,
  2: `下架：${r.reason}`,
  3: '恢复',
  4: `改为 ${gradeName(r.grade!)}`,
  5: `「${r.video}」${r.reason ? `不通过：${r.reason}` : '放回'}`,
})[r.action]
// A refusal can perhaps be taken back over there, if it is still the last one.
const place = (r: Row) => ({ path: `/posts/${r.post_id}`, query: r.action === 1 && !r.grade ? { verdict: r.id } : {} })
onMounted(() => sent.then(load)) // the one just given at the desk is what somebody comes here to look for
watch([q, grade], () => {
  router.replace({ query: { q: q.value, grade: grade.value } })
  again()
})
</script>

<template>
  <div class="page">
    <h2>已审记录</h2>
    <div class="row">
      <input v-model="q" type="text" placeholder="搜 KOL、正文、文件夹或审核员" style="max-width: 360px" />
      <div class="choices"><button v-for="[key, name] in results" :key="key" :class="{ on: grade === key }" @click="grade = key">{{ name }}</button></div>
    </div>
    <p v-if="error" class="err">{{ error }}</p>
    <div v-if="rows.length" class="scroll"><table>
      <tr><th>时间</th><th>帖子</th><th>KOL</th><th>类型</th><th>提交</th><th>结果</th><th>审核员</th></tr>
      <tr v-for="r in rows" :key="r.id">
        <td>{{ when(r.at) }}</td>
        <td class="line">
          <RouterLink v-if="r.post_id" :to="place(r)">{{ r.text || r.folder || '（没有正文）' }}</RouterLink>
          <template v-else><span class="muted">（KOL 已删除）</span>{{ r.text }}</template>
        </td>
        <td class="name">{{ r.kol }}</td>
        <td><span class="tag kind" :class="r.kind">{{ kinds[r.kind] }}</span></td>
        <td>{{ r.label ? labels[r.label] : '事后修改' }}</td>
        <td>
          <span class="result" :class="{ err: r.grade === 0 }">{{ result(r) }}</span>
          <div v-if="r.undone" class="muted">{{ r.undone.by }} 撤回了，{{ when(r.undone.at) }}</div>
        </td>
        <td>{{ r.by }}</td>
      </tr>
    </table></div>
    <p v-else-if="more !== undefined" class="empty">没有符合的记录。</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </div>
</template>

<style>
.result { display: inline-block; width: max-content; max-width: 240px; white-space: normal; overflow-wrap: anywhere; }
</style>
