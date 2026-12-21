<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, errorText, fetchAll, pager, poll, remove as del, run, type Folder, type KolPost, type Upload } from '../api'
import { postStatus, time } from '../format'
import { active, cancel, send, uploads } from '../upload'

const posts = ref<KolPost[]>([])
const folders = ref<Folder[]>([])
const error = ref('')

const free = computed(() => folders.value.filter(f => !f.post_id))
const folderId = ref('')
const text = ref('')
const mediaType = ref(0)
const files = ref<File[]>([])
const formError = ref('')
const busy = ref(false)

const list = pager('/posts', posts, error)
const { more, next } = list
// The folder picker needs every folder without a post, wherever it is in the list.
let seq = 0
async function load() {
  const n = ++seq
  await list.load()
  if (n !== seq) return
  try {
    const f = await fetchAll<Folder>('/folders')
    if (n === seq) folders.value = f // an older overlapping load must not win
  } catch (e) {
    if (n === seq) error.value = errorText(e)
  }
}

poll(load, () => posts.value.some(p => p.status === 2))
watch(active, load) // includes uploads started before the KOL left this page and came back
onMounted(load)

function pickFiles(ev: Event) {
  files.value = [...((ev.target as HTMLInputElement).files ?? [])]
}

// Checked here so that a doomed post is never created: the worker would reject the file only after
// the post exists, leaving a failed post to delete.
function checkFiles(): string {
  const MB = 1024 * 1024
  if (mediaType.value === 1) {
    if (files.value.length < 1 || files.value.length > 9) return '请选择 1–9 张图片'
    if (files.value.some(f => f.size > 20 * MB)) return '每张图片不超过 20MB'
  }
  if (mediaType.value === 2) {
    if (files.value.length !== 1) return '请选择 1 个视频'
    if (files.value[0].size > 50 * MB) return '视频不超过 50MB'
  }
  if (mediaType.value === 0 && !text.value.trim()) return '纯文字帖必须有正文'
  return ''
}

async function create() {
  formError.value = checkFiles()
  if (formError.value) return
  const chosen = mediaType.value === 0 ? [] : files.value
  let r: { post: KolPost; uploads: Upload[] }
  busy.value = true
  try {
    r = await api('POST', '/posts', {
      folder_id: folderId.value, text: text.value, media_type: mediaType.value, media_count: chosen.length,
    })
  } catch (e) {
    formError.value = errorText(e)
    return
  } finally {
    busy.value = false
  }
  folderId.value = ''
  text.value = ''
  files.value = []
  mediaType.value = 0 // also drops the file input, which would still show the old selection
  // Slot n is file n; the worker publishes the post once every slot has arrived.
  chosen.forEach((f, n) => send(`post:${r.post.id}:${n}`, f, r.uploads[n]))
  load()
}

// state is the status column: upload progress or failure while the post is still uploading, else its status.
function state(p: KolPost): { text: string; bad: boolean } {
  if (p.status !== 1) return { text: postStatus[p.status], bad: p.status === 3 }
  const mine = [...uploads.entries()].filter(([k]) => k.startsWith(`post:${p.id}:`)).map(([, v]) => v)
  const failed = mine.find(v => v.error)
  if (failed) return { text: `${failed.error}，请删除帖子后重新发布`, bad: true }
  if (!mine.length) return { text: '上传未完成，请删除帖子后重新发布', bad: true } // the page was closed mid-upload
  return { text: `上传中 ${Math.floor(mine.reduce((s, v) => s + v.percent, 0) / mine.length)}%`, bad: false }
}

const setHidden = (p: KolPost, hidden: boolean) => run(error, load, () => api('PUT', `/posts/${p.id}/hidden`, { hidden }))

function remove(p: KolPost) {
  if (!confirm('删除这条帖子？文件夹和已保存它的用户不受影响。')) return
  run(error, load, async () => {
    await del(`/posts/${p.id}`)
    cancel(`post:${p.id}:`)
  })
}
</script>

<template>
  <section>
    <h2>发帖</h2>
    <form @submit.prevent="create">
      <label>挂载的文件夹（每个文件夹只能挂一条帖子）</label>
      <select v-model="folderId" required>
        <option value="" disabled>{{ free.length ? '选择文件夹' : '没有可用的文件夹，先去【文件】新建' }}</option>
        <option v-for="f in free" :key="f.id" :value="f.id">{{ f.name }}</option>
      </select>
      <label>正文</label>
      <textarea v-model="text" maxlength="2000" />
      <label>媒体</label>
      <div>
        <label class="choice"><input v-model="mediaType" type="radio" :value="0" @change="files = []" />纯文字</label>
        <label class="choice"><input v-model="mediaType" type="radio" :value="1" @change="files = []" />图片（1–9 张，每张不超过 20MB）</label>
        <label class="choice"><input v-model="mediaType" type="radio" :value="2" @change="files = []" />视频（1 个，不超过 50MB）</label>
      </div>
      <input v-if="mediaType === 1" :key="1" type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" multiple @change="pickFiles" />
      <input v-if="mediaType === 2" :key="2" type="file" accept="video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov" @change="pickFiles" />
      <p v-if="formError" class="err">{{ formError }}</p>
      <p style="margin-top: 20px"><button class="primary" :disabled="busy">发布</button></p>
    </form>
  </section>

  <section>
    <h3>我的帖子</h3>
    <p v-if="error" class="err">{{ error }}</p>
    <div v-if="posts.length" class="scroll"><table>
      <tr><th></th><th>正文</th><th>文件夹</th><th>状态</th><th>发布时间</th><th></th></tr>
      <tr v-for="p in posts" :key="p.id">
        <td style="width: 64px">
          <template v-if="p.status >= 5">
            <img v-if="p.media_type === 1" :src="p.image_urls[0]" class="thumb" alt="" />
            <video v-if="p.media_type === 2 && p.video_url" :src="p.video_url" class="thumb" preload="metadata" />
          </template>
        </td>
        <td class="wrap" style="white-space: pre-wrap">{{ p.text.length > 80 ? p.text.slice(0, 80) + '…' : p.text }}</td>
        <td>{{ p.folder.name }}</td>
        <td :class="{ err: state(p).bad }">{{ state(p).text }}</td>
        <td class="muted">{{ time(p.published_at) }}</td>
        <td class="actions">
          <button v-if="p.status === 5" @click="setHidden(p, true)">隐藏</button>
          <button v-if="p.status === 6" @click="setHidden(p, false)">取消隐藏</button>
          <button @click="remove(p)">删除</button>
        </td>
      </tr>
    </table></div>
    <p v-else class="empty">还没有帖子。</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </section>
</template>
