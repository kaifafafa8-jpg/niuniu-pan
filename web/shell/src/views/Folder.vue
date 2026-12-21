<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loader } from '../api'
import { back, byName, duration, notify, stored } from '../ui'

type Video = { id: string; title: string; duration_sec: number | null; cover_url: string | null }

const props = defineProps<{ fid: string }>()
const router = useRouter()
const route = useRoute()
// The name comes with the history entry, so it survives a reload of this page.
const name: string = history.state?.name ?? ''

const videos = ref<Video[] | null>(null)
const error = ref('')
const close = () => back(router, '/')
// NOT_FOUND: the KOL deleted the folder, or this user's save is gone (AC 11).
const load = loader(`/saves/${props.fid}/videos`, videos, error, () => {
  notify('该文件夹已被作者删除')
  close()
})
// Reload each time this page is on top again, like the folder list: back from the player included.
watch(() => route.name === 'folder', on => on && load(), { immediate: true })

// "default" is the server's order, which the KOL sets. One choice for every folder.
const sorts = { default: '默认顺序', name: '名字' } as const
const sort = stored('sort_videos', Object.keys(sorts) as (keyof typeof sorts)[])
const shown = computed(() =>
  sort.value === 'name' ? [...(videos.value ?? [])].sort((a, b) => byName(a.title, b.title)) : videos.value ?? [],
)

const play = (v: Video) =>
  router.push({ path: `/folders/${props.fid}/videos/${v.id}`, state: { name, title: v.title } })
</script>

<template>
  <section class="layer sub">
    <header class="subhead">
      <button class="plain back" aria-label="返回" @click="close">‹</button>
      <h1>{{ name }}</h1>
    </header>
    <p v-if="error" class="load-error">{{ error }}<button @click="load">重试</button></p>

    <p v-if="videos?.length === 0" class="loading">暂时没有可播放的视频</p>
    <template v-else-if="videos">
      <div class="toolbar">
        <span>{{ videos.length }} 个视频</span>
        <label class="sort">
          {{ sorts[sort] }}<svg viewBox="0 0 12 12" aria-hidden="true"><path d="M3 4.5 6 7.5l3-3" /></svg>
          <select v-model="sort" aria-label="排序">
            <option v-for="(label, key) in sorts" :key="key" :value="key">{{ label }}</option>
          </select>
        </label>
      </div>
      <ul class="cards">
        <li v-for="v in shown" :key="v.id" @click="play(v)">
          <div class="cover">
            <img v-if="v.cover_url" :src="v.cover_url" alt="" loading="lazy" />
            <span class="play" aria-hidden="true" />
            <span v-if="v.duration_sec !== null" class="time">{{ duration(v.duration_sec) }}</span>
          </div>
          <p class="title">{{ v.title }}</p>
        </li>
      </ul>
    </template>
    <p v-else-if="!error" class="loading">加载中…</p>
  </section>
  <RouterView />
</template>

<style>
.sub { z-index: 20; }
.subhead {
  position: sticky; top: 0; z-index: 1; display: flex; align-items: center; gap: 4px;
  padding: calc(var(--top) + 8px) 16px 8px 4px; background: var(--paper);
}
.subhead h1 { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font-size: 19px; }
.back { flex: none; width: 44px; height: 44px; font: 300 34px/40px -apple-system, system-ui, sans-serif; color: inherit; }

.cards { list-style: none; margin: 0; padding: 4px 20px 32px; }
.cards li { margin-bottom: 20px; cursor: pointer; }
.cover {
  position: relative; aspect-ratio: 16 / 9; overflow: hidden; border-radius: 10px;
  border: 1px solid var(--line); background: #efece4;
}
.cover img { position: absolute; width: 100%; height: 100%; object-fit: cover; }
.play {
  position: absolute; left: 50%; top: 50%; width: 52px; height: 52px; margin: -26px 0 0 -26px; border-radius: 50%;
  background: rgba(31, 30, 29, .55);
}
.play::after {
  content: ''; position: absolute; left: 21px; top: 16px;
  border-style: solid; border-width: 10px 0 10px 16px; border-color: transparent transparent transparent #fff;
}
.time {
  position: absolute; right: 8px; bottom: 8px; padding: 1px 8px; border-radius: 6px;
  background: rgba(31, 30, 29, .6); color: #fff; font-size: 13px; font-variant-numeric: tabular-nums;
}
.cards li:active .cover { opacity: .85; }
.title {
  margin-top: 8px; overflow: hidden; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical;
  overflow-wrap: anywhere;
}
</style>
