<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { busy, type Line } from '../state'
import { latest, type KolPost } from '../types'
import type { Seen } from './Look.vue'

// What the KOL wrote. lines: how it stands with it. note: what the KOL has to do or wait for before he can go on.
const { post, lines, note } = defineProps<{ post: KolPost; lines: Line[]; note: string }>()
const emit = defineEmits<{ look: [items: Seen[], at: number] }>()

// While a change has not passed yet there are two of it: what was saved last, and what users see.
const both = computed(() => !!post.live && !!post.draft)
const live = ref(false)
const c = computed(() => (live.value && post.live) || latest(post))
watch(() => post.version, () => (live.value = false)) // saved: what he has just written, not what it will replace

const one = computed(() => c.value.media_type === 2 || c.value.image_small_urls.length === 1)
const gap = computed(() => (c.value.status === 2 ? '处理中' : busy(post) ? '上传中' : c.value.status === 1 ? '没传完' : '没传好'))
const seen = computed<Seen[]>(() => c.value.media_type === 2 ? [{ film: c.value.video_url! }]
  : c.value.image_small_urls.flatMap((small, i) => (small ? [{ picture: small, large: c.value.image_urls[i] }] : [])))

const words = useTemplateRef('words')
const open = ref(false)
const long = ref(false) // more than the six lines that are shown
// Measured again whenever the words, or the pictures beside them, may be others. Not on every reload: that would fold up
// what he has opened.
watch([() => post.version, live, () => c.value.text], () => {
  open.value = false
  nextTick(() => words.value && (long.value = words.value.scrollHeight > words.value.clientHeight))
}, { immediate: true })
</script>

<template>
  <div class="post">
    <div v-for="(line, i) in lines" :key="i" :class="line.tone">{{ line.text }}</div>
    <div v-if="note" class="muted">{{ note }}</div>
    <div v-if="both" class="choices" role="group" aria-label="看哪一版">
      <button :class="{ on: !live }" @click="live = false">修改版（未上线）</button>
      <button :class="{ on: live }" @click="live = true">线上版{{ post.list === 'published' ? '（用户看到的）' : '' }}</button>
    </div>
    <div class="body">
      <div v-if="c.media_type" class="shots" :class="{ one }">
        <template v-if="c.media_type === 1">
          <template v-for="(url, i) in c.image_small_urls" :key="i">
            <button v-if="url" :aria-label="`看第 ${i + 1} 张`" @click="emit('look', seen, seen.findIndex(s => s.picture === url))"><img v-picture="url" alt="" /></button>
            <div v-else class="gap" :class="{ err: gap === '没传好' }">{{ gap }}</div>
          </template>
        </template>
        <button v-else-if="c.video_url && c.status !== 2" aria-label="播放短片" @click="emit('look', seen, 0)">
          <video :src="c.video_url" muted playsinline preload="metadata" />
          <svg class="go" viewBox="0 0 10 10" aria-hidden="true"><path d="M2.5 1.5l6 3.5-6 3.5z" fill="currentColor" /></svg>
        </button>
        <div v-else class="gap" :class="{ err: gap === '没传好' }">{{ gap }}</div>
      </div>
      <div class="words" :class="{ open }">
        <p ref="words" :class="{ muted: !c.text }">{{ c.text || '（没有正文）' }}</p>
        <button v-if="long" class="quiet" @click="open = !open">{{ open ? '收起' : '展开全文' }}</button>
      </div>
    </div>
  </div>
</template>

<style>
.post { margin: 0 0 28px; padding: 14px 16px 16px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); }
.post .choices { display: flex; width: fit-content; margin-top: 10px; }
.post .choices button { padding: 3px 12px; font-size: 13px; }
/* The line: above it we speak, below it stands what the KOL wrote. */
.post .body { display: flex; gap: 20px; align-items: flex-start; margin-top: 12px; padding-top: 12px; border-top: 1px solid var(--line); }
/* Five pictures in a row, so nine make two rows and the videos below stay on the first screen. */
.shots { flex: none; display: flex; flex-wrap: wrap; gap: 8px; max-width: 392px; }
.shots > * { position: relative; width: 72px; height: 72px; padding: 0; overflow: hidden; border-radius: 6px; background: #f0eee6; }
.shots button { cursor: zoom-in; }
.shots img, .shots video { display: block; width: 100%; height: 100%; object-fit: cover; }
/* One picture, or the film: as high as two rows, whole. The box is fixed: nothing moves when the picture arrives. */
.shots.one > * { width: 152px; height: 152px; }
.shots.one img, .shots.one video { object-fit: contain; }
.shots .gap { display: grid; place-items: center; border: 1px dashed #cfcbbf; color: var(--muted); font-size: 12px; }
.shots .gap.err { border-color: var(--danger); color: var(--danger); }
.words { flex: 1; min-width: 0; max-width: 46em; }
.words p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 6; overflow: hidden; }
.words.open p { display: block; }
.words button { margin-top: 4px; font-size: 13px; }
@media (max-width: 720px) {
  .post .body { flex-direction: column; }
}
</style>
