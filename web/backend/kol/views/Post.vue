<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ApiError, api, errorText, pager, poll, remove as del, run, type Upload } from '../../shared/client'
import { bytes, duration, time } from '../../shared/format'
import { active, cancel as stop, send, uploads } from '../../shared/upload'
import { actions } from '../actions'
import { dragSort } from '../dragsort'
import { busy as sending, lines, seen, unsent } from '../state'
import { latest, lists, type KolPost, type KolVideo } from '../types'
import Cover from './Cover.vue'
import PostForm from './PostForm.vue'

// A post by its folder: the videos are managed here.
const props = defineProps<{ id: string }>()
const post = ref<KolPost>()
const videos = ref<KolVideo[]>([])
const MAX = 4 * 1024 ** 3
const MAX_COVER = 20 * 1024 ** 2
const LOCKED = '待审核中，先取消送审。'
const key = (videoID: string) => `video:${props.id}:${videoID}`
const coverKey = (videoID: string) => `cover:${videoID}`

const { said, error, busy, act, submit, cancel } = actions(() => load())
const rows = pager<KolVideo>(() => `/folders/${props.id}/videos`, videos, error)
const { more, next, all } = rows
async function readPost() {
  try {
    const p = await api<KolPost>('GET', `/posts/${props.id}`)
    seen([p])
    post.value = p
  } catch (e) {
    error.value = errorText(e)
  }
}
const load = async () => void (await Promise.all([rows.load(), readPost()]))

poll(load, () => videos.value.some(v => v.status === 2) || (!!post.value && latest(post.value).status === 2))
watch(active, load) // includes uploads started before the KOL left this page and came back
onMounted(() => {
  // New videos go last, so uploads still running from an earlier visit are usually on the last page.
  if ([...uploads.keys()].some(k => k.startsWith(`video:${props.id}:`))) all()
  load()
})

// The same words as in the list, after the name of the list.
const state = computed(() => {
  if (!post.value) return []
  const p = post.value, [line, ...rest] = lines(p), name = lists[p.list]
  if (p.published_at && !p.sent_at && p.todo === 'nothing') line.text += ` · 发布时间 ${time(p.published_at)}`
  return [line.text.startsWith(name) ? line : { ...line, text: `${name} · ${line.text}` }, ...rest]
})
const editing = ref(false)
function saved(text: string) {
  editing.value = false
  act(async () => {}, text)
}

function renameFolder() {
  const name = prompt('新的文件夹名字', post.value!.folder_name)?.trim()
  if (name === undefined || name === post.value!.folder_name) return
  said.value = ''
  if (!name || [...name].length > 64) error.value = name ? '文件夹名字不超过 64 个字' : '名字不能为空'
  else act(() => api('PATCH', `/folders/${props.id}`, { name }))
}

// A finished upload leaves its video transcoding; show that at once rather than "上传未完成" until the
// reload lands, and so that polling starts even if that reload fails.
function uploaded(id: string) {
  const v = videos.value.find(v => v.id === id)
  if (v?.status === 1) v.status = 2
}

const status = (v: KolVideo) => ({
  1: '上传中', 2: '转码中', 3: '用户可见', 4: '失败，删除后重新上传', 5: post.value?.sent_at ? '待审核' : '未审核，通过后用户可见', 6: `没通过：${v.reason}。请删除`,
})[v.status]

