<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, call, errorText, loader, type Video } from '../api'
import { retry } from '../connect'
import Cover from '../Cover.vue'
import SortMenu from '../SortMenu.vue'
import { back, notify, openSheet, returns, sorted, stored, tab } from '../ui'

// kid: it was bought, and lies under the page of this KOL and not under 网盘 itself.
const props = defineProps<{ fid: string; kid?: string }>()
const parent = props.kid ? `/bought/${props.kid}` : '/'
const here = `${props.kid ? parent : ''}/folders/${props.fid}`
const router = useRouter()
const route = useRoute()
// A folder lies over 网盘, also after a reload, when the shell would start with 发现.
tab.value = 'drive'
// These come with the history entry, so they survive a reload of this page or of the player.
const { name = '', seen = '' } = (history.state ?? {}) as { name?: string; seen?: string }
// The server forgets the last visit as soon as this one asks for the videos, so the page goes by the time it
// was given on the way in: what is new stays marked until the folder is opened the next time. As numbers: the times
// differ in how many digits they have. Without one (NaN) nothing is new.
const fresh = (v: Video) => Date.parse(v.ready_at) > Date.parse(seen)

const videos = ref<Video[] | null>(null)
const error = ref('')
const close = () => back(router, parent)
// An answer that arrives after this page was left must not move the page the user is on by then.
let gone = false
onBeforeUnmount(() => (gone = true))
// NOT_FOUND: this user has deleted the save, and came back with the browser's forward or a link (AC 35). What was bought
// stays, but it may just have been taken down.
const load = loader(`/${props.kid ? 'purchases' : 'saves'}/${props.fid}/videos`, videos, error, () => {
  if (gone) return
  notify(props.kid ? '该资源已下架' : '该文件夹已不在你的网盘里')
  close()
})
load()

// The player lists the same videos in the same order, so the list and its sort live here, and one
// choice serves every folder.
const sorts = { default: '默认顺序', name: '名字顺序', name_desc: '名字倒序' }
const sort = stored('sort_videos', Object.keys(sorts) as (keyof typeof sorts)[])
const shown = computed(() => sorted(videos.value ?? [], sort.value, v => v.title))

// Every start of a video goes through play: a tap here, a tap in the player's list, 重试, a reload of the
// player. The server decides each time whether this user may watch; a membership remembered here would
// be wrong right after it was bought or ran out (AC 15). The player opens only once there is a link.
const link = ref<{ vid: string; url: string } | null>(null)
const pending = ref('')
const player = (vid: string) => `${here}/videos/${vid}`
const closePlayer = () => back(router, here)

async function play(vid: string) {
  if (pending.value) return
  const from = route.fullPath
  pending.value = vid
  let url = ''
  let failure: unknown
  try {
    url = (await call<{ url: string }>('GET', `/videos/${vid}/play`)).url
  } catch (e) {
    failure = e
  }
  pending.value = ''
  if (gone) return
  // Gone elsewhere while waiting: do not pull the user back into the player.
  if (route.fullPath !== from) return needLink()
  if (url) {
    link.value = { vid, url }
    // Another video takes the player's place in the history, so 返回 always leads to the folder.
    if (!route.params.vid) router.push({ path: player(vid), state: { name, seen } })
    else if (route.params.vid !== vid) router.replace({ path: player(vid), state: { name, seen } })
    return
  }
  const code = failure instanceof ApiError ? failure.code : ''
  // The open player has nothing to show: refused, deleted, or it never got a link.
  const dead = route.params.vid === vid && (code === 'MEMBER_REQUIRED' || code === 'NOT_FOUND' || link.value?.vid !== vid)
  if (code === 'MEMBER_REQUIRED') {
    // Buying lies over the page the user is on, and a player with nothing to show gives its place to it.
    if (dead) return void router.replace({ path: here, query: { sheet: 'buy', vid }, state: { name, seen } })
    openSheet(router, { sheet: 'buy', vid })
  } else notify(code === 'NOT_FOUND' ? '视频已下架' : errorText(failure, '播放失败，请重试'))
  if (dead) return closePlayer()
  if (code === 'NOT_FOUND') load()
  // Left and come back while waiting, the player lost the link it had.
  needLink()
}
// Back on top: reload, like the folder list, and drop the link, so that a player reached by the browser's
// forward asks the server again. The same when the user is back after a long time, but the list keeps its place: it is in
// the KOL's order, and what is new is at its end.
watch([() => route.path === here, returns], ([on]) => {
  if (!on) return
  link.value = null
  load()
})
// A player reached without a tap (reload, browser forward) still needs its link.
function needLink() {
  const vid = route.params.vid as string | undefined
  if (vid && link.value?.vid !== vid) play(vid)
}
watch(() => route.params.vid, needLink, { immediate: true })
</script>

<template>
  <section class="layer sub">
    <header class="subhead">
      <button class="plain back" aria-label="返回" @click="close"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg></button>
      <h1>{{ name }}</h1>
    </header>
    <p v-if="error" class="load-error">{{ error }}<button @click="retry(load)">重试</button></p>

    <p v-if="videos?.length === 0" class="loading">暂时没有可播放的视频</p>
    <template v-else-if="videos">
      <div class="toolbar">
        <span>{{ videos.length }} 个视频</span>
        <SortMenu v-model="sort" :items="sorts" />
      </div>
      <ul class="cards">
        <li v-for="v in shown" :key="v.id" @click="play(v.id)">
          <Cover :video="v" :busy="pending === v.id" />
          <p class="title" :class="{ new: fresh(v) }">{{ v.title }}</p>
        </li>
      </ul>
    </template>
    <p v-else-if="!error" class="loading">加载中…</p>
  </section>

  <RouterView v-slot="{ Component }">
    <component
      :is="Component" v-if="Component" v-model:sort="sort"
      :vid="$route.params.vid" :link="link" :pending="pending" :name="name" :videos="shown" :fresh="fresh" :sorts="sorts"
      @play="play" @close="closePlayer"
    />
  </RouterView>
</template>

<style>
.sub { z-index: 20; }
.subhead {
  position: sticky; top: 0; z-index: 1; flex: none; display: flex; align-items: center; gap: 4px;
  padding: calc(var(--top) + 8px) 16px 8px 4px; background: var(--paper);
}
.subhead h1 { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font-size: 19px; }
.back { flex: none; display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; }
.back svg { width: 24px; height: 24px; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }

.cards { list-style: none; margin: 0; padding: 4px 20px 32px; }
.cards li { margin-bottom: 20px; cursor: pointer; }
.cards li:active .cover { opacity: .85; }
.title {
  overflow: hidden; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow-wrap: break-word;
}
/* The red dot of 有更新, before the title. */
.title.new { position: relative; text-indent: 13px; }
.title.new::before { content: ''; position: absolute; top: calc(.75em - 3.5px); left: 0; width: 7px; height: 7px; border-radius: 50%; background: var(--danger); }
.cards .title { margin-top: 8px; }
</style>
