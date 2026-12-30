<script setup lang="ts">
import { computed, onMounted, ref, watch, watchEffect } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, api, errorText, newest, newKey, pager, poll, remove as del, unanswered, type Upload } from '../../shared/client'
import { rename as askName, sure } from '../../shared/Ask.vue'
import Cover from '../../shared/Cover.vue'
import { bytes, duration, time } from '../../shared/format'
import { thing } from '../../shared/kinds'
import { active, cancel as stop, send, uploads } from '../../shared/upload'
import { actions } from '../actions'
import { dragSort } from '../dragsort'
import { moving, ofPost, online, tabOf, tones, why } from '../state'
import { PRICE, tabs, type KolPost, type KolVideo, type Tab } from '../types'
import Look, { type Seen } from './Look.vue'
import PostActions from './PostActions.vue'
import PostCard from './PostCard.vue'
import PostForm from './PostForm.vue'

// A post by its folder: above what the KOL wrote, below the files, that is videos or pictures. A plain post ends above.
const props = defineProps<{ id: string }>()
const post = ref<KolPost>()
const videos = ref<KolVideo[]>([])
const MAX = 4 * 1024 ** 3
const MAX_PICTURE = 20 * 1024 ** 2
const IMAGES = 'image/jpeg,image/png,image/webp,image/heic,.heic'
const LOCKED = '待审核中，先取消送审。'
const paid = computed(() => post.value?.kind === 'paid')
const pictures = computed(() => post.value?.media === 'picture')
const what = computed(() => thing(post.value?.media ?? null))
const key = (videoID: string) => `video:${props.id}:${videoID}`
const coverKey = (videoID: string) => `cover:${videoID}`
const frontKey = `front:${props.id}` // the cover of the folder

const on = actions(() => load(), () => post.value?.sent_at)
const { said, error, act } = on
// Every page of them: the numbers on the tabs and the sorting need them all.
const { all, error: videosError, more } = pager<KolVideo>(() => `/posts/${props.id}/videos`, videos)
const { load: readPost, error: postError } = newest(() => api<KolPost>('GET', `/posts/${props.id}`), p => (post.value = p))
const read = computed(() => post.value && more.value !== undefined) // both, at least once
const load = async () => void (await Promise.all([all(), readPost()]))

poll(load, () => !!post.value && moving(post.value))
watch(active, load) // includes uploads started before the KOL left this page and came back
onMounted(load)

// Which videos are on the screen stands in the address. Without it, the first tab with something to do, or to see. After
// that only the KOL changes it: by a click on a tab, or by what he does (go).
const route = useRoute()
const router = useRouter()
const names = Object.keys(tabs) as Tab[]
const tab = computed(() => names.find(t => t === route.query.tab))
const inTab = (t?: Tab) => videos.value.filter(v => post.value && tabOf(v, post.value) === t)
const shown = computed(() => inTab(tab.value))
const here = () => route.params.id === props.id // the KOL may have left while something was on its way
watchEffect(() => {
  if (!read.value || !post.value!.media || tab.value || !here()) return
  router.replace({ query: { tab: (['todo', 'waiting', 'live', 'refused', 'failed'] as const).find(t => inTab(t).length) ?? 'todo' } })
})
const go = (t: Tab) => void (here() && inTab(t).length && router.replace({ query: { tab: t } }))

// What the list says of it; the list has a column for the time.
const state = computed(() => {
  const [first, ...rest] = ofPost(post.value!)
  return online(post.value!) ? [{ ...first, text: `${first.text} · 发布时间 ${time(post.value!.published_at)}` }, ...rest] : [first, ...rest]
})
const hint = computed(() =>
  sorting.value ? (saving.value ? '保存中…' : '按住左侧把手拖动，松手即保存。用户看到的默认顺序就是这个顺序。')
    : post.value?.sent_at ? `审核期间不能改正文、不能加${what.value}、不能删还没审的${what.value}。要改，先取消送审。`
      : pictures.value ? 'jpg、png、webp、heic，单张不超过 20MB，可多选。用户从上往下一张接一张地看大图。上传时不要关这个页面。'
        : 'mp4、mov、mkv、webm，单个不超过 4GB，可多选。上传时不要关这个页面。')
const editing = ref<KolPost>() // as it was when the KOL opened the form: this page reads it again behind the form
function saved(text: string) {
  editing.value = undefined
  act(async () => {}, text)
}

async function renameFolder() {
  const title = paid.value ? '标题' : '文件夹名字'
  const name = await askName(`改${title}`, title, post.value!.folder_name, 64)
  if (name) act(() => api('PATCH', `/posts/${props.id}`, { folder_name: name }))
}
async function changePrice() {
  const price = await askName('改金额', '金额（元）', String(post.value!.price), 4, { text: '马上生效，不用审核。只影响新订单，已经下的订单还是原来的价格。', ...PRICE })
  if (price) act(() => api('PATCH', `/posts/${props.id}`, { price: +price }), `金额已改为 ¥${+price}。`)
}

