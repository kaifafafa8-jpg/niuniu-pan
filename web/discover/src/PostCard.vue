<script setup lang="ts">
import { ref } from 'vue'
import type { Post } from './api'
import Avatar from './Avatar.vue'
import Clamp from './Clamp.vue'
import FeedVideo from './FeedVideo.vue'
import FollowButton from './FollowButton.vue'
import { openKol } from './router'
import { getFolder } from './shell'
import { when } from './ui'
import { openImages, openVideo } from './viewer'

// own: on the KOL's own page, which has one 关注 at its top and is where the avatar would lead. Only there
// does a pinned post stand out of the order of time, so only there it says why.
const props = defineProps<{ post: Post; active: boolean; own?: boolean }>()
const strip = ref<HTMLElement>()

const badges = { top: '顶级', hang: '夯' }
const ratio = (i: number) => props.post.media_sizes[i].width / props.post.media_sizes[i].height
</script>

<template>
  <article class="post">
    <button class="plain face" :disabled="own" :aria-label="post.kol.name" @click="openKol(post.kol)"><Avatar :kol="post.kol" /></button>
    <div class="col">
      <header class="by">
        <div class="who">
          <button class="plain name" :disabled="own" @click="openKol(post.kol)">{{ post.kol.name }}</button>
          <p class="when muted">
            <time>{{ when(post.published_at) }}</time>
            <span v-if="post.badge && badges[post.badge]" class="badge" :class="post.badge">{{ badges[post.badge] }}</span>
          </p>
        </div>
        <FollowButton v-if="!own" :kol="post.kol" />
        <span v-else-if="post.pinned" class="pinned">置顶</span>
      </header>
      <Clamp v-if="post.text" :text="post.text" />
    </div>

    <!-- One height for all, each at its own width; the row runs to both edges of the screen. -->
    <div v-if="post.media_type === 1" ref="strip" class="strip" :class="{ one: post.image_urls.length === 1 }">
      <img
        v-for="(url, i) in post.image_small_urls" :key="url" v-picture="url" :alt="`图片 ${i + 1}`" role="button"
        :style="{ '--ratio': ratio(i) }" @click="openImages(post, i, strip!)"
      />
    </div>
    <FeedVideo v-else-if="post.media_type === 2" class="film" :style="{ '--ratio': ratio(0) }" :post="post" :active="active" @open="openVideo(post, $event)" />

    <button class="primary get" @click="getFolder(post.folder.id)">获得资源</button>
  </article>
</template>

<style>
.post {
  --side: 16px;
  --left: 68px; /* where the text starts: side + avatar + gap */
  padding: 16px 0 18px; border-bottom: 1px solid var(--line);
  display: grid; grid-template-columns: var(--left) minmax(0, 1fr);
}
.face { justify-self: center; align-self: start; border-radius: 50%; }
.col { min-width: 0; padding-right: var(--side); }
/* As high as the avatar, which stands beside these two lines. */
.by { display: flex; align-items: center; gap: 12px; min-height: 40px; }
.by + * { margin-top: 10px; }
.who { flex: 1; min-width: 0; }
.name { display: block; max-width: 100%; overflow: hidden; text-overflow: ellipsis; font-weight: 600; line-height: 22px; text-align: left; }
.when { display: flex; align-items: center; gap: 8px; line-height: 18px; white-space: nowrap; font-variant-numeric: tabular-nums; }
/* Filled, not outlined: 关注 and 置顶 are the outlined ones. */
.badge { flex: none; padding: 0 7px; border-radius: 4px; background: var(--line); color: var(--ink); font-size: 12px; font-weight: 600; }
.badge.hang { background: var(--ink); color: var(--paper); }
.pinned { flex: none; padding: 1px 8px; border: 1px solid currentColor; border-radius: 6px; color: var(--clay); font-size: 12px; }
.face:disabled, .name:disabled { opacity: 1; cursor: default; }

.strip {
  --height: clamp(200px, min(62vw, 60vh), 300px);
  grid-column: 1 / -1; display: flex; gap: 8px; margin-top: 10px; padding: 0 var(--side) 0 var(--left);
  overflow-x: auto; scrollbar-width: none;
}
.strip::-webkit-scrollbar { display: none; }
.strip img {
  flex: none; width: calc(var(--height) * var(--ratio)); min-width: 44px; height: var(--height); /* 44px for a finger: a long screenshot is thinner */
  border-radius: 10px; background: #e9e5da; object-fit: cover; object-position: top; cursor: pointer;
}
/* A single wide one is made lower until it fits: there is nothing next to it to scroll to. */
.strip.one img { height: auto; max-height: var(--height); aspect-ratio: var(--ratio); max-width: 100%; }

.film { grid-column: 2; margin-top: 10px; width: calc(clamp(240px, min(100vw, 70vh), 440px) * var(--ratio)); max-width: calc(100% - var(--side)); aspect-ratio: var(--ratio); }
.get { grid-column: 2; margin: 12px var(--side) 0 0; height: 40px; }
</style>
