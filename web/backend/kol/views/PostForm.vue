<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { sure } from '../../shared/Ask.vue'
import { ApiError, api, errorText, type Upload } from '../../shared/client'
import { cancel, send } from '../../shared/upload'
import { refusals } from '../state'
import { latest, type KolPost } from '../types'
import Look, { type Seen } from './Look.vue'

// Writes a new post, whose folder is made with it, or changes the one given. Either way it only saves: what users see
// changes when it has been sent in and has passed.
const { post } = defineProps<{ post?: KolPost }>()
const emit = defineEmits<{ saved: [string]; close: [] }>()
const from = post && latest(post)
const online = !!post?.published_at

// One picture or video of the form: already in the post (slot is its place there), picked just now, or neither: it was
// never uploaded completely and has to be picked again.
type Medium = { key: number; name: string; url?: string; slot?: number; file?: File }
let made = 0
const there = (type: number, urls: (string | null)[]): Medium[] =>
  from?.media_type === type ? urls.map((url, slot) => ({ key: ++made, name: `第 ${slot + 1} 个`, ...(url && { url, slot }) })) : []

const text = ref(from?.text ?? '')
const mediaType = ref(from?.media_type ?? 0)
// Kept apart, so that trying another type and coming back loses nothing.
const images = ref(there(1, from?.image_small_urls ?? []))
const video = ref(there(2, [from?.video_url ?? null]))
const media = computed(() => [[], images.value, video.value][mediaType.value])
const folderName = ref('')
const error = ref('')
const busy = ref(false)
watch([text, mediaType, images, video, folderName], () => (error.value = ''), { deep: true })

const picked: string[] = []
onUnmounted(() => picked.forEach(url => URL.revokeObjectURL(url)))

// at: takes the place of this one.
function pick(ev: Event, at?: number) {
  const input = ev.target as HTMLInputElement
  const added = [...(input.files ?? [])].map(file => ({ key: ++made, file, name: file.name, url: URL.createObjectURL(file) }))
  input.value = '' // the same file can be picked again after it was taken out
  picked.push(...added.map(m => m.url))
  if (at !== undefined) media.value.splice(at, 1, ...added)
  else if (mediaType.value === 2) video.value = added
  else images.value.push(...added)
}

// Beginning with this one, all that can be looked at.
const look = ref<{ items: Seen[]; at: number }>()
function view(m: Medium) {
  const all = media.value.filter(m => m.url)
  look.value = {
    at: all.indexOf(m),
    items: all.map(m => (mediaType.value === 2 ? { film: m.url } : { picture: m.url, large: m.slot === undefined ? null : from!.image_urls[m.slot] })),
  }
}

// Checked here so that a doomed upload never starts: the worker would reject the file only after it has been saved.
function check(): string {
  const MB = 1024 * 1024
  const size = (m: Medium) => m.file?.size ?? 0
  const lost = media.value.findIndex(m => !m.url)
  if (mediaType.value === 0 && !text.value.trim()) return '纯文字帖必须有正文'
  if (mediaType.value === 1) {
    if (media.value.length < 1 || media.value.length > 9) return `请选择 1–9 张图片，现在是 ${media.value.length} 张`
    if (lost >= 0) return `第 ${lost + 1} 张图片没传好，请重新选，或者移除`
    const big = media.value.find(m => size(m) > 20 * MB)
    if (big) return `每张图片不超过 20MB：${big.name}`
  }
  if (mediaType.value === 2) {
    if (!media.value.length || lost >= 0) return '请选择 1 个视频'
    if (size(media.value[0]) > 50 * MB) return '视频不超过 50MB'
  }
  if (!post && !folderName.value.trim()) return '请输入文件夹名字'
  if (!post && [...folderName.value.trim()].length > 64) return '文件夹名字不超过 64 个字'
  return ''
}

type Answer = { post: KolPost; uploads: Upload[] }

async function save() {
  error.value = check()
  if (error.value) return
  const chosen = [...media.value] // what the server is told now is what is sent, whatever is clicked meanwhile
  const body = { text: text.value, media_type: mediaType.value }
  busy.value = true
  try {
    const r = await (post
      ? api<Answer>('PUT', `/posts/${post.id}`, { ...body, from: post.version, keep: chosen.map(m => m.slot ?? null) })
      : api<Answer>('POST', '/posts', { ...body, media_count: chosen.length, folder_name: folderName.value }))
    if (post) cancel(`post:${post.version}:`) // what is left of an upload that failed
    // uploads has one entry for each new file, in the order of the form.
    chosen.filter(m => m.file).forEach((m, n) => send(`post:${r.post.version}:${n}`, m.file!, r.uploads[n]))
    emit('saved', post ? '草稿已保存。' : '草稿已保存。下一步：点文件夹名字，上传视频。')
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'INVALID_STATE' ? '没有保存：这条帖子在别处改过，或者正在等审核。关掉重新打开。' : errorText(e)
  } finally {
    busy.value = false
  }
}