// A finished upload leaves its video transcoding, and a picture done; show that at once rather than "上传未完成" until the
// reload lands.
function uploaded(id: string) {
  const v = videos.value.find(v => v.id === id)
  if (v?.status === 1) v.status = pictures.value ? 5 : 2
}

const words = (v: KolVideo) =>
  v.status === 6 ? v.reason : v.status === 4 ? '处理失败，需要重新上传' : `${tabs[tabOf(v, post.value!)]}${v.status === 2 ? '（处理中）' : ''}`

// Files whose video may or may not have been made: no answer came back. Their keys make it safe to ask again.
type Picked = { file: File; key: string }
const unsure = ref<Picked[]>([])

function pick(ev: Event) {
  const input = ev.target as HTMLInputElement
  const files = [...(input.files ?? [])].map(file => ({ file, key: newKey() }))
  input.value = ''
  add(files)
}

// Every file gets its video record first, so all of them show up at once; the files then go up one
// after another, because parallel multi-GB uploads only compete for the same uplink.
async function add(files: Picked[]) {
  said.value = error.value = ''
  const queued: [string, File, Upload][] = []
  for (const { file, key: k } of files) {
    if (file.size > (pictures.value ? MAX_PICTURE : MAX)) {
      error.value = `「${file.name}」超过 ${pictures.value ? '20MB' : '4GB'}，未上传`
      continue
    }
    try {
      const { video, upload } = await api<{ video: KolVideo; upload: Upload | null }>('POST', `/posts/${props.id}/videos`, {
        key: k, title: file.name.slice(0, 128), size_bytes: file.size,
      })
      if (!upload) continue // it is there already
      uploads.set(key(video.id), { percent: 0, error: null }) // queued
      queued.push([video.id, file, upload])
    } catch (e) {
      const code = e instanceof ApiError && e.code
      if (code === 'UNAUTHENTICATED') return // already sent to the login page
      if (unanswered(e)) unsure.value.push({ file, key: k })
      else error.value = code === 'INVALID_STATE' ? LOCKED : `「${file.name}」：${errorText(e)}`
      if (code === 'INVALID_STATE') break
    }
  }
  await load()
  if (queued.length) go('todo')
  for (const [id, file, up] of queued) {
    if (uploads.has(key(id)) && (await send(key(id), file, up, !pictures.value))) uploaded(id) // gone: deleted while queued
  }
}

async function resume(v: KolVideo, ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  said.value = error.value = ''
  // A different file would otherwise start over under this video's token.
  if (file.size !== v.size_bytes) error.value = `「${file.name}」不是原来的文件`
  else if (await send(key(v.id), file, null, true)) uploaded(v.id)
}

async function rename(v: KolVideo) {
  const title = await askName('视频改名', '视频标题', v.title, 128)
  if (title) act(() => api('PATCH', `/videos/${v.id}`, { title }))
}

async function remove(v: KolVideo) {
  const lose = v.status !== 3 ? '' : paid.value ? '花钱买过的用户也将看不到。' : '保存过这个文件夹的用户也将看不到。'
  if (!(await sure(`删除${what.value}「${v.title}」？`, `${lose}删了不能恢复。`, '删除', true))) return
  act(() => {
    stop(key(v.id)) // first: the answer to the delete may get lost
    stop(coverKey(v.id))
    return del(`/videos/${v.id}`)
  }, '', LOCKED)
}

// The worker converts the cover before answering the last chunk, so success means it is live.
async function pickCover(of: string, key: string, ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  said.value = error.value = ''
  if (file.size > MAX_PICTURE) {
    error.value = `「${file.name}」超过 20MB，未上传`
    return
  }
  try {
    const { upload } = await api<{ upload: Upload }>('POST', `${of}/cover-upload`)
    await send(key, file, upload)
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'INVALID_STATE' ? '没有换封面：这个视频刚有变化。' : errorText(e)
  }
  await load()
}

// Reordering works on a copy of the whole folder (the server takes the full order at once), so list
// reloads while sorting cannot disturb a drag. Each drop saves at once; a refused save means the folder
// changed elsewhere, and the copy is rebuilt from the server. Videos that were turned down, or could not
// be processed, are not shown but keep their places: a reviewer may still let one pass.
let whole: KolVideo[] = []
const fixed = (v: KolVideo) => v.status === 4 || v.status === 6
const movable = computed(() => videos.value.filter(v => !fixed(v)))
function copy() {
  whole = videos.value
  order.value = [...movable.value]
}
const sorting = ref(false)
const saving = ref(false)
const order = ref<KolVideo[]>([])
const listEl = ref<HTMLElement | null>(null)
const { dragging, grab } = dragSort(order, listEl, saveOrder)

