<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, pager, remove as del, run } from '../../shared/client'
import { time } from '../../shared/format'
import { cancel } from '../../shared/upload'
import type { Folder } from '../types'

const folders = ref<Folder[]>([])
const newName = ref('')
const error = ref('')
const { load, more, next } = pager(() => '/folders', folders, error)
onMounted(load)

const create = () => run(error, load, async () => {
  await api('POST', '/folders', { name: newName.value })
  newName.value = ''
})

function rename(f: Folder) {
  const name = prompt('新的文件夹名称', f.name)
  if (name !== null && name !== f.name) run(error, load, () => api('PATCH', `/folders/${f.id}`, { name }))
}

function remove(f: Folder) {
  if (!confirm(`删除文件夹「${f.name}」和里面的所有视频？保存过它的用户也将看不到。`)) return
  run(error, load, async () => {
    await del(`/folders/${f.id}`)
    cancel(`video:${f.id}:`)
  })
}
</script>

<template>
  <section>
    <h2>文件夹</h2>
    <form class="row" @submit.prevent="create">
      <input v-model="newName" type="text" maxlength="64" placeholder="新文件夹名称" required />
      <button class="primary">新建</button>
    </form>
    <p v-if="error" class="err">{{ error }}</p>
    <div v-if="folders.length" class="scroll"><table>
      <tr><th>名称</th><th>帖子</th><th>创建时间</th><th></th></tr>
      <tr v-for="f in folders" :key="f.id">
        <td class="wrap"><RouterLink :to="`/folders/${f.id}`">{{ f.name }}</RouterLink></td>
        <td><span v-if="f.post_id" class="tag">已发帖</span></td>
        <td class="muted">{{ time(f.created_at) }}</td>
        <td class="actions">
          <button @click="rename(f)">改名</button>
          <button :disabled="!!f.post_id" :title="f.post_id ? '已挂帖子的文件夹不能删除，先删帖子' : ''" @click="remove(f)">删除</button>
        </td>
      </tr>
    </table></div>
    <p v-else class="empty">还没有文件夹。新建一个，再往里上传视频。</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </section>
</template>
