<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { sure } from '../../shared/Ask.vue'
import { api, pager, poll } from '../../shared/client'
import { time } from '../../shared/format'
import { active, cancel as stop } from '../../shared/upload'
import { actions } from '../actions'
import { busy as sending, moving, ofPost, ofVideos, seen, unsent } from '../state'
import { latest, lists, type Counts, type KolPost, type List } from '../types'
import PostForm from './PostForm.vue'

const words: Record<List, { hint: string; none: string; when?: string }> = {
  draft: { hint: '草稿只有你看得到。至少传 1 个视频，才能提交审核。', none: '没有草稿。点右上角“发帖”写一条。', when: '保存时间' },
  waiting: { hint: '审核员下结论前可以取消送审。取消后再提交，要重新排队。视频处理失败的会退回原来的列表。', none: '没有在等审核的帖子。', when: '提交时间' },
  rejected: { hint: '改好后再提交审核。', none: '没有未通过的帖子。' },
  published: { hint: '置顶的帖子排在你主页的最前面，可以置顶多条，后置顶的在上面。', none: '还没有已发布的帖子。', when: '发布时间' },
  hidden: { hint: '隐藏的帖子不在发现页显示；保存过文件夹的用户照常能看。', none: '没有隐藏的帖子。', when: '发布时间' },
}
const names = Object.keys(lists) as List[]
const route = useRoute()
const router = useRouter()
const list = computed(() => names.find(n => n === route.query.list)) // in the address, so that the way back leads here
const counts = ref<Counts>()
const posts = ref<KolPost[]>([])
const shown = ref<List>() // the list that posts are from

const { said, error, busy, act, submit, cancel } = actions(() => load())
const rows = pager<KolPost>(() => `/posts?list=${list.value}`, posts, error)
const { more, next } = rows
async function readCounts() {
  counts.value = await api<Counts>('GET', '/posts/counts').catch(() => counts.value)
}
async function load() {
  await (list.value ? Promise.all([rows.load(), readCounts()]) : first())
}
// Without a list in the address, the first one that has something in it: they stand in the order a post goes through them.
async function first() {
  await readCounts()
  if (!list.value) await router.replace({ query: { list: names.find(n => counts.value?.[n]) ?? 'draft' } })
}
watch(posts, seen)
watch(list, async (now, before) => {
  if (!now) return first()
  if (before) said.value = ''
  await Promise.all([rows.again(), readCounts()])
  if (now === list.value) shown.value = now
}, { immediate: true })
poll(load, () => posts.value.some(moving))
watch(active, load) // includes uploads started before the KOL left this page and came back

const form = ref<{ post?: KolPost }>()
async function saved(text: string) {
  const fresh = !form.value?.post
  form.value = undefined
  if (fresh && list.value !== 'draft') await router.push({ query: { list: 'draft' } })
  await act(async () => {}, text)
}

// Something in this list was turned down or could not be processed, and nobody tells the KOL.
const alert = (n: List) => counts.value && (n === 'draft' || n === 'published' || n === 'hidden') && counts.value[`${n}_alert`]
const setHidden = (p: KolPost, hidden: boolean) => act(() => api('PUT', `/posts/${p.id}/hidden`, { hidden }))
const setPinned = (p: KolPost, pinned: boolean) => act(() => api('PUT', `/posts/${p.id}/pinned`, { pinned }))
const count = (p: KolPost) => Object.values(p.videos).reduce((sum, n) => sum + n)
async function remove(p: KolPost) {
  const n = count(p)
  if (!(await sure('删除这条帖子？', `文件夹“${p.folder_name}”${n ? `和里面的 ${n} 个视频` : ''}会一起删除，不能恢复。`, '删除', true))) return
  act(async () => {
    await api('DELETE', `/posts/${p.id}`)
    stop(`post:${p.version}:`)
    stop(`video:${p.id}:`)
  }, '已删除。', '没有删除：这条帖子刚有变化。')
}

