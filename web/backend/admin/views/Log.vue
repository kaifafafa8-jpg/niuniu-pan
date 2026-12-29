<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { pager } from '../../shared/client'
import { when } from '../../shared/format'

type Row = { id: string; at: string; who: string; what: string }
const rows = ref<Row[]>([])
const error = ref('')
const q = ref('')
const { load, more, next, again } = pager(() => `/log?q=${encodeURIComponent(q.value)}`, rows, error)
onMounted(load)
watch(q, again)
</script>

<template>
  <section>
    <h2>操作记录</h2>
    <input v-model="q" type="text" placeholder="搜人或操作" style="max-width: 280px" />
    <p v-if="error" class="err">{{ error }}</p>
    <div v-if="rows.length" class="scroll"><table>
      <tr><th>时间</th><th>谁</th><th>做了什么</th></tr>
      <tr v-for="r in rows" :key="r.id"><td>{{ when(r.at) }}</td><td>{{ r.who }}</td><td class="wrap">{{ r.what }}</td></tr>
    </table></div>
    <p v-else-if="more !== undefined" class="empty">没有符合的记录。</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </section>
</template>
