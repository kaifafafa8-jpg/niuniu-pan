<script setup lang="ts">
import { computed, onUnmounted, ref, useId, watch } from 'vue'
import { api, errorText, type Upload } from '../../shared/client'
import { cancel, send } from '../../shared/upload'
import type { Folder, KolPost } from '../types'

// The form of a post: a new one, or the one given, whose folder cannot change.
const { post } = defineProps<{ post?: KolPost; folders: Folder[] }>()
const emit = defineEmits<{ done: [] }>()

// One picture or video of the form: already in the post (slot is its place there) or picked just now.
type Medium = { url: string; name: string; slot?: number; file?: File }
const live = (type: number, urls: (string | null)[]): Medium[] =>
  post?.media_type === type ? urls.map((url, slot) => ({ url: url!, name: `第 ${slot + 1} 个`, slot })) : []

const field = useId() // the form can be on the page twice
const folderId = ref('')
const text = ref(post?.text ?? '')
const mediaType = ref(post?.media_type ?? 0)
// Kept apart, so that trying another type and coming back loses nothing.
const images = ref(live(1, post?.image_small_urls ?? []))
const video = ref(live(2, [post?.video_url ?? null]))
const media = computed(() => [[], images.value, video.value][mediaType.value])
const error = ref('')
const busy = ref(false)
watch([text, mediaType, images, video], () => (error.value = ''), { deep: true })

const picked: string[] = []
onUnmounted(() => picked.forEach(url => URL.revokeObjectURL(url)))

function pick(ev: Event) {
  const input = ev.target as HTMLInputElement
  const added = [...(input.files ?? [])].map(file => ({ file, name: file.name, url: URL.createObjectURL(file) }))
  input.value = '' // the same file can be picked again after it was taken out
  picked.push(...added.map(m => m.url))
  if (mediaType.value === 2) video.value = added
  else images.value.push(...added)
}

// Checked here so that a doomed upload never starts: the worker would reject the file only after the
// post exists, leaving a failed post to delete.
function check(): string {
  const MB = 1024 * 1024
  const size = (m: Medium) => m.file?.size ?? 0
  if (mediaType.value === 0 && !text.value.trim()) return '纯文字帖必须有正文'
  if (mediaType.value === 1) {
    if (media.value.length < 1 || media.value.length > 9) return `请选择 1–9 张图片，现在是 ${media.value.length} 张`
    const big = media.value.find(m => size(m) > 20 * MB)
    if (big) return `每张图片不超过 20MB：${big.name}`
  }
  if (mediaType.value === 2) {
    if (!media.value.length) return '请选择 1 个视频'
    if (size(media.value[0]) > 50 * MB) return '视频不超过 50MB'
  }
  return ''
}

type Answer = { post: KolPost; uploads: Upload[] }

async function submit() {
  error.value = check()
  if (error.value) return
  const chosen = [...media.value] // what the server is told now is what is sent, whatever is clicked meanwhile
  const body = { text: text.value, media_type: mediaType.value, media_count: chosen.length }
  busy.value = true
  try {
    const r = await (post
      ? api<Answer>('PUT', `/posts/${post.id}`, { ...body, keep: chosen.flatMap(m => m.slot ?? []) })
      : api<Answer>('POST', '/posts', { ...body, folder_id: folderId.value }))
    if (post) cancel(`post:${post.id}:`) // files of an earlier edit that are still on their way
    const { id } = r.post // a new one if the post was not online: then the edit has taken its place already
    // uploads has one entry for each new file, in the order of the form.
    chosen.filter(m => m.file).forEach((m, n) => send(`post:${id}:${n}`, m.file!, r.uploads[n]))
    emit('done')
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

const dirty = () => text.value !== (post?.text ?? '') || mediaType.value !== (post?.media_type ?? 0) ||
  media.value.some(m => m.file) || media.value.length !== [0, post?.image_small_urls.length, 1][mediaType.value]
defineExpose({ dirty })
</script>

<template>
  <form @submit.prevent="submit">
    <template v-if="post">
      <label>挂载的文件夹</label>
      <p style="margin: 0">{{ post.folder.name }}<span class="muted">（不能更换。要换文件夹，请删除后重新发帖）</span></p>
    </template>
    <template v-else>
      <label :for="`${field}-folder`">挂载的文件夹（每个文件夹只能挂一条帖子）</label>
      <select :id="`${field}-folder`" v-model="folderId" required>
        <option value="" disabled>{{ folders.length ? '选择文件夹' : '没有可用的文件夹，先去【文件】新建' }}</option>
        <option v-for="f in folders" :key="f.id" :value="f.id">{{ f.name }}</option>
      </select>
    </template>
    <label :for="`${field}-text`">正文</label>
    <textarea :id="`${field}-text`" v-model="text" maxlength="2000" />
    <label>媒体</label>
    <div>
      <label class="choice"><input v-model="mediaType" type="radio" :value="0" />纯文字</label>
      <label class="choice"><input v-model="mediaType" type="radio" :value="1" />图片（1–9 张，每张不超过 20MB）</label>
      <label class="choice"><input v-model="mediaType" type="radio" :value="2" />视频（1 个，不超过 50MB）</label>
    </div>
    <div v-if="mediaType" class="media">
      <figure v-for="(m, i) in media" :key="m.url">
        <video v-if="mediaType === 2" :src="m.url" muted playsinline preload="metadata" />
        <img v-else-if="m.file" :src="m.url" alt="" />
        <img v-else v-picture="m.url" :alt="m.name" />
        <button type="button" :aria-label="`移除${m.name}`" @click="media.splice(i, 1)">✕</button>
        <!-- The only sign of what was picked when the browser cannot show it (heic, mkv). -->
        <figcaption v-if="m.file" class="muted">{{ m.name }}</figcaption>
      </figure>
      <label v-if="mediaType === 2 || media.length < 9" class="btn add">
        {{ mediaType === 1 ? '添加图片' : media.length ? '更换视频' : '选择视频' }}
        <input v-if="mediaType === 1" type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" multiple @change="pick" />
        <input v-else type="file" accept="video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov" @change="pick" />
      </label>
    </div>
    <p v-if="error" class="err">{{ error }}</p>
    <p class="row" style="margin-top: 20px">
      <button class="primary" :disabled="busy">提交审核</button>
      <slot />
    </p>
  </form>
</template>
