<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, newest, pager, poll } from '../../shared/client'
import { time } from '../../shared/format'
import { grades } from '../../shared/grades'
import { kinds } from '../../shared/kinds'
import { active } from '../../shared/upload'
import { actions } from '../actions'
import { gradeOf, moving, ofPost, ofVideos, online, why } from '../state'
import { latest, lists, type Counts, type KolPost, type List } from '../types'
import Home from './Home.vue'
import PostActions from './PostActions.vue'
import PostForm from './PostForm.vue'

const words: Record<List, { hint: string; none: string; when?: string }> = {
  draft: { hint: '草稿只有你看得到。资源帖至少传 1 个视频、付费帖至少传 1 个视频或 1 张图片，才能提交审核；普通帖随时可以提交。', none: '没有草稿。点右上角“发帖”写一条。', when: '保存时间' },
  waiting: { hint: '审核员下结论前可以取消送审。取消后再提交，要重新排队。', none: '没有在等审核的帖子。', when: '提交时间' },
  rejected: { hint: '改好后再提交审核。', none: '没有未通过的帖子。' },
  published: { hint: '置顶的帖子排在你主页【全部】和【免费资源】的最前面，可以置顶多条，后置顶的在上面。', none: '还没有已发布的帖子。', when: '发布时间' },
  hidden: { hint: '隐藏的帖子不在发现页显示，付费帖也不能再买；保存过、买过的用户照常能看。', none: '没有隐藏的帖子。', when: '发布时间' },
}
const names = Object.keys(lists) as List[]
const route = useRoute()
const router = useRouter()
const list = computed(() => names.find(n => n === route.query.list)) // in the address, so that the way back leads here
const counts = ref<Counts>()
const posts = ref<KolPost[]>([])
const shown = ref<List>() // the list that posts are from

const on = actions(() => load(), () => [counts.value?.waiting.count, ...posts.value.map(p => p.sent_at)].join())
const { said, error, act } = on
const { load: readRows, error: rowsError, more, next, again } = pager<KolPost>(() => `/posts?list=${list.value}`, posts)
const { load: readCounts, error: countsError } = newest(() => api<Counts>('GET', '/posts/counts'), n => (counts.value = n))
async function load() {
  await (list.value ? Promise.all([readRows(), readCounts()]) : first())
}
// Without a list in the address, the first one that has something in it: they stand in the order a post goes through them.
async function first() {
  await readCounts()
  if (!list.value && route.path === '/posts') await router.replace({ query: { list: names.find(n => counts.value?.[n].count) ?? 'draft' } })
}
watch(posts, () => (shown.value = list.value))
watch(list, (now, before) => {
  if (!now) return first()
  if (before) said.value = error.value = ''
  again()
  readCounts()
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

const home = ref(false)

// Of a post that is online, what users see; of any other, what was saved last.
const content = (p: KolPost) => (online(p) ? p.live! : latest(p))
const short = (text: string) => (text.length > 80 ? `${text.slice(0, 80)}…` : text)
const at = (p: KolPost) => time({ draft: p.saved_at, waiting: p.sent_at, rejected: null, published: p.published_at, hidden: p.published_at }[p.list])
</script>

<template>
  <section>
    <div class="row head">
      <h2>帖子</h2>
      <button class="primary" @click="form = {}">发帖</button>
    </div>
    <p class="muted">帖子和文件夹里的内容一起审核，通过后用户才看得到。</p>
    <p v-if="error || rowsError || countsError" class="err" role="status">{{ error || rowsError || countsError }}</p>
    <p v-else-if="said" class="said" role="status">{{ said }}</p>

    <div class="tabs">
      <RouterLink v-for="n in names" :key="n" :to="{ query: { list: n } }" :class="{ on: n === list }">
        {{ lists[n] }}<b v-if="counts?.[n].count">{{ counts[n].count }}</b><i v-if="counts?.[n].red" title="有内容要处理" />
      </RouterLink>
    </div>
    <template v-if="shown && shown === list">
      <div class="row"><span class="muted">{{ words[shown].hint }}</span><button v-if="shown === 'published'" class="end" @click="home = true">查看主页</button></div>
      <dl v-if="shown === 'published'" class="rules">
        <dt>等级由审核员定：</dt>
        <div v-for="g in grades" :key="g.grade"><dt>{{ g.name }}</dt><dd>{{ g.where }}</dd></div>
      </dl>
      <div v-if="posts.length" class="scroll"><table>
        <tr><th></th><th>正文</th><th>文件夹</th><th>状态</th><th v-if="words[shown].when">{{ words[shown].when }}</th><th></th></tr>
        <tr v-for="p in posts" :key="p.id">
          <td style="width: 64px">
            <!-- A block, or Safari ends the cell under the picture instead of with the row. -->
            <RouterLink :to="`/posts/${p.id}`" style="display: block" tabindex="-1" aria-hidden="true">
              <img v-if="content(p).image_small_urls[0]" v-picture="content(p).image_small_urls[0]" class="thumb" alt="" />
              <video v-if="content(p).video_url" :src="content(p).video_url!" class="thumb" preload="metadata" />
            </RouterLink>
          </td>
          <td class="wrap text" style="white-space: pre-wrap"><span class="tag kind" :class="p.kind">{{ kinds[p.kind] }}</span><span v-if="p.pinned" class="tag pin">置顶</span><RouterLink :to="`/posts/${p.id}`" :class="{ muted: !content(p).text }">{{ short(content(p).text) || '（没有正文）' }}</RouterLink></td>
          <td v-if="!p.media" class="narrow folder muted">没有文件夹</td>
          <td v-else class="narrow folder">
            <RouterLink :to="`/posts/${p.id}`">{{ p.folder_name }}</RouterLink>
            <div v-if="p.price">¥{{ p.price }}</div>
            <div v-for="line in ofVideos(p)" :key="line.tab" :class="line.tone"><RouterLink :to="`/posts/${p.id}?tab=${line.tab}`">{{ line.text }}</RouterLink></div>
          </td>
          <td class="state">
            <div v-for="line in ofPost(p)" :key="line.text" :class="line.tone">{{ line.text }}</div>
            <div v-if="gradeOf(p)">等级：{{ gradeOf(p) }}</div>
          </td>
          <td v-if="words[shown].when" class="muted narrow">{{ at(p) }}</td>
          <td class="actions many">
            <PostActions :post="p" :on="on" @edit="form = { post: p }" />
            <div class="muted note">{{ why(p) }}</div>
          </td>
        </tr>
      </table></div>
      <p v-else class="empty">{{ words[shown].none }}</p>
      <p v-if="more"><button @click="next">加载更多</button></p>
    </template>
  </section>

  <PostForm v-if="form" :post="form.post" @saved="saved" @close="form = undefined, load()" />
  <Home v-if="home" @close="home = false" />
</template>

<style>
.rules { display: flex; flex-wrap: wrap; gap: 4px 24px; margin: 8px 0 0; color: var(--muted); font-size: 13px; }
.rules div { display: flex; gap: 6px; }
.rules div dt { color: var(--ink); font-weight: 600; }
.rules dd { margin: 0; }
</style>