// Every file gets its video record first, so all of them show up at once; the files then go up one
// after another, because parallel multi-GB uploads only compete for the same uplink.
async function pick(ev: Event) {
  const input = ev.target as HTMLInputElement
  const files = [...(input.files ?? [])]
  input.value = ''
  said.value = error.value = ''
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
      const code = e instanceof ApiError && e.code
      error.value = code === 'INVALID_STATE' ? LOCKED : `「${file.name}」：${errorText(e)}`
      if (code === 'UNAUTHENTICATED') return // already sent to the login page
      if (code === 'INVALID_STATE') break
    }
  }
  await Promise.all([all(), readPost()]) // new videos sit at the end of the list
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
  act(async () => {
    await del(`/videos/${v.id}`)
    stop(key(v.id))
    stop(coverKey(v.id))
  }, '', LOCKED)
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
    <RouterLink :to="{ path: '/posts', query: { list: post?.list } }" class="back">‹ 返回帖子</RouterLink>
    <div class="row head">
      <h2>{{ post?.folder_name }}</h2>
      <button v-if="post" @click="renameFolder">改名</button>
    </div>
    <p v-if="error" class="err" role="status">{{ error }}</p>
    <p v-else-if="said" class="said" role="status">{{ said }}</p>
    <div v-if="post" class="status">
      <div>
        <div v-for="(line, i) in state" :key="i" :class="{ err: line.bad }">{{ line.text }}</div>
      </div>
      <button v-if="post.sent_at" :disabled="busy" @click="cancel(post)">取消送审</button>
      <button v-if="unsent(post)" :class="{ primary: !post.todo }" :disabled="busy || !!post.todo" @click="submit(post)">提交审核</button>
      <button v-if="!post.sent_at" :disabled="busy || sending(post)" @click="editing = true">编辑</button>
    </div>
    <template v-if="sorting">
      <div class="row">
        <button class="primary" :disabled="saving || dragging !== null" @click="stopSorting">完成</button>
        <span class="muted">{{ saving ? '保存中…' : '按住左侧把手拖动，松手即保存。用户看到的默认顺序就是这个顺序。' }}</span>
      </div>
      <ol ref="listEl" class="sortlist" :class="{ dragging: dragging !== null }">
        <li v-for="v in order" :key="v.id" :data-id="v.id" :class="{ lifted: v.id === dragging }">
          <span class="handle" :class="{ off: saving }" aria-label="拖动排序" @pointerdown="!saving && grab($event, v.id)">
            <svg viewBox="0 0 10 16" width="10" height="16" aria-hidden="true">
              <circle v-for="(c, i) in [[2, 3], [8, 3], [2, 8], [8, 8], [2, 13], [8, 13]]" :key="i" :cx="c[0]" :cy="c[1]" r="1.4" fill="currentColor" />
            </svg>
          </span>
          <Cover :url="v.cover_url" small />
          <span class="title">{{ v.title }}</span>
          <span class="muted">{{ status(v) }}</span>
        </li>
      </ol>
    </template>
    <template v-else>
      <div class="row">
        <label class="btn" :class="{ off: post?.sent_at }">
          上传视频<input type="file" :disabled="!!post?.sent_at" accept="video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov" multiple @change="pick" />
        </label>
        <button v-if="videos.length > 1" @click="startSorting">调整顺序</button>
        <span class="muted">mp4、mov、mkv 或 webm，单个不超过 4GB，可多选。上传期间不要关闭页面。</span>
      </div>
      <p class="muted">封面可选：jpg、png、webp 或 heic，不超过 20MB，会居中裁成 16:9。没有封面的视频，用户看到的是占位图。</p>
      <p class="muted">{{ post?.sent_at ? '审核期间不能改正文、不能加视频、不能删还没审的视频。要改，先取消送审。' : '新传的视频不会自动送审。传好后点“提交审核”。' }}</p>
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
          <td class="narrow">
            <template v-if="uploads.get(key(v.id))?.error === null">
              <progress max="100" :value="uploads.get(key(v.id))!.percent" /> {{ uploads.get(key(v.id))!.percent }}%
            </template>
            <template v-else-if="v.status === 1">
              <div class="err">{{ uploads.get(key(v.id))?.error ?? '上传未完成' }}</div>
              <label class="btn quiet">续传（选同一个文件）<input type="file" @change="resume(v, $event)" /></label>
              <div class="muted note">续传不了就删除后重新上传</div>
            </template>
            <span v-else :class="{ err: v.status === 4 || v.status === 6 }">{{ status(v) }}</span>
          </td>
          <td>{{ duration(v.duration_sec) }}</td>
          <td>{{ bytes(v.size_bytes) }}</td>
          <td class="muted narrow">{{ time(v.created_at) }}</td>
          <td class="actions">
            <label class="btn">封面<input type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" @change="pickCover(v, $event)" /></label>
            <button @click="rename(v)">改名</button>
            <button v-if="!(post?.sent_at && v.status === 5)" @click="remove(v)">删除</button>
          </td>
        </tr>
      </table></div>
      <p v-else class="empty">文件夹里还没有视频。</p>
      <p v-if="more"><button @click="next">加载更多</button></p>
    </template>
  </section>

  <PostForm v-if="editing" :post="post" @saved="saved" @close="editing = false, load()" />
</template>
