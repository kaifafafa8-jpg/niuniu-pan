<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { pager } from '../../shared/client'
import { when } from '../../shared/format'
import { gradeName, grades } from '../../shared/grades'
import { sent } from '../queue'
import { kinds } from '../types'

// folder_id and folder: null once the KOL has deleted the folder. The verdict stays.
type Row = { id: string; folder_id: string | null; at: string; by: string; kol: string; text: string; folder: string | null; kind: keyof typeof kinds | 'change'; grade: number; reason: string | null }
const rows = ref<Row[]>([])
const error = ref('')
// Also in the address, so that the way back from a post leads to the same rows.
const { query } = useRoute()
const router = useRouter()
const q = ref(String(query.q ?? ''))
const results = [['', '全部结果'], ...grades.map(g => [String(g.grade), g.name]), ['0', '不通过']]
const grade = ref(String(query.grade ?? ''))
const { load, more, next, again } = pager(() => `/verdicts?${new URLSearchParams({ q: q.value, ...(grade.value && { grade: grade.value }) })}`, rows, error)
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
      <tr><th>时间</th><th>帖子</th><th>KOL</th><th>类型</th><th>结果</th><th>审核员</th></tr>
      <tr v-for="r in rows" :key="r.id">
        <td>{{ when(r.at) }}</td>
        <td class="line">
          <RouterLink v-if="r.folder_id" :to="`/folders/${r.folder_id}`">{{ r.text || r.folder }}</RouterLink>
          <template v-else><span class="muted">（KOL 已删除）</span>{{ r.text }}</template>
        </td>
        <td class="name">{{ r.kol }}</td>
        <td>{{ r.kind === 'change' ? '事后修改' : kinds[r.kind] }}</td>
        <td :class="{ err: !r.grade }"><span class="result">{{ r.grade ? gradeName(r.grade) : `不通过：${r.reason}` }}</span></td>
        <td>{{ r.by }}</td>
      </tr>
    </table></div>
    <p v-else class="empty">没有符合的记录。</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </div>
</template>

<style>
.result { display: inline-block; width: max-content; max-width: 240px; white-space: normal; overflow-wrap: anywhere; }
</style>