// Of a post that is online, what users see; of any other, what was saved last.
const content = (p: KolPost) => (p.published_at ? p : latest(p))
const short = (text: string) => (text.length > 80 ? `${text.slice(0, 80)}…` : text)
const at = (p: KolPost) => time({ draft: p.saved_at, waiting: p.sent_at, rejected: null, published: p.published_at, hidden: p.published_at }[p.list])
</script>

<template>
  <section>
    <div class="row head">
      <h2>帖子</h2>
      <button class="primary" @click="form = {}">发帖</button>
    </div>
    <p class="muted">帖子和文件夹里的视频一起审核，通过后用户才看得到。</p>
    <p v-if="error" class="err" role="status">{{ error }}</p>
    <p v-else-if="said" class="said" role="status">{{ said }}</p>

    <div class="tabs">
      <RouterLink v-for="n in names" :key="n" :to="{ query: { list: n } }" :class="{ on: n === list }">
        {{ lists[n] }}<b v-if="counts?.[n]" :class="{ err: n === 'rejected' }">{{ counts[n] }}</b>
        <i v-if="alert(n)" title="有内容要处理" />
      </RouterLink>
    </div>
    <template v-if="shown && shown === list">
      <p class="muted">{{ words[shown].hint }}</p>
      <div v-if="posts.length" class="scroll"><table>
        <tr><th></th><th>正文</th><th>文件夹</th><th>状态</th><th v-if="words[shown].when">{{ words[shown].when }}</th><th></th></tr>
        <tr v-for="p in posts" :key="p.id">
          <td style="width: 64px">
            <img v-if="content(p).image_small_urls[0]" v-picture="content(p).image_small_urls[0]" class="thumb" alt="" />
            <video v-if="content(p).video_url" :src="content(p).video_url!" class="thumb" preload="metadata" />
          </td>
          <td class="wrap text" style="white-space: pre-wrap"><span v-if="p.pinned" class="tag pin">置顶</span>{{ short(content(p).text) }}</td>
          <td class="narrow folder">
            <RouterLink :to="`/posts/${p.id}`">{{ p.folder_name }}</RouterLink><span class="muted">{{ count(p) ? ` · ${count(p)} 个视频` : '' }}</span>
            <div v-for="line in ofVideos(p)" :key="line.text" class="note" :class="line.tone"><RouterLink :to="`/posts/${p.id}?tab=${line.tab}`">{{ line.text }}</RouterLink></div>
          </td>
          <td class="state">
            <div v-for="line in ofPost(p)" :key="line.text" :class="line.tone">{{ line.text }}</div>
          </td>
          <td v-if="words[shown].when" class="muted narrow">{{ at(p) }}</td>
          <td class="actions many">
            <button v-if="p.sent_at" :disabled="busy" @click="cancel(p)">取消送审</button>
            <button v-if="unsent(p)" :class="{ primary: !p.todo }" :disabled="busy || !!p.todo" @click="submit(p)">提交审核</button>
            <button v-if="!p.sent_at" :disabled="busy || sending(p)" @click="form = { post: p }">编辑</button>
            <button v-if="p.pinned" :disabled="busy" @click="setPinned(p, false)">取消置顶</button>
            <button v-else-if="p.list === 'published'" :disabled="busy" @click="setPinned(p, true)">置顶</button>
            <button v-if="p.list === 'published'" :disabled="busy" @click="setHidden(p, true)">隐藏</button>
            <button v-if="p.list === 'hidden'" :disabled="busy" @click="setHidden(p, false)">取消隐藏</button>
            <button v-if="!p.was_live && !p.sent_at" :disabled="busy" @click="remove(p)">删除</button>
          </td>
        </tr>
      </table></div>
      <p v-else class="empty">{{ words[shown].none }}</p>
      <p v-if="more"><button @click="next">加载更多</button></p>
    </template>
  </section>

  <PostForm v-if="form" :post="form.post" @saved="saved" @close="form = undefined, load()" />
</template>
