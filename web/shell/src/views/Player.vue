<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type Hls from 'hls.js/light'
import type { Video } from '../api'
import Cover from '../Cover.vue'
import SortMenu from '../SortMenu.vue'
import { duration } from '../ui'

// The page only plays: which video, its link and the list all come from the folder page below it.
const props = defineProps<{
  vid: string; link: { vid: string; url: string } | null; pending: string
  name: string; videos: Video[]; sorts: Record<string, string>
}>()
const emit = defineEmits<{ play: [vid: string]; close: [] }>()
const sort = defineModel<string>('sort', { required: true })
const title = computed(() => props.videos.find(v => v.id === props.vid)?.title ?? '')

const frame = ref<HTMLElement>()
const video = ref<HTMLVideoElement>()
const list = ref<HTMLElement>()

// What the controls show. at follows the playback, or the finger while it drags the bar.
const paused = ref(true)
const waiting = ref(true)
const failed = ref(false)
const muted = ref(false)
const full = ref(false)
const at = ref(0)
const total = ref(0)

let hls: Hls | null = null
let loaded = ''
let resumeAt = 0
let gone = false

async function attach() {
  const { link } = props
  if (link?.vid !== props.vid) return
  stop()
  if (loaded !== link.vid) resumeAt = at.value = total.value = 0
  loaded = link.vid
  failed.value = false
  waiting.value = true
  const v = video.value!
  v.addEventListener('loadedmetadata', () => resumeAt && (v.currentTime = resumeAt), { once: true })
  // iPhone Safari has no MediaSource and plays HLS itself (contract: iOS uses the system player);
  // everything else uses hls.js, loaded only here. Its worker is off: the page's CSP allows scripts
  // from this origin only, and the worker would be a blob.
  if ('MediaSource' in window) {
    const { default: Hls } = await import('hls.js/light')
    if (gone || link !== props.link) return
    hls = new Hls({ enableWorker: false })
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

// Keeps the position: 重试 asks the server for a new link and goes on from here. The same for no network
// and for a link past its 6 hours; a kicked device gets a 401 on that request and leaves for its screen.
function fail() {
  if (failed.value || gone) return
  resumeAt = video.value!.currentTime || resumeAt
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
}

// The controls stay while paused, otherwise they leave after 3 seconds; a tap on the picture toggles them.
const awake = ref(true)
let sleep = 0
function wake() {
  awake.value = true
  clearTimeout(sleep)
  sleep = window.setTimeout(() => (awake.value = false), 3000)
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

let dragging = false
function drag(e: PointerEvent) {
  const bar = e.currentTarget as HTMLElement
  if (e.type === 'pointerdown') {
    dragging = true
    bar.setPointerCapture(e.pointerId)
  }
  if (!dragging) return
  wake()
  const r = bar.getBoundingClientRect()
  at.value = Math.min(Math.max((e.clientX - r.left) / r.width, 0), 1) * total.value
  if (e.type === 'pointerup') {
    dragging = false
    seek(at.value)
  }
}

async function fullscreen() {
  if (document.fullscreenElement) return void document.exitFullscreen()
  const v = video.value as HTMLVideoElement & { webkitEnterFullscreen?(): void }
  // An iPhone gives full screen to the video alone, with the system's own controls.
  if (!frame.value!.requestFullscreen) return v.webkitEnterFullscreen?.()
  await frame.value!.requestFullscreen()
  // Without this a wide video stays a narrow strip on a phone held upright. Browsers may refuse.
  const o = screen.orientation as ScreenOrientation & { lock?(to: string): Promise<void> }
  if (v.videoWidth > v.videoHeight) o.lock?.('landscape').catch(() => {})
}

const fullChanged = () => (full.value = !!document.fullscreenElement)

watch([() => props.link, () => props.vid], attach, { flush: 'post' })
onMounted(() => {
  attach()
  wake()
  // Opened from the middle of a long folder: start the list at this video, next to its neighbours.
  list.value!.querySelector('.on')?.scrollIntoView({ block: 'center' })
})
onBeforeUnmount(() => {
  gone = true
  clearTimeout(sleep)
  stop()
})
</script>

<template>
  <section class="layer player">
    <header class="subhead">
      <button class="plain back" aria-label="返回" @click="emit('close')"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg></button>
      <p class="player-title">{{ title }}</p>
    </header>

    <div ref="frame" class="frame" @click="tapPicture" @fullscreenchange="fullChanged">
      <video
        ref="video" playsinline preload="auto" :muted="muted"
        @play="read(); wake()" @pause="read" @emptied="read" @timeupdate="read" @durationchange="read"
        @waiting="waiting = true" @playing="waiting = false" @canplay="waiting = false"
        @error="fail"
      />
      <div v-if="failed" class="failed" @click.stop>
        <p>播放失败</p>
        <button :disabled="!!pending" @click="emit('play', vid)">重试</button>
      </div>
      <template v-else>
        <i v-if="waiting" class="spin centre" />
        <button v-else-if="paused" class="plain disc centre" aria-label="播放" @click.stop="toggle"><i class="tri" /></button>
        <div class="controls" :class="{ off: !awake && !paused }" @click.stop="wake">
          <div class="bar" @pointerdown="drag" @pointermove="drag" @pointerup="drag" @pointercancel="dragging = false">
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

    <div class="jumps">
      <div v-for="(group, i) in jumps" :key="i" class="group">
        <button v-for="[text, sec] in group" :key="text" class="plain" :disabled="!total || failed" :aria-label="`${sec < 0 ? '后退' : '前进'} ${text}`" @click="seek(video!.currentTime + sec)">
          {{ sec < 0 ? (sec === -600 ? '«' : '‹') : '' }} {{ text }} {{ sec > 0 ? (sec === 600 ? '»' : '›') : '' }}
        </button>
      </div>
    </div>

    <div class="listhead">
      <h2>{{ name }}</h2>
      <SortMenu v-model="sort" :items="sorts" />
    </div>
    <ul ref="list" class="queue">
      <li v-for="v in videos" :key="v.id" :class="{ on: v.id === vid }" @click="v.id !== vid && emit('play', v.id)">
        <Cover :video="v" :busy="pending === v.id" />
        <p class="title">{{ v.title }}</p>
      </li>
    </ul>
  </section>
</template>

<style>
.player { z-index: 30; display: flex; flex-direction: column; overflow: hidden; }
.player-title { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }

.frame { position: relative; flex: none; aspect-ratio: 16 / 9; overflow: hidden; background: #000; color: #fff; }
.frame video { position: absolute; width: 100%; height: 100%; }
.frame:fullscreen { width: 100%; height: 100%; aspect-ratio: auto; }
/* A phone turned sideways is too low for the page below the picture, so the picture takes the screen. */
@media (orientation: landscape) and (max-height: 480px) {
  .frame { position: fixed; inset: 0; z-index: 2; aspect-ratio: auto; }
}
.centre { --disc: 60px; position: absolute; left: 50%; top: 50%; }
.spin.centre { margin: -14px 0 0 -14px; }
.frame .disc { background: rgba(31, 30, 29, .7); }
.failed {
  position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 14px;
  background: #000;
}
.failed button { background: none; border-color: rgba(255, 255, 255, .4); color: #fff; }

.controls {
  position: absolute; left: 0; right: 0; bottom: 0; transition: opacity .2s;
  padding: 20px calc(env(safe-area-inset-right, 0px) + 8px) 4px calc(env(safe-area-inset-left, 0px) + 8px);
  background: linear-gradient(transparent, rgba(0, 0, 0, .6));
}
.controls.off { opacity: 0; pointer-events: none; }
.bar { padding: 12px 8px 8px; cursor: pointer; touch-action: none; }
.track { height: 3px; border-radius: 2px; background: rgba(255, 255, 255, .35); }
.done { position: relative; height: 100%; border-radius: 2px; background: #fff; }
.done::after { content: ''; position: absolute; right: -6px; top: -4.5px; width: 12px; height: 12px; border-radius: 50%; background: #fff; }
.line { display: flex; align-items: center; }
.line button { display: flex; align-items: center; justify-content: center; width: 44px; height: 40px; color: #fff; }
.line button:active { background: none; opacity: .6; }
.line svg { width: 24px; height: 24px; fill: none; stroke: currentColor; stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; }
.line .solid { fill: currentColor; stroke: none; }
.clock { flex: 1; font-size: 13px; font-variant-numeric: tabular-nums; }

.jumps { flex: none; display: flex; justify-content: space-between; gap: 12px; padding: 14px 20px; }
.group { flex: 1; max-width: 200px; display: flex; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); overflow: hidden; }
.group button { flex: 1; height: 40px; border-radius: 0; font-size: 13px; font-variant-numeric: tabular-nums; }
.group button + button { border-left: 1px solid var(--line); }
.group button:active { background: var(--hover); }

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
