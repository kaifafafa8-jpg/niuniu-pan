<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import type Hls from 'hls.js/light'
import { ApiError, call, errorText } from '../api'
import { back, notify } from '../ui'

const props = defineProps<{ fid: string; vid: string }>()
const router = useRouter()
const title: string = history.state?.title ?? ''
const video = ref<HTMLVideoElement>()

// playing covers everything from the /play request until a failure. A failure keeps the position, and
// 重试 asks /play for a new link and resumes there: the same for no network, a link past its 6 hours
// and a kicked device (whose /play then answers 401 and leaves for that screen).
const status = ref<'playing' | 'failed'>('playing')
const failText = ref('')
const mode = ref<'full' | 'preview'>('full')
const previewEnded = ref(false)
let hls: Hls | null = null
let resumeAt = 0
let gone = false

async function start() {
  status.value = 'playing'
  let r: { mode: 'full' | 'preview'; url: string }
  try {
    r = await call('GET', `/videos/${props.vid}/play`)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'NOT_FOUND') {
      notify('视频已被作者删除')
      return back(router, `/folders/${props.fid}`)
    }
    return fail(errorText(e, '播放失败'))
  }
  if (gone) return
  mode.value = r.mode
  const v = video.value!
  v.addEventListener('loadedmetadata', () => resumeAt && (v.currentTime = resumeAt), { once: true })
  // iPhone Safari has no MediaSource and plays HLS itself (contract: iOS uses the system player);
  // everything else uses hls.js, loaded only here. Its worker is off: the page's CSP allows scripts
  // from this origin only, and the worker would be a blob.
  if ('MediaSource' in window) {
    const { default: Hls } = await import('hls.js/light')
    if (gone) return
    hls = new Hls({ enableWorker: false })
    // Only fatal errors count. Before one, hls.js retries a failed segment for about 30 s while up to
    // 30 s of buffer keeps playing, so a short drop, or a link expiring mid-play, rarely shows at all.
    hls.on(Hls.Events.ERROR, (_, d) => d.fatal && fail('播放失败'))
    hls.loadSource(r.url)
    hls.attachMedia(v)
  } else {
    v.src = r.url
  }
  // Autoplay may be refused (iOS wants a tap on the video itself); the system controls remain.
  v.play().catch(() => {})
}

function fail(text: string) {
  if (status.value === 'failed') return
  const v = video.value
  if (v && v.currentTime) resumeAt = v.currentTime
  stop()
  failText.value = text
  status.value = 'failed'
}

function stop() {
  if (hls) {
    hls.destroy()
    hls = null
  } else if (video.value?.getAttribute('src')) {
    video.value.removeAttribute('src')
    video.value.load()
  }
}

// Only a preview stops at 10 seconds by design; the line says so instead of a silent freeze.
const ended = () => (previewEnded.value = mode.value === 'preview')

onMounted(start)
onBeforeUnmount(() => {
  gone = true
  stop()
})
</script>

<template>
  <section class="layer player">
    <header class="subhead">
      <button class="plain back" aria-label="返回" @click="back(router, `/folders/${props.fid}`)">‹</button>
      <p class="player-title">{{ title }}</p>
    </header>
    <div class="stage">
      <div class="frame">
        <video
          ref="video" controls playsinline preload="auto"
          @error="fail('播放失败')"
          @ended="ended" @play="previewEnded = false"
        />
        <div v-if="status === 'failed'" class="failed">
          <p>{{ failText }}</p>
          <button @click="start">重试</button>
        </div>
      </div>
      <p class="hint">{{ previewEnded ? '试看结束' : '' }}</p>
    </div>
  </section>
</template>

<style>
.player { z-index: 30; display: flex; flex-direction: column; background: #000; color: #fff; overflow: hidden; }
.player .subhead { background: none; }
.player-title { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.stage { flex: 1; display: flex; flex-direction: column; justify-content: center; padding-bottom: calc(var(--bottom) + 48px); }
.frame { position: relative; aspect-ratio: 16 / 9; background: #000; }
.frame video { position: absolute; width: 100%; height: 100%; }
.failed {
  position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 14px;
  background: #000; color: rgba(255, 255, 255, .8);
}
.failed button { background: none; border-color: rgba(255, 255, 255, .4); color: #fff; }
.hint { min-height: 24px; margin-top: 16px; text-align: center; color: rgba(255, 255, 255, .7); font-size: 14px; }
</style>
