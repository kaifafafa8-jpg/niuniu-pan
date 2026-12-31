<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { followed, followsSent, loadFollowed, request, type Page, type Post } from './api'
import PostCard from './PostCard.vue'
import { token } from './shell'
import { notify, returns } from './ui'

// One scrolling list of posts, newest first, in the order the server gives. It loads itself.
// fresh: it starts from the first page, at its opening, 重试 or a refresh. own, pins: see PostCard.vue.
const props = defineProps<{ path: string; active: boolean; own?: boolean; pins?: boolean }>()
const emit = defineEmits<{ fresh: [] }>()

const posts = shallowRef<Post[] | null>(null)
const next = ref<string | null>(null)
const failed = ref(false)
const refreshing = ref(false)
let seq = 0

// The first page replaces the list, any other goes under it. Only the newest answer counts, so no next page
// is asked for during a refresh: the refresh would be the one thrown away.
let busy = false
// The return this list is as fresh as.
let known = 0
async function load(cursor = '') {
  const n = ++seq
  busy = true
  failed.value = false
  if (!cursor) {
    known = returns.value
    // Not for the page of a KOL: the row under it would come back in another order.
    if (!props.own || !followed.value) loadFollowed()
    emit('fresh')
  }
  try {
    // Or an author followed a moment ago would be missing.
    if (props.path.includes('following')) await followsSent()
    const page = await request<Page<Post>>('GET', `${props.path}${cursor && `${props.path.includes('?') ? '&' : '?'}cursor=${encodeURIComponent(cursor)}`}`)
    if (n !== seq) return
    // Whoever scrolled on meanwhile would end up in the middle of the new list.
    if (!cursor && posts.value) scroller.value!.scrollTop = 0
    posts.value = cursor ? [...posts.value!, ...page.items] : page.items
    next.value = page.next_cursor
  } catch {
    if (n !== seq) return
    // A refresh that failed leaves the old list, and says so where the user is looking.
    if (posts.value && !cursor) notify('刷新失败，请重试')
    else failed.value = true
  }
  busy = false
}
function more() {
  if (!busy && next.value) load(next.value)
}

// The installed web page and the Android app have no reload button, so the list has to offer one: pull
// down at the top, or tap the tab once more.
async function refresh() {
  scroller.value!.scrollTop = 0
  refreshing.value = true
  await load()
  refreshing.value = false
}
defineExpose({ refresh })
// Another list in the same place. Nothing of the last one may be taken for it.
watch(() => props.path, () => {
  posts.value = next.value = null
  load()
})
// What came before the shell said who the user is does not know what is in 网盘 already.
watch(token, () => load())
// Not while a page, a picture or a film lies over it: then as soon as that closes.
watch([returns, () => props.active], () => props.active && known !== returns.value && refresh())

const scroller = ref<HTMLElement>()
let end: HTMLElement | null = null
let observer: IntersectionObserver | undefined
onMounted(() => {
  // Two screens ahead, so the end is rarely seen.
  observer = new IntersectionObserver(([e]) => e.isIntersecting && more(), { root: scroller.value, rootMargin: '0px 0px 1600px' })
  scroller.value!.addEventListener('touchmove', pull, { passive: false })
  load()
})
onBeforeUnmount(() => {
  seq++
  observer!.disconnect()
})
// The first 关注 and the last 取消 make the row of KOLs at the top come and go. The post being looked at stays where it
// is: Chrome sees to that itself, an iPhone does not.
watch(() => !!followed.value?.length, async () => {
  const post = scroller.value?.querySelector('.post')
  if (!post || !scroller.value!.scrollTop) return
  const was = post.getBoundingClientRect().top
  await nextTick()
  scroller.value!.scrollTop += post.getBoundingClientRect().top - was
})

// Called at every render, so it is watched anew after each page: a page shorter than the margin would
// never report again.
const watchEnd = (el: unknown) => {
  if (end) observer?.unobserve(end)
  end = el as HTMLElement | null
  if (end) observer?.observe(end)
}

// Pulling down at the top. It becomes a pull only when the first movement goes down, so a swipe along
// the pictures stays a swipe.
const TRIGGER = 64
const pulled = ref(0)
let start: { x: number; y: number } | null = null
let pulling = false
function touch(e: TouchEvent) {
  pulling = false
  start = scroller.value!.scrollTop <= 0 && e.touches.length === 1 && !refreshing.value ? { x: e.touches[0].clientX, y: e.touches[0].clientY } : null
}
function pull(e: TouchEvent) {
  if (!start) return
  const dx = e.touches[0].clientX - start.x, dy = e.touches[0].clientY - start.y
  if (!pulling) {
    if (Math.abs(dx) < 6 && Math.abs(dy) < 6) return
    if (dy <= Math.abs(dx)) return void (start = null)
    pulling = true
  }
  e.preventDefault()
  pulled.value = Math.min(Math.max(dy, 0) * 0.45, TRIGGER * 1.4)
}
function release() {
  if (pulling && pulled.value >= TRIGGER) refresh()
  start = null
  pulling = false
  pulled.value = 0
}
</script>

<template>
  <div ref="scroller" class="posts" @touchstart.passive="touch" @touchend="release" @touchcancel="release">
    <slot />
    <div class="pull" :class="{ rest: !pulled }" :style="{ height: `${refreshing ? 48 : pulled}px` }">
      <i class="spin dark" :class="{ still: !refreshing }" :style="{ opacity: refreshing ? 1 : pulled / TRIGGER, transform: refreshing ? undefined : `rotate(${pulled * 4}deg)` }" />
    </div>
    <template v-if="posts">
      <PostCard v-for="p in posts" :key="p.id" :post="p" :active="active" :own="own" :pins="pins" />
      <slot v-if="!posts.length" name="empty"><p class="tail">还没有帖子</p></slot>
    </template>
    <p v-if="failed" class="load-error">加载失败<button @click="next && posts ? more() : load()">重试</button></p>
    <div v-else-if="!posts || next" :ref="watchEnd" class="tail" :class="{ first: !posts }"><i class="spin dark" /></div>
    <p v-else-if="posts.length" class="tail">没有更多了</p>
  </div>
</template>

<style>
.posts { height: 100%; overflow: hidden auto; overscroll-behavior-y: contain; padding-bottom: var(--under); }
.pull { display: flex; align-items: center; justify-content: center; overflow: hidden; }
.pull.rest { transition: height .2s; }
/* As high as the list, so that what stands above it stays where it is until the posts are there. */
.tail.first { min-height: 100%; }
.tail { display: flex; justify-content: center; padding: 28px 20px; color: var(--muted); font-size: 13px; }
</style>
