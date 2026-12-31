<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { sure } from '../../shared/Ask.vue'
import { ApiError, api, errorText, newKey, unanswered, type Upload } from '../../shared/client'
import { kinds, thing, type Kind, type Media } from '../../shared/kinds'
import { cancel, send } from '../../shared/upload'
import { ofPost, online } from '../state'
import { latest, PRICE, type KolPost } from '../types'
import Look, { type Seen } from './Look.vue'

const about: Record<Kind, string> = {
  resource: '带一个视频文件夹，用户点【获取资源】免费保存到网盘。',
  plain: '没有文件夹，只为曝光。用户点【进入主页】到你的主页。',
  paid: '带一个文件夹和价格，用户点【购买资源】付款后才能看。',
}

// Writes a new post, whose folder is made with it, or changes the one given. Either way it only saves: what users see
// changes when it has been sent in and has passed.
const { post } = defineProps<{ post?: KolPost }>()
const emit = defineEmits<{ saved: [string]; close: [] }>()
// What the form began with. A save names its version, so that it never replaces one that was saved elsewhere since.
const from = shallowRef<KolPost>()
const w = computed(() => from.value && latest(from.value))

// One picture or video of the form: already in the post (slot is its place there), picked just now, or neither: it was
// never uploaded completely and has to be picked again.
type Medium = { key: number; name: string; url?: string; slot?: number; file?: File }
let made = 0
const there = (type: number, urls: (string | null)[]): Medium[] =>
  w.value?.media_type === type ? urls.map((url, slot) => ({ key: ++made, name: `第 ${slot + 1} 个`, ...(url && { url, slot }) })) : []

const mediaType = ref(0)
// Kept apart, so that trying another type and coming back loses nothing.
const images = ref<Medium[]>([])
const video = ref<Medium[]>([])
const media = computed(() => [[], images.value, video.value][mediaType.value])
function begin(p?: KolPost) {
  from.value = p
  mediaType.value = w.value?.media_type ?? 0
  images.value = there(1, w.value?.image_small_urls ?? [])
  video.value = there(2, [w.value?.video_url ?? null])
}
begin(post)
const text = ref(w.value?.text ?? '')
// Of a new post only: its kind and what its folder holds stay as they are, the name and the price have buttons of their own.
const kind = ref<Kind>('resource')
const holds = ref<Media>('video')
const folderName = ref('')
const price = ref('')
const title = computed(() => (kind.value === 'paid' ? '标题' : '文件夹名字'))
const error = ref('')
const refused = ref(false) // it is no longer what the form began with
const busy = ref(false)
watch([text, mediaType, images, video, kind, holds, folderName, price], () => (error.value = ''), { deep: true })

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
    items: all.map(m => (mediaType.value === 2 ? { film: m.url } : { picture: m.url, large: m.slot === undefined ? null : w.value!.image_urls[m.slot] })),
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
    if (!media.value.length || lost >= 0) return '请选择 1 个短片'
    if (size(media.value[0]) > 50 * MB) return '短片不超过 50MB'
  }
  if (post || kind.value === 'plain') return ''
  if (!folderName.value.trim()) return `请输入${title.value}`
  if ([...folderName.value.trim()].length > 64) return `${title.value}不超过 64 个字`
  if (kind.value === 'paid' && !RegExp(`^${PRICE.pattern}$`).test(price.value)) return PRICE.rule
  return ''
}

const key = newKey()
const frozen = ref(false) // the new post is there, perhaps: only the very same may be sent again
type Answer = { post: KolPost; uploads: (Upload | null)[] }

// Does it, and closes the form with these words.
async function go(what: () => Promise<unknown>, done: string) {
  busy.value = true
  error.value = ''
  try {
    await what()
    emit('saved', done)
  } catch (e) {
    refused.value = e instanceof ApiError && e.code === 'INVALID_STATE'
    frozen.value ||= !post && unanswered(e)
    if (!refused.value) error.value = errorText(e) + (frozen.value ? '。再点一次“保存草稿”，不会存成两条。' : '')
  } finally {
    busy.value = false
  }
}

async function save() {
  error.value = check()
  if (error.value) return
  const chosen = [...media.value] // what the server is told now is what is sent, whatever is clicked meanwhile
  const body = { text: text.value, media_type: mediaType.value }
  const folder = { resource: { folder_name: folderName.value, media: 'video' }, plain: {}, paid: { folder_name: folderName.value, price: +price.value, media: holds.value } }[kind.value]
  await go(async () => {
    const r = await (from.value
      ? api<Answer>('PUT', `/posts/${from.value.id}`, { ...body, from: from.value.version, keep: chosen.map(m => m.slot ?? null) })
      : api<Answer>('POST', '/posts', { ...body, key, media_count: chosen.length, kind: kind.value, ...folder }))
    if (from.value) cancel(`post:${from.value.version}:`) // what is left of an upload that failed
    r.uploads.forEach((up, slot) => up && send(`post:${r.post.version}:${slot}`, chosen[slot].file!, up))
  }, post ? '草稿已保存。' : kind.value === 'plain' ? '草稿已保存，可以提交审核了。' : `草稿已保存。下一步：点${title.value}，上传${holds.value === 'picture' && kind.value === 'paid' ? '图片' : '视频'}。`)
}

