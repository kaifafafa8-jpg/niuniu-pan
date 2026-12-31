<script setup lang="ts">
import { computed, ref } from 'vue'
import { action } from './action'
import { isOwned, type Post } from './api'
import Avatar from './Avatar.vue'
import Clamp from './Clamp.vue'
import FeedVideo from './FeedVideo.vue'
import FollowButton from './FollowButton.vue'
import { openKol } from './router'
import { when } from './ui'
import { openImages, openVideo } from './viewer'

// own: on the KOL's own page, which has one 关注 at its top and is where the avatar would lead. pins: in a list where a
// pinned post stands out of the order of time, so it says why.
const props = defineProps<{ post: Post; active: boolean; own?: boolean; pins?: boolean }>()
const strip = ref<HTMLElement>()

// What the platform says of this post. Drawn here and not an emoji: that looks different on every phone, and has colours
// of its own. The icon is one path, or two, of which the second lies on the first.
const badges = new Map(Object.entries({
  hang: { text: '夯爆了', icon: ['M13.5.67s.74 2.65.74 4.8c0 2.06-1.35 3.73-3.41 3.73-2.07 0-3.63-1.67-3.63-3.73l.03-.36C5.21 7.51 4 10.62 4 14c0 4.42 3.58 8 8 8s8-3.58 8-8C20 8.61 17.41 3.8 13.5.67z', 'M11.71 19c-1.78 0-3.22-1.4-3.22-3.14 0-1.62 1.05-2.76 2.81-3.12 1.77-.36 3.6-1.21 4.62-2.58.39 1.29.59 2.65.59 4.04 0 2.65-2.15 4.8-4.8 4.8z'] },
  top: { text: '顶级', icon: ['M5 16L3 5l5.5 5L12 4l3.5 6L21 5l-2 11H5zm14 3c0 .6-.4 1-1 1H6c-.6 0-1-.4-1-1v-1h14v1z'] },
}))
const badge = computed(() => badges.get(props.post.badge ?? '')) // one that this page does not know yet is not shown
const button = computed(() => action(props.post, props.own))
const ratio = (i: number) => props.post.media_sizes[i].width / props.post.media_sizes[i].height
</script>

<template>
  <article class="post">
    <button class="plain face" :disabled="own" :aria-label="post.kol.name" @click="openKol(post.kol)"><Avatar :kol="post.kol" /></button>
    <div class="col">
      <header class="by">
        <div class="who">
          <button class="plain name" :disabled="own" @click="openKol(post.kol)">{{ post.kol.name }}</button>
          <time class="when muted">{{ when(post.published_at) }}</time>
        </div>
        <FollowButton v-if="!own" :kol="post.kol" />
        <span v-else-if="pins && post.pinned" class="pinned">置顶</span>
      </header>
      <Clamp v-if="post.text" :text="post.text" />
    </div>

    <!-- One height for all, each at its own width; the row runs to both edges of the screen. -->
    <div v-if="post.media_type === 1" ref="strip" class="strip" :class="{ one: post.image_urls.length === 1 }">
      <img
        v-for="(url, i) in post.image_small_urls" :key="url" v-picture="url" :alt="`图片 ${i + 1}`" role="button"
        :style="{ '--ratio': ratio(i) }" @click="openImages(post, i, strip!, own)"
      />
    </div>
    <FeedVideo v-else-if="post.media_type === 2" class="film" :style="{ '--ratio': ratio(0) }" :post="post" :active="active" @open="openVideo(post, $event, own)" />

    <p v-if="badge" class="badge" :class="post.badge"><svg viewBox="0 0 24 24" aria-hidden="true"><path v-for="d in badge.icon" :key="d" :d="d" /></svg>{{ badge.text }}</p>
    <p v-if="post.media" class="offer">
      {{ post.count }} {{ post.media === 'picture' ? '张图片' : '个视频' }}
      <span v-if="isOwned(post)">{{ post.price ? '已购买' : '已保存' }}</span>
      <span v-else-if="post.price">售价 <b>¥{{ post.price }}</b></span>
    </p>
    <button v-if="button" class="get" :data-look="button.look" @click="button.go">{{ button.text }}</button>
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
.when { display: block; line-height: 18px; white-space: nowrap; font-variant-numeric: tabular-nums; }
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
/* Lower than a button and paler: nothing happens when it is tapped. */
.badge {
  grid-column: 2; justify-self: start; display: flex; align-items: center; gap: 5px; height: 28px; margin-top: 12px; padding: 0 10px 0 8px;
  border-radius: 7px; background: var(--ground); color: var(--words); font-size: 14px; font-weight: 700; line-height: 1;
}
.badge svg { width: 18px; height: 18px; fill: var(--icon); }
.badge.hang { --ground: #ffe5d6; --words: #a8330f; --icon: #ee4d1a; }
.badge.hang path + path { fill: #ffc53d; }
.badge.top { --ground: #e6effb; --words: #1757ac; --icon: #2b74d8; }
/* What is in the folder, right above its button. */
.offer { grid-column: 2; margin-top: 12px; padding-right: var(--side); font-size: 15px; line-height: 22px; font-variant-numeric: tabular-nums; }
.offer span::before { content: ''; display: inline-block; width: 1px; height: 13px; margin: 0 10px 0 6px; background: #b8b5aa; vertical-align: -1px; }
.offer b { font-size: 17px; }
.offer + .get { margin-top: 8px; }
/* Black gives, blue costs money, and an outline only leads to another page. The same in the viewers (App.vue). */
.get { grid-column: 2; margin: 12px var(--side) 0 0; height: 40px; border-color: var(--ink); }
.get[data-look='get'] { background: var(--ink); color: var(--paper); }
.get[data-look='get']:active { background: #000; }
.get[data-look='pay'] { background: var(--pay); border-color: var(--pay); color: #fff; }
.get[data-look='pay']:active { filter: brightness(.85); }
</style>
