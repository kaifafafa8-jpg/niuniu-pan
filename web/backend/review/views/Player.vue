<script setup lang="ts">
import Hls from 'hls.js/light'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { getToken } from '../../shared/client'
import { duration } from '../../shared/format'

// Not the browser's own controls: they would act on the same keys a second time, and their full screen would hide the
// buttons that the number keys press. Leaves the page together with its film: give it a :key.
// url: the film of a post on the CDN, or the playlist of a video of the folder on our own API.
const { url } = defineProps<{ url: string; poster: string | null }>()
const emit = defineEmits<{ end: [] }>()

const el = ref<HTMLVideoElement>()
const at = ref(0)
const length = ref(0)
const paused = ref(true)
const seen = ref(new Set<number>()) // the tenths of it that were on the screen
// Silent until the reviewer wants sound, and then for every film to come, in this browser.
const sound = ref(localStorage.getItem('review_sound') === '1')

function tick() {
  const v = el.value
  if (!v) return // the last events of a film that is leaving
  at.value = v.currentTime
  length.value = v.duration || 0
  const n = Math.min(9, Math.floor((v.currentTime / v.duration) * 10))
  if (!Number.isNaN(n) && !v.seeking) seen.value.add(n)
}

// jump goes to the next tenth of the film or the one before; past the last one it says end.
function jump(by: 1 | -1) {
  const v = el.value!
  if (!v.duration) return
  const n = Math.floor((v.currentTime / v.duration) * 10 + 0.001) + by
  if (n > 9) return emit('end')
  v.currentTime = Math.max(0, n) * (v.duration / 10)
}
const toggle = () => (el.value!.paused ? el.value!.play() : el.value!.pause())
function mute() {
  sound.value = !sound.value
  localStorage.setItem('review_sound', sound.value ? '1' : '0')
}
defineExpose({ jump, toggle, mute })

function seek(e: PointerEvent) {
  const bar = e.currentTarget as HTMLElement
  if (!(e.buttons & 1) || !length.value) return
  bar.setPointerCapture(e.pointerId)
  const { left, width } = bar.getBoundingClientRect()
  el.value!.currentTime = Math.min(0.999, Math.max(0, (e.clientX - left) / width)) * length.value
}

const broken = ref(false)
let hls: Hls | undefined
onMounted(() => {
  if (url.startsWith('/')) {
    hls = new Hls({
      // The playlist and the key are for reviewers only. The segments are on the CDN, which must never see the token.
      xhrSetup(xhr, address) {
        if (new URL(address, location.href).origin === location.origin) xhr.setRequestHeader('Authorization', `Bearer ${getToken()}`)
      },
    })
    hls.on(Hls.Events.ERROR, (_, e) => e.fatal && (broken.value = true))
    hls.loadSource(url)
    hls.attachMedia(el.value!)
  } else el.value!.src = url
  // With the sound on, a browser may refuse to start by itself: then it waits for the space bar.
  el.value!.play().catch(() => {})
})
// A film that is only taken off the page goes on downloading.
onBeforeUnmount(() => (hls ? hls.destroy() : (el.value!.removeAttribute('src'), el.value!.load())))
</script>

<template>
  <div class="player">
    <video ref="el" v-picture="poster" :muted="!sound" playsinline @click="toggle" @timeupdate="tick" @seeked="tick" @loadedmetadata="tick"
      @play="paused = false" @pause="paused = true" @error="broken = true" />
    <p v-if="broken" class="err">放不出来。点别的再点回来，会重新加载。</p>
    <div class="bar" @pointerdown="seek" @pointermove="seek">
      <i v-for="n in 10" :key="n" :class="{ seen: seen.has(n - 1) }" />
      <b :style="{ left: `${length ? (at / length) * 100 : 0}%` }" />
    </div>
    <div class="line">
      <button class="quiet" @click="toggle">{{ paused ? '播放' : '暂停' }}<kbd>空格</kbd></button>
      <button class="quiet" @click="mute">{{ sound ? '静音' : '开声音' }}<kbd>M</kbd></button>
      <span>{{ duration(Math.floor(at)) }} / {{ duration(Math.floor(length)) }}</span>
    </div>
  </div>
</template>

<style>
.player { display: flex; flex-direction: column; min-height: 0; height: 100%; }
.player video { flex: 1; min-height: 0; width: 100%; background: #000; border-radius: 8px; object-fit: contain; cursor: pointer; }
.player .bar { position: relative; display: flex; gap: 2px; margin-top: 8px; padding: 5px 0; cursor: pointer; touch-action: none; }
.player .bar i { flex: 1; height: 10px; border-radius: 2px; background: var(--line); }
.player .bar i.seen { background: #a8a59a; }
.player .bar b { position: absolute; top: 1px; width: 3px; height: 18px; margin-left: -1px; border-radius: 2px; background: var(--clay); }
.player .line { display: flex; gap: 16px; align-items: center; color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; }
.player .line span { margin-left: auto; }
</style>
