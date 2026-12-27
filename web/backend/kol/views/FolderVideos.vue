<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { ApiError, api, errorText, fetchAll, pager, poll, remove as del, run, type Upload } from '../../shared/client'
import { bytes, duration, time } from '../../shared/format'
import { active, cancel, send, uploads } from '../../shared/upload'
import { dragSort } from '../dragsort'
import { videoStatus, type Folder, type KolPost, type KolVideo } from '../types'
import Cover from './Cover.vue'

const props = defineProps<{ id: string }>()
const folder = ref<Folder>()
const until = ref('') // what has to happen before users see the videos that are not reviewed
const videos = ref<KolVideo[]>([])
const error = ref('')
const MAX = 4 * 1024 ** 3
const MAX_COVER = 20 * 1024 ** 2
const key = (videoID: string) => `video:${props.id}:${videoID}`
const coverKey = (videoID: string) => `cover:${videoID}`
const { load, more, next, all } = pager(() => `/folders/${props.id}/videos`, videos, error)

poll(load, () => videos.value.some(v => v.status === 2))
watch(active, load) // includes uploads started before the KOL left this page and came back
onMounted(async () => {
  // New videos go last, so uploads still running from an earlier visit are usually on the last page.
  if ([...uploads.keys()].some(k => k.startsWith(`video:${props.id}:`))) all()
  else load()
  try {
    folder.value = (await fetchAll<Folder>('/folders')).find(f => f.id === props.id)
    const post = folder.value?.post_id && (await fetchAll<KolPost>('/posts')).find(p => p.folder.id === props.id)
    // Nobody reviews the videos of a post that failed or was turned down until the KOL has sent it in again.
    until.value = `，${post && post.status !== 3 && post.status !== 7 ? '' : '发帖并'}通过审核后可见`
  } catch (e) {
    error.value = errorText(e)
  }
})

// A finished upload leaves its video transcoding; show that at once rather than "上传未完成" until the
// reload lands, and so that polling starts even if that reload fails.
function uploaded(id: string) {
  const v = videos.value.find(v => v.id === id)
  if (v?.status === 1) v.status = 2
}

// Every file gets its video record first, so all of them show up at once; the files then go up one
// after another, because parallel multi-GB uploads only compete for the same uplink.
async function pick(ev: Event) {
  const input = ev.target as HTMLInputElement
  const files = [...(input.files ?? [])]
  input.value = ''
  error.value = ''
  const queued: [string, File, Upload][] = []
  for (const file of files) {
    if (file.size > MAX) {
      error.value = `「${file.name}」超过 4GB，未上传`
      continue
    }
    try {
      const r = await api<{ video: KolVideo; upload: Upload }>('POST', `/folders/${props.id}/videos`, {
        title: file.name.slice(0, 128), size_bytes: file.size,
      })
      uploads.set(key(r.video.id), { percent: 0, error: null }) // queued
      queued.push([r.video.id, file, r.upload])
    } catch (e) {
      error.value = `「${file.name}」：${errorText(e)}`
      if (e instanceof ApiError && e.code === 'UNAUTHENTICATED') return // already sent to the login page
    }
  }
  await all() // new videos sit at the end of the list
  for (const [id, file, up] of queued) {
    if (uploads.has(key(id)) && (await send(key(id), file, up, true))) uploaded(id) // gone: deleted while queued
  }
}

async function resume(v: KolVideo, ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  // A different file would otherwise start over under this video's token.
  if (file.size !== v.size_bytes) error.value = `「${file.name}」不是这个视频原来的文件`
  else if (await send(key(v.id), file, null, true)) uploaded(v.id)
}

function rename(v: KolVideo) {
  const title = prompt('新的视频标题', v.title)
  if (title !== null && title !== v.title) run(error, load, () => api('PATCH', `/videos/${v.id}`, { title }))
}

function remove(v: KolVideo) {
  if (!confirm(`删除视频「${v.title}」？保存过这个文件夹的用户也将看不到。`)) return
  run(error, load, async () => {
    await del(`/videos/${v.id}`)
    cancel(key(v.id))
    cancel(coverKey(v.id))
  })
}

// The worker converts the cover before answering the last chunk, so success means it is live.
async function pickCover(v: KolVideo, ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  error.value = ''
  if (file.size > MAX_COVER) {
    error.value = `「${file.name}」超过 20MB，未上传`
    return
  }
  try {
    const { upload } = await api<{ upload: Upload }>('POST', `/videos/${v.id}/cover-upload`)
    if (await send(coverKey(v.id), file, upload)) await load()
  } catch (e) {
    error.value = errorText(e)
  }
}

// Reordering works on a copy of the whole folder (the server takes the full order at once), so list
// reloads while sorting cannot disturb a drag. Each drop saves at once; a refused save means the folder
// changed elsewhere, and the copy is rebuilt from the server.
const sorting = ref(false)
const saving = ref(false)
const order = ref<KolVideo[]>([])
const listEl = ref<HTMLElement | null>(null)
const { dragging, grab } = dragSort(order, listEl, saveOrder)