async function startSorting() {
  said.value = error.value = ''
  await all()
  if (videosError.value) return
  copy()
  sorting.value = true
}

async function saveOrder() {
  saving.value = true
  error.value = ''
  const moved = order.value.values()
  try {
    await api('PUT', `/posts/${props.id}/video-order`, { video_ids: whole.map(v => (fixed(v) ? v : moved.next().value!).id) })
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'INVALID_STATE' ? '文件夹里的内容有变化，已刷新，请重新调整' : errorText(e)
    await all()
    copy()
  } finally {
    saving.value = false
  }
}

function stopSorting() {
  sorting.value = false
  load()
}

const look = ref<{ items: Seen[]; at: number }>() // in a dialog, whatever happens to the page behind it
// A picture opens with the others of its tab beside it.
function view(v: KolVideo) {
  const all = shown.value.filter(v => v.picture_url)
  look.value = v.picture_url ? { items: all.map(v => ({ picture: v.picture_url!, name: v.title })), at: all.indexOf(v) }
    : { items: [{ film: `/api/v1/kol/hls/${v.id}.m3u8`, poster: v.cover_url, name: v.title }], at: 0 }
}
const gone = () => here() && router.replace({ path: '/posts', query: { list: post.value!.list } }) // deleted, with its folder
</script>

