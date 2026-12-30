<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { me, result } from '../api'
import { find, retry } from '../connect'
import { notify, openSheet, owned, tab, toDrive, visit } from '../ui'

// 发现 is a page of another domain in an iframe (contract: postMessage protocol). It is never taken down,
// only moved away, so it keeps its place, unless its domain changes. What it may ask for: a token good only for
// follows, the sheet to save a folder or to buy it, a folder that is in 网盘, and to have the tab bar out of its way.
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
  visit.value = null
  clearTimeout(timer)
  if (state.value === 'loading') timer = window.setTimeout(() => (state.value = 'failed'), 10000)
}
watch(find, start)
start() // not once it is mounted: the frame would be there by then, on its way, and be made anew

const say = (message: object) => frame.value?.contentWindow?.postMessage(message, find.value!)
const isId = (id: unknown): id is string => typeof id === 'string' && /^\d+$/.test(id)
// Its buttons count only while the user sees it.
const inFront = () => route.name !== 'save' && !route.query.sheet && (visit.value ? covered.value : tab.value === 'discover' && route.path === '/')
function receive(e: MessageEvent) {
  const page = frame.value?.contentWindow
  if (e.origin !== find.value || !page || e.source !== page) return
  const { type, on, folder_id, kol_id } = e.data ?? {}
  if (type === 'ready') {
    clearTimeout(timer)
    state.value = 'ready'
    say({ type: 'auth', discover_token: me.value!.discover_token })
  } else if (type === 'cover') {
    covered.value = on === true
    if (!on) visit.value = null
  } else if (!isId(folder_id) || !inFront()) return
  else if (type === 'save') router.push(`/save/${folder_id}`)
  else if (type === 'buy') openSheet(router, { sheet: 'buy', fid: folder_id })
  else if (type === 'view' && (kol_id === undefined || isId(kol_id))) {
    toDrive(kol_id ? { kid: kol_id, fid: folder_id } : { saved: folder_id })
    say({ type: 'home' })
  }
}

// The sheet has closed. Still here: a film that stopped for it goes on. After 立即查看 or 查看资源 the page goes back to
// its first view, or what is open there would take the next presses of the back key in 网盘.
const sheet = computed(() => route.name === 'save' || route.query.sheet === 'buy')
watch(sheet, on => on || say({ type: tab.value === 'discover' || visit.value ? 'resume' : 'home' }))
// The button of the post changes at once.
watch(result, r => r?.status === 'paid' && r.order.resource && (owned.value = { fid: r.order.resource.fid, on: true }))
watch(owned, o => say({ type: 'owned', folder_id: o!.fid, on: o!.on }), { flush: 'sync' })
watch(visit, kol => {
  if (!kol) return
  if (state.value === 'ready') return say({ type: 'kol', ...kol })
  visit.value = null
  notify('加载失败，请重试')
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
    <iframe v-if="find" ref="frame" :key="attempt" :class="{ under: sheet }" :src="find" title="发现" sandbox="allow-scripts allow-same-origin" allow="autoplay" />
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
