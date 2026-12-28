<script lang="ts">
// A picture: the addresses of the small and the large one, or blob: of a file that was only picked. Or a film: an mp4, a
// blob: or a playlist of our API.
export type Seen = { picture?: string; large?: string | null; film?: string; poster?: string | null; name?: string }
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { play } from '../../shared/film'

// The pictures of a post one at a time, or one film. Whoever opens it from another dialog puts it beside that one, not
// inside: there Escape would close both.
const { items, at } = defineProps<{ items: Seen[]; at: number }>()
const emit = defineEmits<{ close: [] }>()
const dialog = useTemplateRef('dialog')
const video = useTemplateRef('video')
const n = ref(at)
const it = computed(() => items[n.value])
const local = computed(() => (it.value.picture ?? it.value.film)!.startsWith('blob:'))
const broken = ref(false)
const full = ref(false) // as wide as the stage: a long screenshot cannot be read otherwise

// The keys do not know that a button is grey.
function step(d: number) {
  if (!d || !items[n.value + d]) return
  n.value += d
  broken.value = full.value = false
}

// On the window: the button that has just turned grey still has the focus, and lets no key through to the dialog.
const keys = (e: KeyboardEvent) => step({ ArrowLeft: -1, ArrowRight: 1 }[e.key] ?? 0)

let stop: () => void
onMounted(() => {
  dialog.value!.showModal()
  addEventListener('keydown', keys)
  if (it.value.film) stop = play(video.value!, it.value.film, () => (broken.value = true))
})
onBeforeUnmount(() => {
  removeEventListener('keydown', keys)
  stop?.()
})
</script>

<template>
  <dialog ref="dialog" class="look" :aria-label="it.name ?? '看大图'" @close="emit('close')">
    <div class="stage" :class="{ full }">
      <p v-if="broken">{{ local ? '这个浏览器打不开这个文件，看不了。不影响保存。' : '放不出来。关掉再点一次。' }}</p>
      <video v-else-if="it.film" ref="video" v-picture="it.poster" controls playsinline @error="broken = true" />
      <img v-else-if="local" :key="n" :src="it.picture" alt="" @error="broken = true" @click="full = !full" />
      <!-- The small one is there at once, and the large one covers it when it has arrived. -->
      <template v-else>
        <img :key="n" v-picture="it.picture" alt="" @click="full = !full" />
        <img v-if="it.large" :key="`large ${n}`" v-picture="it.large" alt="" @click="full = !full" />
      </template>
    </div>
    <p class="row">
      <template v-if="items.length > 1">
        <button :disabled="!n" @click="step(-1)">‹ 上一张</button>
        <span>{{ n + 1 }} / {{ items.length }}</span>
        <button :disabled="n === items.length - 1" @click="step(1)">下一张 ›</button>
      </template>
      <span>{{ it.name }}</span>
      <button class="end" autofocus @click="dialog!.close()">关闭</button>
    </p>
  </dialog>
</template>

<style>
dialog.look { width: min(1120px, calc(100vw - 32px)); padding: 16px; overflow: hidden; }
.look .stage { display: grid; grid-template-rows: minmax(0, 1fr); place-items: center; height: calc(100vh - 132px); border-radius: 8px; background: var(--ink); color: #cfcbbf; overflow: hidden; }
.look .stage > * { grid-area: 1 / 1; }
.look .stage img, .look .stage video { width: 100%; height: 100%; max-height: none; object-fit: contain; border-radius: 0; background: none; }
.look .stage img { cursor: zoom-in; }
.look .stage.full { place-items: start center; overflow-y: auto; }
.look .stage.full img { height: auto; min-height: 100%; cursor: zoom-out; }
.look .stage p { margin: 0; padding: 0 24px; text-align: center; }
.look .row { margin: 12px 0 0; flex-wrap: nowrap; }
.look .row span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-variant-numeric: tabular-nums; }
</style>
