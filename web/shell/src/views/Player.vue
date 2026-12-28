<script lang="ts">
// Where to go on after 重新登录, which builds the whole app anew: the video and its position.
let kept = { vid: '', at: 0 }
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import Hls from 'hls.js/light'
import { state, type Video } from '../api'
import { retry } from '../connect'
import Cover from '../Cover.vue'
import SortMenu from '../SortMenu.vue'
import { duration } from '../ui'

// The page only plays: which video, its link and the list all come from the folder page below it.
const props = defineProps<{
  vid: string; link: { vid: string; url: string } | null; pending: string
  name: string; videos: Video[]; fresh: (v: Video) => boolean; sorts: Record<string, string>
}>()
const emit = defineEmits<{ play: [vid: string]; close: [] }>()
const sort = defineModel<string>('sort', { required: true })
const title = computed(() => props.videos.find(v => v.id === props.vid)?.title ?? '')

const video = ref<HTMLVideoElement>()
const list = ref<HTMLElement>()

// What the controls show. at follows the playback, or the finger while it drags the bar.
const paused = ref(true)
const waiting = ref(true)
const failed = ref(false)
const muted = ref(false)
const at = ref(0)
const total = ref(0)

let hls: Hls | null = null
let { vid: loaded, at: resumeAt } = kept
kept = { vid: '', at: 0 }
let gone = false

function attach() {
  const { link } = props
  if (link?.vid !== props.vid) return
  stop()
  if (loaded !== link.vid) resumeAt = at.value = total.value = 0
  loaded = link.vid
  failed.value = false
  waiting.value = true
  const v = video.value!
  v.addEventListener('loadedmetadata', () => {
    if (resumeAt) v.currentTime = resumeAt
    resumeAt = 0
  }, { once: true })
  // iPhone Safari has no MediaSource and plays HLS itself; everything else uses hls.js.
  if ('MediaSource' in window) {
    hls = new Hls()
    // Only fatal errors count. Before one, hls.js retries a failed segment for about 30 s while up to
    // 30 s of buffer keeps playing, so a short drop, or a link expiring mid-play, rarely shows at all.
    hls.on(Hls.Events.ERROR, (_, d) => d.fatal && fail())
    hls.loadSource(link.url)
    hls.attachMedia(v)
  } else {
    v.src = link.url
  }
  start()
}

// A phone may refuse to start without a tap on this very page; then the big play mark waits for one.
function start() {
  video.value!.play().catch(e => {
    if (e.name === 'NotAllowedError') waiting.value = false
  })
}

const position = () => video.value!.currentTime || resumeAt

// Keeps the position: 重试 asks the server for a new link and goes on from here. The same for no network
// and for a link past its 6 hours; a kicked device gets a 401 on that request and leaves for its screen.
function fail() {
  if (failed.value || gone) return
  resumeAt = position()
  stop()
  failed.value = true
}

function stop() {
  const v = video.value
  if (hls) hls.destroy()
  else if (v?.getAttribute('src')) {
    v.removeAttribute('src')
    v.load()
  }
  hls = null
  // The bar may vanish under the finger, and then nobody reports the end of the drag.
  dragging = false
}

// The controls stay while paused, otherwise they leave after 3 seconds; a tap on the picture toggles them.
const awake = ref(true)
let sleep = 0
function wake() {
  awake.value = true
  clearTimeout(sleep)
  sleep = window.setTimeout(() => (awake.value = dragging), 3000)
}
const tapPicture = () => (awake.value && !paused.value ? (awake.value = false) : wake())

const toggle = () => (video.value!.paused ? start() : video.value!.pause())

function seek(to: number) {
  at.value = video.value!.currentTime = Math.min(Math.max(to, 0), total.value)
}
// The six jumps are for finding a scene; the bar alone moves several seconds per pixel in a long video.
const jumps = [[['10m', -600], ['1m', -60], ['10s', -10]], [['10s', 10], ['1m', 60], ['10m', 600]]] as const

// The last events of a closed player arrive after its element is gone.
function read() {
  const v = video.value
  if (!v) return
  paused.value = v.paused
  total.value = v.duration || 0
  if (!dragging) at.value = v.currentTime
}

