<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { pager, poll } from '../../shared/client'
import { when } from '../../shared/format'
import { gradeName, grades } from '../../shared/grades'
import Phone from '../../shared/Phone.vue'
import { queue } from '../queue'

type Row = { id: string; kol: string; text: string; folder: string; published_at: string; grade: number; saves: number }
const rows = ref<Row[]>([])
const error = ref('')
const { load, more, next } = pager(() => '/live', rows, error)
const asked = ref(false)
onMounted(async () => { await load(); asked.value = true })
poll(load, () => true)

// The phone starts anew when the first posts are no longer the same. It waits for them, to load only once.
const first = computed(() => rows.value.slice(0, 20).map(r => r.id).join())
const hours = Object.fromEntries(grades.map(g => [g.grade, g.hours]))
const place = (r: Row) => when(new Date(Date.parse(r.published_at) + hours[r.grade] * 3600e3).toISOString())
</script>

<template>
  <div class="page live">
    <Phone v-if="queue && asked" :key="first" :find="queue.find" at="" />
    <section>
      <h2>用户现在看到的【推荐】</h2>
      <p class="muted">所有用户看到的都一样。按“发布时间 + 等级加的时间”从晚到早排。点一条，改等级或下架。</p>
      <p v-if="error" class="err">{{ error }}</p>
      <div class="scroll"><table>
        <tr><th></th><th>帖子</th><th>KOL</th><th>等级</th><th>发布时间</th><th>排在这个时间</th><th>被保存</th></tr>
        <tr v-for="(r, i) in rows" :key="r.id">
          <td class="muted">{{ i + 1 }}</td>
          <td class="line"><RouterLink :to="`/posts/${r.id}`">{{ r.text || r.folder }}</RouterLink></td>
          <td class="name">{{ r.kol }}</td>
          <td>{{ gradeName(r.grade) }}</td>
          <td>{{ when(r.published_at) }}</td>
          <td>{{ place(r) }}</td>
          <td>{{ r.saves }}</td>
        </tr>
      </table></div>
      <p v-if="more"><button @click="next">加载更多</button></p>
    </section>
  </div>
</template>

<style>
.live { display: flex; gap: 40px; align-items: flex-start; }
.live .phone { position: sticky; top: 0; height: min(812px, calc(100vh - 100px)); }
.live section { flex: 1; min-width: 0; }
.live td.line { min-width: 10em; }
</style>