<template>
  <section>
    <RouterLink :to="{ path: '/posts', query: { list: post?.list } }" class="back">‹ 返回帖子列表</RouterLink>
    <div class="row head">
      <h2>帖子详情</h2>
      <span v-if="post" class="row end"><PostActions :post="post" :on="on" :gone="gone" @edit="editing = post" @sent="go($event ? 'waiting' : 'todo')" /></span>
    </div>
    <p v-if="error || postError || videosError" class="err" role="status">{{ error || postError || videosError }}</p>
    <p v-else-if="said" class="said" role="status">{{ said }}</p>
    <p v-if="unsure.length" class="err" role="status">
      {{ unsure.map(p => `「${p.file.name}」`).join('') }}没有传上去：网络或服务器出错了。 <button @click="add(unsure.splice(0))">重试</button>
    </p>
    <template v-if="post">
      <PostCard :post="post" :lines="state" :note="why(post)" @look="(items, at) => (look = { items, at })" />
      <p v-if="!post.media" class="muted">普通帖没有文件夹。用户点帖子上的【进入主页】，到你的主页。</p>
      <div v-else class="row folder">
        <Cover :url="post.cover_url" shape="square" />
        <template v-if="paid">
          <span class="muted">标题</span><h3>{{ post.folder_name }}</h3><button @click="renameFolder">改标题</button>
          <span class="muted">售价</span><h3>¥{{ post.price }}</h3><button @click="changePrice">改金额</button>
        </template>
        <template v-else><span class="muted">文件夹</span><h3>{{ post.folder_name }}</h3><button @click="renameFolder">改文件夹名字</button></template>
        <label class="btn">换封面<input type="file" :accept="IMAGES" @change="pickCover(`/posts/${post.id}`, frontKey, $event)" /></label>
        <span v-if="uploads.get(frontKey)" class="muted" :class="{ err: uploads.get(frontKey)!.error }">{{ uploads.get(frontKey)!.error ?? `上传中 ${uploads.get(frontKey)!.percent}%` }}</span>
        <span class="row end">
          <button v-if="sorting" class="primary" :disabled="saving || dragging !== null" @click="stopSorting">完成</button>
          <template v-else>
            <button v-if="movable.length > 1" @click="startSorting">调整顺序</button>
            <label class="btn" :class="{ off: post.sent_at }">
              上传{{ what }}<input type="file" :disabled="!!post.sent_at" :accept="pictures ? IMAGES : 'video/mp4,video/quicktime,video/x-matroska,video/webm,.mkv,.mov'" multiple @change="pick" />
            </label>
          </template>
        </span>
      </div>
      <template v-if="post.media">
        <p class="muted">{{ hint }}</p>
        <p class="muted">{{ pictures ? '' : '视频没有上传封面的，自动截取正中间的画面。' }}文件夹没有上传封面的，用第一{{ pictures ? '张图片' : '个视频的封面' }}，在用户的网盘里显示成正方形。</p>
      </template>
    </template>
    <ol v-if="sorting" ref="listEl" class="sortlist" :class="{ dragging: dragging !== null }">
      <li v-for="v in order" :key="v.id" :data-id="v.id" :class="{ lifted: v.id === dragging }">
        <span class="handle" :class="{ off: saving }" aria-label="拖动排序" @pointerdown="!saving && grab($event, v.id)">
          <svg viewBox="0 0 10 16" width="10" height="16" aria-hidden="true">
            <circle v-for="(c, i) in [[2, 3], [8, 3], [2, 8], [8, 8], [2, 13], [8, 13]]" :key="i" :cx="c[0]" :cy="c[1]" r="1.4" fill="currentColor" />
          </svg>
        </span>
        <Cover :url="v.cover_url" shape="small" />
        <span class="title">{{ v.title }}</span>
        <span class="muted">{{ tabs[tabOf(v, post!)] }}</span>
      </li>
    </ol>
    <template v-else-if="read && post?.media && tab">
      <div class="tabs">
        <RouterLink v-for="t in names" :key="t" :to="{ query: { tab: t } }" :class="{ on: t === tab }">
          {{ tabs[t] }}<b v-if="inTab(t).length" :class="{ err: t === 'refused' || t === 'failed' }">{{ inTab(t).length }}</b>
        </RouterLink>
      </div>
      <p v-if="tab === 'refused'" class="muted">未通过的{{ what }}用户看不到，也不会再次送审，不影响提交。只能查看和删除；要再发，重新上传。</p>
      <p v-if="tab === 'failed'" class="muted">这些{{ what }}没有处理成功（超过 24 小时没传完的也在这里），不会送审，用户看不到。重新上传一个，再把这里的删掉。</p>
      <p v-if="tab === 'failed' && post?.sent_at" class="muted">审核期间不能上传：等出结论后再传，或者先取消送审（再提交要重新排队）。</p>
      <div v-if="shown.length" class="scroll"><table>
        <tr><th>{{ pictures ? '图片' : '封面' }}</th><th>{{ pictures ? '文件名' : '标题' }}</th><th v-if="tab !== 'live'">{{ tab === 'refused' ? '原因' : '状态' }}</th><th v-if="!pictures">时长</th><th>大小</th><th>上传时间</th><th></th></tr>
        <tr v-for="v in shown" :key="v.id">
          <td>
            <Cover :url="v.cover_url" />
            <div v-if="uploads.get(coverKey(v.id))" class="muted" :class="{ err: uploads.get(coverKey(v.id))!.error }">
              {{ uploads.get(coverKey(v.id))!.error ?? `上传中 ${uploads.get(coverKey(v.id))!.percent}%` }}
            </div>
          </td>
          <td class="wrap">{{ v.title }}</td>
          <td v-if="tab !== 'live'" class="narrow">
            <div :class="tones[tab]">{{ words(v) }}</div>
            <template v-if="uploads.get(key(v.id))?.error === null">
              <progress max="100" :value="uploads.get(key(v.id))!.percent" /> {{ uploads.get(key(v.id))!.percent }}%
            </template>
            <template v-else-if="v.status === 1">
              <div>{{ uploads.get(key(v.id))?.error ?? '上传未完成' }}</div>
              <label v-if="!pictures" class="btn quiet">续传（选同一个文件）<input type="file" @change="resume(v, $event)" /></label>
              <div class="muted note">{{ pictures ? '' : '续传不了就' }}删除后重新上传</div>
            </template>
          </td>
          <td v-if="!pictures">{{ duration(v.duration_sec) }}</td>
          <td>{{ bytes(v.size_bytes) }}</td>
          <td class="muted narrow">{{ time(v.created_at) }}</td>
          <td class="actions many">
            <button v-if="pictures ? v.picture_url : [3, 5, 6].includes(v.status)" @click="view(v)">{{ pictures ? '看大图' : '播放' }}</button>
            <label v-if="!pictures && tab !== 'refused' && tab !== 'failed'" class="btn">封面<input type="file" :accept="IMAGES" @change="pickCover(`/videos/${v.id}`, coverKey(v.id), $event)" /></label>
            <button v-if="!pictures && tab !== 'refused' && tab !== 'failed'" @click="rename(v)">改名</button>
            <button v-if="tab !== 'waiting'" @click="remove(v)">删除</button>
          </td>
        </tr>
      </table></div>
      <p v-else class="empty">{{ videos.length ? `没有${tabs[tab]}的${what}。` : `文件夹里还没有${what}。` }}</p>
    </template>
  </section>

  <Look v-if="look" v-bind="look" @close="look = undefined" />
  <PostForm v-if="editing" :post="editing" @saved="saved" @close="editing = undefined, load()" />
</template>

<style>
.folder { margin-bottom: 6px; }
.folder h3 { margin: 0; min-width: 0; overflow-wrap: anywhere; }
.folder button + .muted { margin-left: 14px; }
.folder ~ .muted { margin: 0; }
</style>