async function discard() {
  if (!(await sure('放弃修改？', online ? '草稿会删除，用户看到的内容不变。' : '草稿会删除，回到上次没通过的那一版。', '放弃修改', true))) return
  busy.value = true
  try {
    await api('DELETE', `/posts/${post!.id}/draft`)
    cancel(`post:${post!.version}:`)
    emit('saved', '已放弃修改。')
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

const dirty = computed(() => text.value !== (from?.text ?? '') || !!folderName.value || mediaType.value !== (from?.media_type ?? 0) ||
  media.value.some(m => m.file) || media.value.length !== [0, from?.image_small_urls.length, 1][mediaType.value])
const dialog = useTemplateRef('dialog')
onMounted(() => dialog.value!.showModal())
async function close() {
  if (busy.value) return // or it is saved, and nobody says so
  if (!dirty.value || (await sure('放弃这次没保存的改动？', '', '放弃改动', true))) dialog.value!.close()
}
</script>

<template>
  <!-- closedby: Chrome lets a page prevent cancel only once. cancel: the back button of Android, where closedby is unknown. -->
  <dialog ref="dialog" aria-labelledby="form-title" closedby="none" @keydown.esc.prevent="$event.isComposing || close()" @cancel.self.prevent="close" @close="emit('close')">
    <h3 id="form-title">{{ post ? '编辑帖子' : '发帖' }}</h3>
    <p v-for="l in post && refusals(post)" :key="l.text" class="err">{{ l.text }}</p>
    <p v-if="online" class="muted">用户现在看到的还是旧版。保存后点“提交审核”，通过了才换成新版。{{ post!.list === 'hidden' ? '通过后帖子恢复显示。' : '' }}</p>
    <form @submit.prevent="save">
      <label>类型</label>
      <div>
        <label class="choice"><input v-model="mediaType" type="radio" :value="0" />纯文字</label>
        <label class="choice"><input v-model="mediaType" type="radio" :value="1" />图片（1–9 张，每张不超过 20MB）</label>
        <label class="choice"><input v-model="mediaType" type="radio" :value="2" />视频（1 个，不超过 50MB）</label>
      </div>
      <label for="form-text">正文</label>
      <textarea id="form-text" v-model="text" maxlength="2000" />
      <div v-if="mediaType" class="media">
        <figure v-for="(m, i) in media" :key="m.key">
          <label v-if="!m.url" class="btn add err">没传好<br />重新选
            <input v-if="mediaType === 1" type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" @change="pick($event, i)" />
            <input v-else type="file" accept="video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov" @change="pick($event, i)" />
          </label>
          <button v-else type="button" class="see" :aria-label="`看${m.name}`" @click="view(m)">
            <template v-if="mediaType === 2">
              <video :src="m.url" muted playsinline preload="metadata" />
              <svg class="go" viewBox="0 0 10 10" aria-hidden="true"><path d="M2.5 1.5l6 3.5-6 3.5z" fill="currentColor" /></svg>
            </template>
            <img v-else-if="m.file" :src="m.url" alt="" />
            <img v-else v-picture="m.url" :alt="m.name" />
          </button>
          <button type="button" :aria-label="`移除${m.name}`" @click="media.splice(i, 1)">✕</button>
          <!-- The only sign of what was picked when the browser cannot show it (heic, mkv). -->
          <figcaption v-if="m.file" class="muted">{{ m.name }}</figcaption>
        </figure>
        <label v-if="mediaType === 2 ? !media.length || media[0].url : media.length < 9" class="btn add">
          {{ mediaType === 1 ? '添加图片' : media.length ? '更换视频' : '选择视频' }}
          <input v-if="mediaType === 1" type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" multiple @change="pick" />
          <input v-else type="file" accept="video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov" @change="pick" />
        </label>
      </div>
      <template v-if="!post">
        <label for="form-folder">文件夹名字</label>
        <input id="form-folder" v-model="folderName" type="text" maxlength="64" />
        <p class="muted" style="margin: 6px 0 0">用户保存的就是这个文件夹。以后可以改名。</p>
      </template>
      <p v-if="error" class="err">{{ error }}</p>
      <p class="row" style="margin-top: 20px">
        <button class="primary" :disabled="busy || (post && !dirty)">保存草稿</button>
        <button type="button" :disabled="busy" @click="close">取消</button>
        <button v-if="post?.draft" type="button" class="last" :disabled="busy" @click="discard">放弃修改</button>
      </p>
      <p v-if="post?.was_live" class="muted">只改正文和图片，发布时间不变；加了新视频并通过才会更新。</p>
    </form>
  </dialog>
  <Look v-if="look" v-bind="look" @close="look = undefined" />
</template>
