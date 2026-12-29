<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { me } from '../api'
import { find, retry } from '../connect'
import { tab } from '../ui'

// 发现 is a page of another domain in an iframe (contract: postMessage protocol). It is never taken down,
// only moved away, so it keeps its place, unless its domain changes. What it may ask for: a token good only for
// follows, the save sheet for a folder, and to have the tab bar out of its way.
const covered = defineModel<boolean>('covered', { required: true })
const route = useRoute()
const router = useRouter()
const frame = ref<HTMLIFrameElement>()
const attempt = ref(0)
const state = ref<'loading' | 'ready' | 'failed'>('loading')

// ready is the only sign: whether a page of another domain has loaded cannot be seen from here.
let timer = 0
function start() {
  attempt.value++
  state.value = find.value === '' ? 'failed' : 'loading'
  covered.value = false
  clearTimeout(timer)
  if (state.value === 'loading') timer = window.setTimeout(() => (state.value = 'failed'), 10000)
}
watch(find, start)
start() // not once it is mounted: the frame would be there by then, on its way, and be made anew

function receive(e: MessageEvent) {
  const page = frame.value?.contentWindow
  if (e.origin !== find.value || !page || e.source !== page) return
  const { type, on, folder_id } = e.data ?? {}
  if (type === 'ready') {
    clearTimeout(timer)
    state.value = 'ready'
    page.postMessage({ type: 'auth', discover_token: me.value!.discover_token }, find.value)
  } else if (type === 'cover') covered.value = on === true
  else if (type === 'save' && /^\d+$/.test(folder_id) && tab.value === 'discover' && route.path === '/' && !route.query.sheet) router.push(`/save/${folder_id}`)
}

// The save sheet has closed. Still here: a film that stopped for it goes on. After 立即查看 the page goes back to
// its first view, or what is open there would take the next presses of the back key in 网盘.
watch(() => route.name, (_, before) => {
  if (before === 'save') frame.value?.contentWindow?.postMessage({ type: tab.value === 'discover' ? 'resume' : 'home' }, find.value!)
})

onMounted(() => addEventListener('message', receive))
onBeforeUnmount(() => {
  removeEventListener('message', receive)
  clearTimeout(timer)
})
</script>

<template>
  <section class="discover">
    <!-- No allow-top-navigation: a script slipped into a post must not lead the shell to a look-alike. -->
    <iframe v-if="find" ref="frame" :key="attempt" :class="{ under: route.name === 'save' }" :src="find" title="发现" sandbox="allow-scripts allow-same-origin" allow="autoplay" />
    <p v-if="state === 'loading'" class="loading">加载中…</p>
    <p v-else-if="state === 'failed'" class="load-error">加载失败<button @click="retry(() => state === 'failed' && start())">重试</button></p>
  </section>
</template>

<style>
/* As wide as the screen, not a column: a picture or video there fills the screen, also of a phone held
   sideways. The page keeps its own column. */
.layer.discover { max-width: none; border: 0; overflow: hidden; }
.discover iframe { position: absolute; width: 100%; height: 100%; border: 0; }
/* The sheet lets taps through while it slides in; they must not close the picture below it. */
.discover iframe.under { pointer-events: none; }
.discover p { position: relative; max-width: min(440px, 100% - 40px); margin: calc(var(--top) + 30vh) auto 0; }
</style>
