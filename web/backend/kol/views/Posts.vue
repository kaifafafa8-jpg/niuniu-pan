<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { api, errorText, fetchAll, pager, poll, run } from '../../shared/client'
import { time } from '../../shared/format'
import { active, cancel, uploads } from '../../shared/upload'
import { postStatus, type Folder, type KolPost } from '../types'
import PostForm from './PostForm.vue'

const posts = ref<KolPost[]>([])
const folders = ref<Folder[]>([])
const error = ref('')
const free = computed(() => folders.value.filter(f => !f.post_id))

const list = pager(() => '/posts', posts, error)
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

// Also in status 1: a post can stay there after its last file was sent (the worker retries a failed finish),
// and the reload at the end of an upload can fail.
poll(load, () => posts.value.some(p => [p.status, p.edit_status].some(s => s === 1 || s === 2 || s === 4)))
watch(active, load) // includes uploads started before the KOL left this page and came back
onMounted(load)

const created = ref(0) // a new form after each post
const editing = ref<KolPost>()
const dialog = ref<HTMLDialogElement>()
const form = ref<InstanceType<typeof PostForm>>()

async function edit(p: KolPost) {
  editing.value = p
  await nextTick()
  dialog.value!.showModal()
}
function close() {
  if (!form.value?.dirty() || confirm('放弃这次修改？')) dialog.value!.close()
}

const sending = (p: KolPost) => [...uploads.entries()].filter(([k]) => k.startsWith(`post:${p.id}:`)).map(([, v]) => v)
// Posts that wait for files this page is not sending: it was closed mid-upload. Judged as each list
// arrives, because after an upload ends its post still looks unfinished until the list is read again.
const lost = ref(new Set<string>())
watch(posts, all => (lost.value = new Set(all.filter(p => !sending(p).length).map(p => p.id))))
// Why the upload of a post failed. Once one file is refused, the others only get 上传已失效.
function failure(p: KolPost) {
  const errors = sending(p).flatMap(v => v.error ?? [])
  return errors.find(e => e !== '上传已失效') ?? errors[0]
}

// state is the status column. While an edit is on its way the post itself is still the old version, so
// its own status stays and the edit gets a second line.
type State = { text: string; bad: boolean }
function progress(p: KolPost, what: string, advice: string): State {
  const mine = sending(p)
  const failed = failure(p)
  if (failed) return { text: `${what}${failed}，${advice}`, bad: true }
  if (lost.value.has(p.id)) return { text: `${what}上传未完成，${advice}`, bad: true }
  const percent = mine.length ? mine.reduce((s, v) => s + v.percent, 0) / mine.length : 100
  return { text: `${what}上传中 ${Math.floor(percent)}%`, bad: false }
}
const state = (p: KolPost): State =>
  p.status === 1 ? progress(p, '', '请删除帖子后重新发布')
    : { text: postStatus[p.status] + (p.status === 7 ? `：${p.reason}` : ''), bad: p.status === 3 || p.status === 7 }
function editState(p: KolPost): State | null {
  if (p.edit_status === null) return null
  const down = p.status === 7 // taken down since: nothing is online, and the reason is the post's
  const advice = `${down ? '' : '线上还是旧版，'}请重新编辑`
  if (p.edit_status === 3) return { text: `新版${failure(p) ?? '处理失败'}，${advice}`, bad: true }
  if (p.edit_status === 7) return { text: down ? '新版也不通过' : `新版不通过：${p.reason}。线上还是旧版`, bad: true }
  const s = p.edit_status === 1 ? progress(p, '新版', advice)
    : { text: `新版${postStatus[p.edit_status]}${down ? '' : '，线上还是旧版'}`, bad: false }
  return s.bad || p.status !== 6 ? s : { ...s, text: `${s.text}，通过后恢复显示` } // hidden: publishing shows it again
}

const setHidden = (p: KolPost, hidden: boolean) => run(error, load, () => api('PUT', `/posts/${p.id}/hidden`, { hidden }))
const setPinned = (p: KolPost, pinned: boolean) => run(error, load, () => api('PUT', `/posts/${p.id}/pinned`, { pinned }))