async function startSorting() {
  error.value = ''
  await all()
  if (more.value || error.value) return
  order.value = [...videos.value]
  sorting.value = true
}

async function saveOrder() {
  saving.value = true
  error.value = ''
  try {
    await api('PUT', `/folders/${props.id}/video-order`, { video_ids: order.value.map(v => v.id) })
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'INVALID_STATE' ? '文件夹里的视频有变化，已刷新，请重新调整' : errorText(e)
    await all()
    order.value = [...videos.value]
  } finally {
    saving.value = false
  }
}

function stopSorting() {
  sorting.value = false
  load()
}
</script>

<template>
  <section>
    <RouterLink to="/folders" class="back">返回全部文件夹</RouterLink>
    <h2>{{ folder?.name }}</h2>
    <template v-if="sorting">
      <div class="row">
        <button class="primary" :disabled="saving || dragging !== null" @click="stopSorting">完成</button>
        <span class="muted">{{ saving ? '保存中…' : '按住左侧把手拖动，松手即保存。用户看到的默认顺序就是这个顺序。' }}</span>
      </div>
      <p v-if="error" class="err">{{ error }}</p>
      <ol ref="listEl" class="sortlist" :class="{ dragging: dragging !== null }">
        <li v-for="v in order" :key="v.id" :data-id="v.id" :class="{ lifted: v.id === dragging }">
          <span class="handle" :class="{ off: saving }" aria-label="拖动排序" @pointerdown="!saving && grab($event, v.id)">
            <svg viewBox="0 0 10 16" width="10" height="16" aria-hidden="true">
              <circle v-for="(c, i) in [[2, 3], [8, 3], [2, 8], [8, 8], [2, 13], [8, 13]]" :key="i" :cx="c[0]" :cy="c[1]" r="1.4" fill="currentColor" />
            </svg>
          </span>
          <Cover :url="v.cover_url" small />
          <span class="title">{{ v.title }}</span>
          <span class="muted">{{ videoStatus[v.status] }}</span>
        </li>
      </ol>
    </template>
    <template v-else>
      <div class="row">
        <label class="btn primary">
          上传视频<input type="file" accept="video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov" multiple @change="pick" />
        </label>
        <button v-if="videos.length > 1" @click="startSorting">调整顺序</button>
        <span class="muted">mp4、mov、mkv 或 webm，单个不超过 4GB，可多选。上传期间不要关闭页面。</span>
      </div>
      <p class="muted">封面可选：jpg、png、webp 或 heic，不超过 20MB，会居中裁成 16:9。没有封面的视频，用户看到的是占位图。</p>
      <p class="muted">视频和帖子一起审核。帖子发布以后再传的视频单独审核，通过后用户才看得到，帖子的发布时间也会更新。</p>
      <p v-if="error" class="err">{{ error }}</p>
      <div v-if="videos.length" class="scroll"><table>
        <tr><th>封面</th><th>标题</th><th>状态</th><th>时长</th><th>大小</th><th>上传时间</th><th></th></tr>
        <tr v-for="v in videos" :key="v.id">
          <td>
            <Cover :url="v.cover_url" />
            <div v-if="uploads.get(coverKey(v.id))" class="muted" :class="{ err: uploads.get(coverKey(v.id))!.error }">
              {{ uploads.get(coverKey(v.id))!.error ?? `上传中 ${uploads.get(coverKey(v.id))!.percent}%` }}
            </div>
          </td>
          <td class="wrap">{{ v.title }}</td>
          <td>
            <template v-if="uploads.get(key(v.id))?.error === null">
              <progress max="100" :value="uploads.get(key(v.id))!.percent" /> {{ uploads.get(key(v.id))!.percent }}%
            </template>
            <template v-else-if="v.status === 1">
              <div class="err">{{ uploads.get(key(v.id))?.error ?? '上传未完成' }}</div>
              <label class="btn quiet">续传（选同一个文件）<input type="file" @change="resume(v, $event)" /></label>
              <div class="muted note">续传不了就删除后重新上传</div>
            </template>
            <span v-else :class="{ err: v.reason }">{{ videoStatus[v.status] }}{{ v.status === 5 ? until : v.reason && `：${v.reason}` }}</span>
          </td>
          <td>{{ duration(v.duration_sec) }}</td>
          <td>{{ bytes(v.size_bytes) }}</td>
          <td class="muted">{{ time(v.created_at) }}</td>
          <td class="actions">
            <label class="btn">封面<input type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" @change="pickCover(v, $event)" /></label>
            <button @click="rename(v)">改名</button>
            <button @click="remove(v)">删除</button>
          </td>
        </tr>
      </table></div>
      <p v-else class="empty">文件夹里还没有视频。</p>
      <p v-if="more"><button @click="next">加载更多</button></p>
    </template>
  </section>
</template>