async function discard() {
  if (!(await sure('放弃修改？', '修改版会删除，用户看到的内容不变。', '放弃修改', true))) return
  await go(async () => {
    await api('DELETE', `/posts/${post!.id}/draft`)
    cancel(`post:${from.value!.version}:`)
  }, '已放弃修改。')
}

// Goes on from the post as it is now. His words stay; its pictures or film are those saved last.
async function refresh(read: Promise<KolPost>) {
  busy.value = true
  try {
    begin(await read)
    refused.value = false
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

const dirty = computed(() => text.value !== (w.value?.text ?? '') || !!folderName.value || !!price.value || mediaType.value !== (w.value?.media_type ?? 0) ||
  media.value.some(m => m.file) || media.value.length !== [0, w.value?.image_small_urls.length, 1][mediaType.value])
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
    <p v-for="l in from && ofPost(from).filter(l => l.tone === 'err')" :key="l.text" class="err">{{ l.text }}</p>
    <p v-if="from && online(from)" class="muted">用户现在看到的还是线上版。保存后点“提交审核”，通过了才换成新版。</p>
    <form @submit.prevent="save">
      <fieldset :disabled="frozen">
        <template v-if="!post">
          <label>帖子类型（发了不能改）</label>
          <div>
            <label v-for="(name, k) in kinds" :key="k" class="choice"><input v-model="kind" type="radio" :value="k" />{{ name }}</label>
          </div>
          <p class="muted" style="margin: 6px 0 0">{{ about[kind] }}</p>
        </template>
        <label>正文形式</label>
        <div>
          <label class="choice"><input v-model="mediaType" type="radio" :value="0" />纯文字</label>
          <label class="choice"><input v-model="mediaType" type="radio" :value="1" />图片（1–9 张，每张不超过 20MB）</label>
          <label class="choice"><input v-model="mediaType" type="radio" :value="2" />短片（1 个，不超过 50MB）</label>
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
            {{ mediaType === 1 ? '添加图片' : media.length ? '更换短片' : '选择短片' }}
            <input v-if="mediaType === 1" type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" multiple @change="pick" />
            <input v-else type="file" accept="video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov" @change="pick" />
          </label>
        </div>
        <template v-if="!post && kind !== 'plain'">
          <label for="form-folder">{{ title }}</label>
          <input id="form-folder" v-model="folderName" type="text" maxlength="64" />
          <p class="muted" style="margin: 6px 0 0">{{ kind === 'paid' ? '付款弹窗和用户的网盘里显示这个标题，帖子上不显示。以后可以改。' : '用户保存的就是这个文件夹。以后可以改名。' }}</p>
        </template>
        <template v-if="!post && kind === 'paid'">
          <label for="form-price">金额（元）</label>
          <input id="form-price" v-model="price" type="text" inputmode="numeric" maxlength="4" style="width: 9em" />
          <p class="muted" style="margin: 6px 0 0">整数，1 到 9999。随时可以改，马上生效，只影响新订单。</p>
          <label>文件夹里放（发了不能改）</label>
          <div>
            <label class="choice"><input v-model="holds" type="radio" value="video" />视频</label>
            <label class="choice"><input v-model="holds" type="radio" value="picture" />图片</label>
          </div>
        </template>
      </fieldset>
      <p v-if="error" class="err">{{ error }}</p>
      <p v-if="refused" class="err" role="alert">
        没有成功：这条帖子在别处改过，或者正在等审核。你打的字还在。
        <button type="button" :disabled="busy" @click="refresh(api('GET', `/posts/${post!.id}`))">刷新后再改</button>
      </p>
      <p v-else-if="from?.sent_at" class="err" role="alert">
        这条帖子正在等审核，要改先取消送审。
        <button type="button" :disabled="busy" @click="refresh(api('PUT', `/posts/${post!.id}/sent`, { sent: false }))">取消送审</button>
      </p>
      <p v-else-if="from !== post" class="muted">已刷新：图片、短片是最后保存的那一版，正文还是你打的。最后保存的正文是：<br />{{ w!.text || '（没有正文）' }}</p>
      <p class="row" style="margin-top: 20px">
        <button class="primary" :disabled="busy || (post && !dirty) || !!from?.sent_at">保存草稿</button>
        <button type="button" :disabled="busy" @click="close">取消</button>
        <button v-if="from?.live && from.draft && !from.sent_at" type="button" :disabled="busy" @click="discard">放弃修改</button>
      </p>
      <p v-if="post?.live" class="muted">只改正文和图片，发布时间不变{{ post.media ? `；加了新${thing(post.media)}并通过才会更新` : '' }}。</p>
    </form>
  </dialog>
  <Look v-if="look" v-bind="look" @close="look = undefined" />
</template>

<style>
fieldset { margin: 0; padding: 0; min-width: 0; border: none; }
fieldset:disabled { opacity: .5; }
</style>
