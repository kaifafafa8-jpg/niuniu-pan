<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { ApiError, api, errorText, fetchAll, pager, poll, remove as del, run, type Folder, type KolVideo, type Upload } from '../api'
import { bytes, duration, time, videoStatus } from '../format'
import { active, cancel, send, uploads } from '../upload'

const props = defineProps<{ id: string }>()
const folderName = ref('')
const videos = ref<KolVideo[]>([])
const error = ref('')
const MAX = 4 * 1024 ** 3
const key = (videoID: string) => `video:${props.id}:${videoID}`
const { load, more, next, all } = pager(`/folders/${props.id}/videos`, videos, error)

poll(load, () => videos.value.some(v => v.status === 2))
watch(active, load) // includes uploads started before the KOL left this page and came back
onMounted(async () => {
  // Videos sort oldest first, so uploads still running from an earlier visit sit on the last page.
  if ([...uploads.keys()].some(k => k.startsWith(`video:${props.id}:`))) all()
  else load()
  try {
    folderName.value = (await fetchAll<Folder>('/folders')).find(f => f.id === props.id)?.name ?? ''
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
  })
}
</script>

<template>
  <section>
    <RouterLink to="/folders" class="back">返回全部文件夹</RouterLink>
    <h2>{{ folderName }}</h2>
    <div class="row">
      <label class="btn primary">
        上传视频<input type="file" accept="video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov" multiple @change="pick" />
      </label>
      <span class="muted">mp4、mov、mkv 或 webm，单个不超过 4GB，可多选。上传期间不要关闭页面。</span>
    </div>
    <p v-if="error" class="err">{{ error }}</p>
    <table v-if="videos.length">
      <tr><th>标题</th><th>状态</th><th>时长</th><th>大小</th><th>上传时间</th><th></th></tr>
      <tr v-for="v in videos" :key="v.id">
        <td class="wrap">{{ v.title }}</td>
        <td>
          <template v-if="uploads.get(key(v.id))?.error === null">
            <progress max="100" :value="uploads.get(key(v.id))!.percent" /> {{ uploads.get(key(v.id))!.percent }}%
          </template>
          <template v-else-if="v.status === 1">
            <span class="err">{{ uploads.get(key(v.id))?.error ?? '上传未完成' }}</span>
            <label class="btn quiet" style="margin-left: 8px">
              续传（选同一个文件）<input type="file" @change="resume(v, $event)" />
            </label>
            <div class="muted">续传不了就删除后重新上传</div>
          </template>
          <template v-else>{{ videoStatus[v.status] }}</template>
        </td>
        <td>{{ duration(v.duration_sec) }}</td>
        <td>{{ bytes(v.size_bytes) }}</td>
        <td class="muted">{{ time(v.created_at) }}</td>
        <td class="actions">
          <button @click="rename(v)">改名</button>
          <button @click="remove(v)">删除</button>
        </td>
      </tr>
    </table>
    <p v-else class="empty">文件夹里还没有视频。</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </section>
</template>
