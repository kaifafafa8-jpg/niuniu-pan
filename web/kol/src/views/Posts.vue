<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { api, errorText, fetchAll, pager, poll, run, type Folder, type KolPost } from '../api'
import { postStatus, time } from '../format'
import { active, cancel, uploads } from '../upload'
import PostForm from './PostForm.vue'

const posts = ref<KolPost[]>([])
const folders = ref<Folder[]>([])
const error = ref('')
const free = computed(() => folders.value.filter(f => !f.post_id))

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

poll(load, () => posts.value.some(p => p.status === 2 || p.edit_status === 2 || unseen(p)))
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
// The files are all sent, but the reload that should show it has failed.
const unseen = (p: KolPost) => (p.status === 1 || p.edit_status === 1) && !sending(p).length && !lost.value.has(p.id)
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
  p.status === 1 ? progress(p, '', '请删除帖子后重新发布') : { text: postStatus[p.status], bad: p.status === 3 }
function editState(p: KolPost): State | null {
  if (p.edit_status === null) return null
  if (p.edit_status === 3) return { text: `新版${failure(p) ?? '处理失败'}，线上还是旧版，请重新编辑`, bad: true }
  const s = p.edit_status === 2 ? { text: '新版处理中', bad: false } : progress(p, '新版', '线上还是旧版，请重新编辑')
  return s.bad || p.status === 5 ? s : { ...s, text: `${s.text}，完成后恢复显示` } // hidden: publishing shows it again
}

const setHidden = (p: KolPost, hidden: boolean) => run(error, load, () => api('PUT', `/posts/${p.id}/hidden`, { hidden }))
const setPinned = (p: KolPost, pinned: boolean) => run(error, load, () => api('PUT', `/posts/${p.id}/pinned`, { pinned }))

function remove(p: KolPost) {
  if (!confirm('删除这条帖子？文件夹和已保存它的用户不受影响。')) return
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
    <p class="muted">置顶的帖子在你的主页排第一，最多 1 条，置顶新的会替换旧的。</p>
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
        <td class="wrap" style="white-space: pre-wrap"><span v-if="p.pinned" class="tag pin">置顶</span>{{ p.text.length > 80 ? p.text.slice(0, 80) + '…' : p.text }}</td>
        <td class="narrow">{{ p.folder.name }}</td>
        <td>
          <span :class="{ err: state(p).bad }">{{ state(p).text }}</span>
          <div v-if="editState(p)" class="note muted" :class="{ err: editState(p)!.bad }">{{ editState(p)!.text }}</div>
        </td>
        <td class="muted narrow">{{ time(p.published_at) }}</td>
        <td class="actions many">
          <template v-if="p.status >= 5">
            <button :disabled="editState(p)?.bad === false" @click="edit(p)">编辑</button>
            <button v-if="p.pinned" @click="setPinned(p, false)">取消置顶</button>
            <button v-else-if="p.status === 5" @click="setPinned(p, true)">置顶</button>
          </template>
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
    <p v-if="editing.edit_status" class="muted">上一次修改没有成功，这里是线上的版本。</p>
    <PostForm ref="form" :post="editing" :folders="[]" @done="dialog!.close()">
      <button type="button" @click="close">取消</button>
      <span class="muted">重新发布后，{{ editing.status === 6 ? '帖子恢复显示，' : '' }}发布时间变成现在。</span>
    </PostForm>
  </dialog>
</template>
