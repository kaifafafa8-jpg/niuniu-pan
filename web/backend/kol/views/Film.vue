<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { play } from '../../shared/film'
import type { KolVideo } from '../types'

// A video as its users will see it, for its KOL, also before a reviewer has passed it.
const { video } = defineProps<{ video: KolVideo }>()
const emit = defineEmits<{ close: [] }>()
const dialog = useTemplateRef('dialog')
const el = useTemplateRef('el')
const broken = ref(false)
let stop: () => void
onMounted(() => {
  dialog.value!.showModal()
  stop = play(el.value!, `/api/v1/kol/hls/${video.id}.m3u8`, () => (broken.value = true))
})
onBeforeUnmount(() => stop())
</script>

<template>
  <dialog ref="dialog" aria-labelledby="film-title" @close="emit('close')">
    <h3 id="film-title">{{ video.title }}</h3>
    <video ref="el" v-picture="video.cover_url" controls playsinline @error="broken = true" />
    <p v-if="broken" class="err">放不出来。关掉再点【播放】。</p>
    <p class="row" style="margin-top: 16px"><button @click="dialog!.close()">关闭</button></p>
  </dialog>
</template>