// While the controls are hidden the bar still takes a drag, but a tap there only brings them back.
let dragging = false
let pressed = 0
function drag(e: PointerEvent) {
  const bar = e.currentTarget as HTMLElement
  if (e.type === 'pointerdown') {
    bar.setPointerCapture(e.pointerId)
    pressed = e.clientX
  }
  if (!total.value || !bar.hasPointerCapture(e.pointerId)) return
  dragging ||= awake.value || paused.value || Math.abs(e.clientX - pressed) > 8
  if (!dragging) return
  wake()
  const r = bar.firstElementChild!.getBoundingClientRect()
  at.value = Math.min(Math.max((e.clientX - r.left) / r.width, 0), 1) * total.value
  if (e.type === 'pointerup') {
    dragging = false
    seek(at.value)
  }
}
function dropped() {
  dragging = false
  read()
}

// Full screen is the whole document, not the player alone: a notice has to show there too.
const full = ref(false)
const fullChanged = () => (full.value = !!document.fullscreenElement)
async function fullscreen() {
  if (full.value) return void document.exitFullscreen()
  const v = video.value as HTMLVideoElement & { webkitEnterFullscreen?(): void }
  // An iPhone gives full screen to the video alone, with the system's own controls.
  if (!document.documentElement.requestFullscreen) return v.webkitEnterFullscreen?.()
  await document.documentElement.requestFullscreen()
  // Without this a wide video stays a narrow strip on a phone held upright. Browsers may refuse.
  const o = screen.orientation as ScreenOrientation & { lock?(to: string): Promise<void> }
  if (v.videoWidth > v.videoHeight) o.lock?.('landscape').catch(() => {})
}
// 返回 leaves full screen first, then the page.
const back = () => (full.value ? document.exitFullscreen() : emit('close'))

// A phone turned sideways is too low for the page below the picture, so the picture takes the screen.
const sideways = matchMedia('(orientation: landscape) and (max-height: 480px)')
const turned = ref(sideways.matches)
const turn = () => (turned.value = sideways.matches)

watch([() => props.link, () => props.vid], attach, { flush: 'post' })
onMounted(() => {
  attach()
  wake()
  document.addEventListener('fullscreenchange', fullChanged)
  sideways.addEventListener('change', turn)
  // Opened from the middle of a long folder: start the list at this video, next to its neighbours. After
  // a reload the list arrives later than the page.
  const show = () => list.value!.querySelector('.on')?.scrollIntoView({ block: 'center' })
  watch(() => props.videos.length > 0, show, { immediate: true, flush: 'post' })
})
onBeforeUnmount(() => {
  gone = true
  if (state.value !== 'ready') kept = { vid: props.vid, at: position() }
  clearTimeout(sleep)
  stop()
  document.removeEventListener('fullscreenchange', fullChanged)
  sideways.removeEventListener('change', turn)
  if (document.fullscreenElement) document.exitFullscreen()
})
</script>

