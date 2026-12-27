<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { pager } from '../../shared/client'
import { when } from '../../shared/format'
import { gradeName, grades } from '../../shared/grades'
import { kinds, type Item } from '../types'

// post_id: null once the KOL has deleted the post. The verdict stays.
type Row = { id: string; post_id: string | null; at: string; by: string; kol: string; text: string; folder: string; kind: Item['kind'] | 'change'; grade: number; reason: string | null; undone: boolean }
const rows = ref<Row[]>([])
const error = ref('')
// Also in the address, so that the way back from a post leads to the same rows.
const { query } = useRoute()
const router = useRouter()
const q = ref(String(query.q ?? ''))
const grade = ref(String(query.grade ?? ''))
const { load, more, next, again } = pager(() => `/verdicts?${new URLSearchParams({ q: q.value, grade: grade.value })}`, rows, error)
onMounted(load)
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
      <select v-model="grade" style="width: auto">
        <option value="">全部结果</option>
        <option v-for="g in grades" :key="g.grade" :value="g.grade">{{ g.name }}</option>
        <option value="0">不通过</option>
      </select>
    </div>
    <p v-if="error" class="err">{{ error }}</p>
    <div v-if="rows.length" class="scroll"><table>
      <tr><th>时间</th><th>帖子</th><th>KOL</th><th>类型</th><th>结果</th><th>审核员</th></tr>
      <tr v-for="r in rows" :key="r.id">
        <td>{{ when(r.at) }}</td>
        <td class="line">
          <RouterLink v-if="r.post_id && !r.undone" :to="`/posts/${r.post_id}`">{{ r.text || r.folder }}</RouterLink>
          <template v-else><span v-if="!r.post_id" class="muted">（KOL 已删除）</span>{{ r.text || r.folder }}</template>
        </td>
        <td class="name">{{ r.kol }}</td>
        <td>{{ r.kind === 'change' ? '事后修改' : kinds[r.kind] }}</td>
        <td :class="{ err: !r.grade && !r.undone }">
          <component :is="r.undone ? 's' : 'span'" class="result" :title="r.reason">{{ r.grade ? gradeName(r.grade) : `不通过：${r.reason}` }}</component><span v-if="r.undone" class="muted">　已撤销</span>
        </td>
        <td>{{ r.by }}</td>
      </tr>
    </table></div>
    <p v-else class="empty">没有符合的记录。</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </div>
</template>

<style>
.result { display: inline-block; max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; vertical-align: bottom; }
</style>
