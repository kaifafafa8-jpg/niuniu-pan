<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { ApiError, api, errorText, newest } from '../../shared/client'
import { some } from '../../shared/kinds'
import { onBack } from '../actions'
import { dragSort } from '../dragsort'
import type { KolPost } from '../types'
import Home from './Home.vue'

// The order of the published paid posts in 付费精品 on the KOL's page. Everything else about them is done in 帖子.
const posts = ref<KolPost[]>([])
let kept: KolPost[] = [] // in the order that the server has
const { load, error: readError } = newest(() => api<{ items: KolPost[] }>('GET', '/paid'), r => ((posts.value = kept = r.items), (read.value = true)))
const read = ref(false)
onMounted(load)
onBack(() => saving.value || dragging.value !== null || load())

const list = ref<HTMLElement | null>(null)
const saving = ref(false)
const said = ref('')
const error = ref('')
const { dragging, grab } = dragSort(posts, list, async () => {
  saving.value = true
  said.value = error.value = ''
  try {
    await api('PUT', '/paid-order', { post_ids: posts.value.map(p => p.id) })
    kept = posts.value
    said.value = '顺序已保存，用户现在看到的就是这个顺序。'
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'INVALID_STATE' ? '已发布的付费帖有变化，已刷新，请重新调整。' : errorText(e)
    posts.value = kept
    await load()
  }
  saving.value = false
})
watch(dragging, id => id && (said.value = ''))

const home = ref(false)
</script>

<template>
  <section>
    <div class="row head"><h2>付费精品</h2><button class="end" @click="home = true">查看主页</button></div>
    <p class="muted">这里只管顺序：你主页【付费精品】分栏从上到下就是这个顺序。新发布的在最上面，置顶在那里不起作用。发帖、改价、隐藏都在【帖子】里。</p>
    <p v-if="error || readError" class="err" role="status">{{ error || readError }}</p>
    <p v-else-if="said" class="said" role="status">{{ said }}</p>
    <p v-if="read && !posts.length" class="empty">还没有已发布的付费帖。在【帖子】里发一条，类型选“付费帖”，通过审核后出现在这里。</p>
    <p v-else-if="posts.length > 1" class="muted">{{ saving ? '保存中…' : '按住左侧把手拖动，松手即保存。' }}</p>
    <ol ref="list" class="sortlist" :class="{ dragging: dragging !== null }">
      <li v-for="(p, i) in posts" :key="p.id" :data-id="p.id" :class="{ lifted: p.id === dragging }">
        <span class="handle" :class="{ off: saving }" aria-label="拖动排序" @pointerdown="!saving && grab($event, p.id)">
          <svg viewBox="0 0 10 16" width="10" height="16" aria-hidden="true">
            <circle v-for="(c, i) in [[2, 3], [8, 3], [2, 8], [8, 8], [2, 13], [8, 13]]" :key="i" :cx="c[0]" :cy="c[1]" r="1.4" fill="currentColor" />
          </svg>
        </span>
        <span class="muted place">{{ i + 1 }}</span>
        <div class="cover small">
          <img v-if="p.live!.image_small_urls[0]" v-picture="p.live!.image_small_urls[0]" alt="" />
          <video v-else-if="p.live!.video_url" :src="p.live!.video_url" preload="metadata" />
        </div>
        <RouterLink class="title" :to="`/posts/${p.id}`">{{ p.folder_name }}</RouterLink>
        <span class="muted">{{ some(p.videos.live, p.media) }}</span>
        <b class="price">¥{{ p.price }}</b>
      </li>
    </ol>
  </section>
  <Home v-if="home" @close="home = false" />
</template>

<style>
.sortlist .place { width: 1.5em; text-align: right; font-variant-numeric: tabular-nums; }
.sortlist .price { min-width: 4em; text-align: right; font-variant-numeric: tabular-nums; }
</style>