<template>
  <section class="layer player">
    <div class="stage" :class="{ filled: full || turned, off: !awake && !paused && !failed }">
      <header class="subhead" @click="wake">
        <button class="plain back" aria-label="返回" @click="back"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg></button>
        <p class="player-title">{{ title }}</p>
      </header>

      <div class="frame" @click="tapPicture">
        <!-- An error event with no error in the element is about a poster: the one a WebView puts here itself. -->
        <video
          ref="video" playsinline preload="auto" :muted="muted"
          @play="read(); wake()" @pause="read" @emptied="read" @timeupdate="read" @durationchange="read"
          @waiting="waiting = true" @playing="waiting = false" @canplay="waiting = false"
          @error="video!.error && fail()"
        />
        <div v-if="failed" class="failed" @click.stop>
          <p>播放失败</p>
          <!-- By the time the drive has answered, another video may be playing. -->
          <button :disabled="!!pending" @click="retry(() => failed && emit('play', vid))">重试</button>
        </div>
        <template v-else>
          <i v-if="waiting" class="spin centre" />
          <button v-else-if="paused" class="plain disc centre" aria-label="播放" @click.stop="toggle"><i class="tri" /></button>
          <div class="controls" @click.stop="wake">
            <!-- Its own click handler is not for the click: without one, Chrome on Android gives a touch on the
                 bar to the nearest thing that has one, which is a button below. -->
            <div class="bar" @click.stop="wake" @pointerdown="drag" @pointermove="drag" @pointerup="drag" @pointercancel="dropped">
              <div class="track"><div class="done" :style="{ width: `${total ? (at / total) * 100 : 0}%` }" /></div>
            </div>
            <div class="line">
              <button class="plain" :aria-label="paused ? '播放' : '暂停'" @click="toggle">
                <svg viewBox="0 0 24 24" aria-hidden="true"><path v-if="paused" class="solid" d="M8 5.5v13l10.5-6.5z" /><path v-else class="solid" d="M7 5.5h3.4v13H7zM13.6 5.5H17v13h-3.4z" /></svg>
              </button>
              <span class="clock">{{ duration(Math.floor(at)) }} / {{ duration(Math.floor(total)) }}</span>
              <button class="plain" :aria-label="muted ? '打开声音' : '关闭声音'" @click="muted = !muted">
                <svg viewBox="0 0 24 24" aria-hidden="true"><path class="solid" d="M4 9.5h3.5L12 5.5v13l-4.5-4H4z" /><path v-if="muted" d="m16 9.5 5 5m0-5-5 5" /><path v-else d="M15.5 9a4.2 4.2 0 0 1 0 6M18 6.5a8 8 0 0 1 0 11" /></svg>
              </button>
              <button class="plain" :aria-label="full ? '退出全屏' : '全屏'" :disabled="!total" @click="fullscreen">
                <svg viewBox="0 0 24 24" aria-hidden="true"><path v-if="full" d="M9.5 4.5v5h-5M14.5 4.5v5h5M9.5 19.5v-5h-5M14.5 19.5v-5h5" /><path v-else d="M4.5 9.5v-5h5M19.5 9.5v-5h-5M4.5 14.5v5h5M19.5 14.5v5h-5" /></svg>
              </button>
            </div>
          </div>
        </template>
      </div>

      <div class="jumps" @click="wake">
        <div v-for="(group, i) in jumps" :key="i" class="group">
          <button v-for="[text, sec] in group" :key="text" class="plain" :disabled="!total || failed" :aria-label="`${sec < 0 ? '后退' : '前进'} ${text}`" @click="seek(video!.currentTime + sec)">
            {{ sec < 0 ? (sec === -600 ? '«' : '‹') : '' }} {{ text }} {{ sec > 0 ? (sec === 600 ? '»' : '›') : '' }}
          </button>
        </div>
      </div>
    </div>

    <div class="listhead">
      <h2>{{ name }}</h2>
      <SortMenu v-model="sort" :items="sorts" />
    </div>
    <ul ref="list" class="queue">
      <li v-for="v in videos" :key="v.id" :class="{ on: v.id === vid }" @click="v.id !== vid && emit('play', v.id)">
        <Cover :video="v" :busy="pending === v.id" />
        <p class="title" :class="{ new: fresh(v) }">{{ v.title }}</p>
      </li>
    </ul>
  </section>
</template>

<style>
.player { z-index: 30; display: flex; flex-direction: column; overflow: hidden; }
.player-title { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }

