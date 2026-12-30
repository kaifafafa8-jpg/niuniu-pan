<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { action } from '../action'
import type { Post } from '../api'
import { release } from '../autoplay'
import { clock } from '../ui'
import { close } from '../viewer'

// Goes on from where the feed was, now with sound: the tap that opened it allows that.
const props = defineProps<{ post: Post; at: number; own?: boolean }>()

const video = ref<HTMLVideoElement>()
const paused = ref(false)
const waiting = ref(true)
const failed = ref(false)
const muted = ref(false)
const at = ref(props.at)
const total = ref(0)

const start = () => video.value!.play().catch(e => {
  if (e.name !== 'NotAllowedError') return
  if (muted.value) return void (paused.value = true)
  // Some phones refuse sound here; then it plays without, and the button brings it back.
  video.value!.muted = muted.value = true
  start()
})
const toggle = () => (video.value!.paused ? start() : video.value!.pause())

function loaded() {
  dragging = false
  total.value = video.value!.duration
  video.value!.currentTime = at.value
}
function retry() {
  failed.value = false
  waiting.value = true
  video.value!.load()
  start()
}

let dragging = false
// The last one arrives after the page has closed.
const moved = () => video.value && !dragging && (at.value = video.value.currentTime)
function drag(e: PointerEvent) {
  if (!total.value) return
  const bar = e.currentTarget as HTMLElement
  if (e.type === 'pointerdown') {
    bar.setPointerCapture(e.pointerId)
    dragging = true
  }
  if (!dragging) return
  const r = bar.firstElementChild!.getBoundingClientRect()
  at.value = Math.min(Math.max((e.clientX - r.left) / r.width, 0), 1) * total.value
  if (e.type === 'pointerup') video.value!.currentTime = at.value
  if (e.type !== 'pointermove' && e.type !== 'pointerdown') dragging = false
}

onMounted(start)
onBeforeUnmount(() => release(video.value!))

const button = computed(() => action(props.post, props.own))
// It would talk on under the sheet.
async function get() {
  const playing = !video.value!.paused
  video.value!.pause()
  await button.value!.go()
  if (playing && video.value) start()
}
</script>

<template>
  <section class="viewer" @click="toggle">
    <!-- An error event with no error in the element is about a poster: a WebView puts one of its own here first. -->
    <video
      ref="video" playsinline loop preload="auto" :src="post.video_url!" v-picture="post.video_poster_url" :muted="muted"
      @loadedmetadata="loaded" @timeupdate="moved" @play="paused = false" @pause="paused = true"
      @waiting="waiting = true" @playing="waiting = false" @canplay="waiting = false" @error="failed = !!video!.error"
    />
    <button class="plain shut" aria-label="关闭" @click.stop="close"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18" /></svg></button>
    <div v-if="failed" class="broken" @click.stop><p>播放失败</p><button @click="retry">重试</button></div>
    <template v-else>
      <i v-if="waiting && !paused" class="spin centre" />
      <span v-else-if="paused" class="disc" aria-hidden="true"><i class="tri" /></span>
    </template>
    <div class="controls" @click.stop>
      <button v-if="button" class="get-over" :data-look="button.look" @click="get">{{ button.text }}</button>
      <template v-if="!failed">
        <!-- Its own click handler is for Chrome on Android, which gives a touch here to the nearest thing that has one. -->
        <div class="bar" @click.stop @pointerdown="drag" @pointermove="drag" @pointerup="drag" @pointercancel="drag">
          <div class="track"><div class="done" :style="{ width: `${total ? (at / total) * 100 : 0}%` }" /></div>
        </div>
        <span class="clock">{{ clock(at) }} / {{ clock(total) }}</span>
        <button class="plain" :aria-label="muted ? '打开声音' : '关闭声音'" @click="muted = !muted">
          <svg viewBox="0 0 24 24" aria-hidden="true"><path class="solid" d="M4 9.5h3.5L12 5.5v13l-4.5-4H4z" /><path v-if="muted" d="m16 9.5 5 5m0-5-5 5" /><path v-else d="M15.5 9a4.2 4.2 0 0 1 0 6M18 6.5a8 8 0 0 1 0 11" /></svg>
        </button>
      </template>
    </div>
  </section>
</template>

<style>
.viewer { position: fixed; inset: 0; z-index: 30; background: #000; color: #fff; user-select: none; -webkit-user-select: none; }
.viewer video { position: absolute; width: 100%; height: 100%; }
.viewer svg { width: 24px; height: 24px; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }
.viewer .solid { fill: currentColor; stroke: none; }
.viewer .plain { display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; color: #fff; }
.viewer .plain:active { background: none; opacity: .6; }
.shut { position: absolute; top: calc(var(--top) + 6px); right: 8px; }
.spin.centre { position: absolute; left: 50%; top: 50%; margin: -14px; }
.broken { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 14px; pointer-events: none; }
.broken button { pointer-events: auto; background: none; border-color: rgba(255, 255, 255, .4); color: #fff; }

.controls {
  position: absolute; left: 0; right: 0; bottom: 0; display: grid; grid-template-columns: 1fr auto; align-items: center;
  padding: 24px 12px calc(var(--bottom) + 8px); background: linear-gradient(transparent, rgba(0, 0, 0, .55));
}
/* Close to the bar on purpose: the bar's own upper room keeps them apart. */
.controls .get-over { grid-column: 1 / -1; justify-self: center; }
/* 44px high for a finger. */
.bar { grid-column: 1 / -1; padding: 21px 12px 20px; cursor: pointer; touch-action: none; }
.track { height: 3px; border-radius: 2px; background: rgba(255, 255, 255, .35); }
.done { position: relative; height: 100%; border-radius: 2px; background: #fff; }
.done::after { content: ''; position: absolute; right: -6px; top: -4.5px; width: 12px; height: 12px; border-radius: 50%; background: #fff; }
.clock { padding-left: 12px; font-size: 13px; font-variant-numeric: tabular-nums; }
</style>