function remove(p: KolPost) {
  if (!confirm(`删除这条帖子？文件夹和已保存它的用户不受影响。${p.published_at ? '再用这个文件夹发帖，发布时间不变。' : ''}`)) return
  run(error, load, async () => {
    // Not api.remove: NOT_FOUND may also mean that an edit has just replaced the post under a new id.
    await api('DELETE', `/posts/${p.id}`)
    cancel(`post:${p.id}:`)
  })
}
</script>

<template>
  <section>
    <h2>发帖</h2>
    <PostForm :key="created" :folders="free" @done="created++, load()" />
  </section>

  <section>
    <h3>我的帖子</h3>
    <p class="muted">帖子和文件夹里的视频一起审核，通过后用户才看得到。置顶的帖子排在你主页的最前面，可以置顶多条，后置顶的在上面。</p>
    <p v-if="error" class="err">{{ error }}</p>
    <div v-if="posts.length" class="scroll"><table>
      <tr><th></th><th>正文</th><th>文件夹</th><th>状态</th><th>发布时间</th><th></th></tr>
      <tr v-for="p in posts" :key="p.id">
        <td style="width: 64px">
          <template v-if="p.status >= 4">
            <img v-if="p.media_type === 1" v-picture="p.image_small_urls[0]" class="thumb" alt="" />
            <video v-if="p.media_type === 2 && p.video_url" :src="p.video_url" class="thumb" preload="metadata" />
          </template>
        </td>
        <td class="wrap" style="white-space: pre-wrap"><span v-if="p.pinned" class="tag pin">置顶</span>{{ p.text.length > 80 ? p.text.slice(0, 80) + '…' : p.text }}</td>
        <td class="narrow">{{ p.folder.name }}</td>
        <td>
          <span :class="{ err: state(p).bad }">{{ state(p).text }}</span>
          <div v-if="editState(p)" class="note muted" :class="{ err: editState(p)!.bad }">{{ editState(p)!.text }}</div>
        </td>
        <td class="muted narrow">{{ time(p.published_at) }}</td>
        <td class="actions many">
          <button v-if="p.status >= 4" :disabled="p.edit_status !== 4 && editState(p)?.bad === false" @click="edit(p)">编辑</button>
          <button v-if="p.pinned" @click="setPinned(p, false)">取消置顶</button>
          <button v-else-if="p.status === 5" @click="setPinned(p, true)">置顶</button>
          <button v-if="p.status === 5" @click="setHidden(p, true)">隐藏</button>
          <button v-if="p.status === 6" @click="setHidden(p, false)">取消隐藏</button>
          <button @click="remove(p)">删除</button>
        </td>
      </tr>
    </table></div>
    <p v-else class="empty">还没有帖子。</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </section>

  <!-- closedby: Chrome lets a page prevent cancel only once. cancel: the back button of Android, where closedby is unknown.
       Reload on close: the post may have been replaced under a new id meanwhile, by an edit on another device. -->
  <dialog v-if="editing" ref="dialog" aria-labelledby="edit-title" closedby="none" @keydown.esc.prevent="$event.isComposing || close()" @cancel.self.prevent="close" @close="editing = undefined, load()">
    <h3 id="edit-title">编辑帖子</h3>
    <p v-if="editing.edit_status" class="muted">{{ editing.edit_status === 4 ? '上一次修改还在等审核，再提交会替换它。' : editing.edit_status === 7 ? `上一次修改没通过审核${editing.status === 7 ? '' : `：${editing.reason}`}。` : '上一次修改没有成功。' }}这里是{{ editing.status === 7 ? '被下架' : '线上' }}的版本。</p>
    <PostForm ref="form" :post="editing" :folders="[]" @done="dialog!.close()">
      <button type="button" @click="close">取消</button>
      <span class="muted">{{ editing.status === 5 ? '审核通过前，用户看到的还是旧版。' : '' }}{{ editing.status === 6 ? '通过后，帖子恢复显示。' : '' }}{{ editing.published_at ? '编辑不改变发布时间，文件夹加了新视频才会更新。' : '' }}</span>
    </PostForm>
  </dialog>
</template>