/* Selected text would be dragged along by the mouse in place of the bar. */
.stage { flex: none; -webkit-user-select: none; user-select: none; }
.frame { position: relative; aspect-ratio: 16 / 9; overflow: hidden; background: #000; color: #fff; }
.frame video { position: absolute; width: 100%; height: 100%; }
.centre { --disc: 60px; position: absolute; z-index: 1; left: 50%; top: 50%; }
.spin.centre { margin: -14px 0 0 -14px; pointer-events: none; }
.frame .disc { background: rgba(31, 30, 29, .7); }
.failed {
  position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 14px;
  background: #000;
}
.failed button { background: none; border-color: rgba(255, 255, 255, .4); color: #fff; }

.controls {
  position: absolute; left: 0; right: 0; bottom: 0; transition: opacity .2s;
  padding: 0 calc(env(safe-area-inset-right, 0px) + 8px) 4px calc(env(safe-area-inset-left, 0px) + 8px);
  background: linear-gradient(transparent, rgba(0, 0, 0, .6));
}
.stage.off .controls { opacity: 0; pointer-events: none; }
/* 44px high for a finger; it takes a drag even while hidden, see drag(). The track starts
   25px in, because a swipe from the very edge of the screen is the system's own 返回. */
.bar { padding: 28px 17px 13px; cursor: pointer; touch-action: none; pointer-events: auto; }
.track { height: 3px; border-radius: 2px; background: rgba(255, 255, 255, .35); }
.done { position: relative; height: 100%; border-radius: 2px; background: #fff; }
.done::after { content: ''; position: absolute; right: -6px; top: -4.5px; width: 12px; height: 12px; border-radius: 50%; background: #fff; }
.line { display: flex; align-items: center; }
.line button { display: flex; align-items: center; justify-content: center; width: 44px; height: 40px; color: #fff; }
.line button:active { background: none; opacity: .6; }
.line svg { width: 24px; height: 24px; fill: none; stroke: currentColor; stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; }
.line .solid { fill: currentColor; stroke: none; }
.clock { flex: 1; font-size: 13px; font-variant-numeric: tabular-nums; }

.jumps { display: flex; justify-content: space-between; gap: 12px; padding: 14px 20px; }
.group { flex: 1; max-width: 200px; display: flex; gap: 1px; border: 1px solid var(--line); border-radius: 8px; background: var(--line); overflow: hidden; }
.group button { flex: 1; height: 40px; border-radius: 0; background: var(--surface); font-size: 13px; font-variant-numeric: tabular-nums; }
.group button:active { background: var(--hover); }

/* Full screen, or a phone turned sideways: the same parts, laid over the picture. They come and go with
   the controls. 10s sits lowest on both sides, nearest to the thumbs. */
.filled { position: fixed; inset: 0; z-index: 2; color: #fff; }
.filled .frame { height: 100%; aspect-ratio: auto; }
.filled .subhead, .filled .group { transition: opacity .2s; }
.filled.off .subhead, .filled.off .group { opacity: 0; pointer-events: none; }
.filled .subhead {
  position: absolute; top: 0; left: 0; right: 0; z-index: 1; border: none;
  padding: calc(var(--top) + 4px) calc(env(safe-area-inset-right, 0px) + 16px) 20px calc(env(safe-area-inset-left, 0px) + 8px);
  background: linear-gradient(rgba(0, 0, 0, .6), transparent);
}
.filled .back { color: inherit; }
.filled .jumps { padding: 0; }
.filled .group {
  position: absolute; top: 50%; left: calc(env(safe-area-inset-left, 0px) + 16px); transform: translateY(-50%);
  flex-direction: column; border: none; background: none;
}
.filled .group:last-child { left: auto; right: calc(env(safe-area-inset-right, 0px) + 16px); flex-direction: column-reverse; }
.filled .group button { flex: none; width: 60px; height: 44px; background: rgba(31, 30, 29, .6); color: #fff; }
.filled .group button:active { background: rgba(31, 30, 29, .9); }
.filled .controls { padding-bottom: calc(var(--bottom) + 4px); }

.listhead { flex: none; display: flex; align-items: center; justify-content: space-between; gap: 16px; margin: 0 20px; border-bottom: 1px solid var(--line); }
.listhead h2 { min-width: 0; margin: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font: 600 16px/1.4 var(--serif); }
.queue { flex: 1; min-height: 0; overflow-y: auto; margin: 0; padding: 6px 0 calc(var(--bottom) + 16px); list-style: none; }
.queue li { display: flex; align-items: center; gap: 12px; padding: 6px 20px; cursor: pointer; }
.queue li:active, .queue li.on { background: var(--hover); }
.queue li.on .title { font-weight: 600; }
.queue .cover { --disc: 24px; flex: none; width: 112px; border-radius: 6px; }
.queue .time { right: 4px; bottom: 4px; padding: 0 5px; border-radius: 4px; font-size: 11px; line-height: 16px; }
.queue .title { font-size: 14px; }
</style>
