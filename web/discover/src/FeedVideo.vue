<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { Post } from './api'
import { unwatchVideo, watchVideo } from './autoplay'

// active: the list this post is in is what the user is looking at, not a page below another one.
const props = defineProps<{ post: Post; active: boolean }>()
const emit = defineEmits<{ open: [at: number] }>()
const el = ref<HTMLVideoElement>()
const playing = ref(false)

onMounted(() => watch(() => props.active, on => (on ? watchVideo : unwatchVideo)(el.value!), { immediate: true }))
onBeforeUnmount(() => unwatchVideo(el.value!))
</script>

<template>
  <button class="plain clip" aria-label="播放视频" @click="emit('open', el!.currentTime)">
    <!-- autoplay.ts gives it its src when its turn comes, and takes it away; without, there is its cover. -->
    <video
      ref="el" muted loop playsinline preload="none" :data-src="post.video_url" :poster="post.video_poster_url ?? undefined"
      @playing="playing = true" @pause="playing = false" @emptied="playing = false"
    />
    <span v-if="!playing" class="disc" aria-hidden="true"><i class="tri" /></span>
  </button>
</template>

<style>
.clip { position: relative; display: block; overflow: hidden; border-radius: 10px; background: #e9e5da; }
.clip video { display: block; width: 100%; height: 100%; object-fit: cover; }
</style>
