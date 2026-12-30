<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, call, errorText, type Video } from '../api'
import { retry } from '../connect'
import Cover from '../Cover.vue'
import Sheet from '../Sheet.vue'
import { owned, toDrive } from '../ui'

// What 获取资源 opens. It belongs to the shell: only this page may save, and only by a tap of the user here.
const props = defineProps<{ id: string }>()
const router = useRouter()
// Back to the page below: 发现, or that of a KOL over the folders bought from him.
const close = () => (history.state?.back ? router.back() : router.replace('/'))

type Folder = { kol: { name: string }; video_count: number; videos: Video[] }
const folder = ref<Folder>()
const error = ref('')
const gone = ref(false)
// NOT_FOUND: the post was hidden or taken down while the feed still showed it (AC 9).
function fail(e: unknown, text: string) {
  gone.value = e instanceof ApiError && e.code === 'NOT_FOUND'
  error.value = gone.value ? '内容已下架，无法保存' : errorText(e, text)
}
async function load() {
  error.value = ''
  try {
    folder.value = await call<Folder>('GET', `/folders/${props.id}`)
  } catch (e) {
    fail(e, '加载失败')
  }
}
load()

// The save itself takes a moment too short to see; each step stays long enough to be read (check C4).
const STEP = 800
const wait = (ms: number) => new Promise(r => setTimeout(r, ms))
const step = ref<'idle' | 'saving' | 'saved' | 'view'>('idle')
async function save() {
  error.value = ''
  step.value = 'saving'
  try {
    await Promise.all([call('POST', '/saves', { folder_id: props.id }), wait(STEP)])
  } catch (e) {
    step.value = 'idle'
    return fail(e, '保存失败，请重试')
  }
  owned.value = { fid: props.id, on: true }
  step.value = 'saved'
  await wait(STEP)
  step.value = 'view'
}
function view() {
  toDrive({ saved: props.id })
  close()
}
const tap = () => (step.value === 'idle' ? save() : view())
</script>

<template>
  <Sheet @close="close">
    <template v-if="folder">
      <h2>{{ folder.kol.name }} 给你分享了 {{ folder.video_count }} 个视频</h2>
      <p class="muted">保存后，即可观看</p>
      <ul class="shelf">
        <li v-for="v in folder.videos" :key="v.id"><Cover :video="v" still /><p class="title">{{ v.title }}</p></li>
        <li v-if="folder.video_count > folder.videos.length" class="rest muted">还有 {{ folder.video_count - folder.videos.length }} 个</li>
      </ul>
    </template>
    <div v-else class="hollow">
      <p v-if="!error" class="loading">加载中…</p>
      <p v-else class="err">{{ error }}<button v-if="!gone" class="plain" @click="retry(load)">重试</button></p>
    </div>
    <p v-if="folder && error" class="err">{{ error }}</p>
    <button class="primary go" :disabled="!folder || gone" @click="step !== 'saving' && tap()">
      <template v-if="step === 'idle'">立即保存</template>
      <template v-else-if="step === 'saving'"><i class="spin" />保存中</template>
      <template v-else-if="step === 'saved'"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="m3 8.5 3.2 3.2L13 5" /></svg>保存成功</template>
      <template v-else>立即查看</template>
    </button>
  </Sheet>
</template>

<style>
.shelf { display: flex; gap: 12px; margin: 18px 0 0; padding: 0 20px; overflow-x: auto; list-style: none; scrollbar-width: none; }
.shelf::-webkit-scrollbar { display: none; }
.shelf li { flex: none; width: 148px; }
.shelf .cover { border-radius: 8px; }
.shelf .time { right: 5px; bottom: 5px; padding: 0 6px; border-radius: 5px; font-size: 11px; line-height: 17px; }
.shelf .title { height: 40px; margin-top: 6px; font-size: 13px; line-height: 20px; }
.shelf .rest { display: flex; align-items: center; justify-content: center; width: 88px; height: 83px; }
/* As high as the title, the line under it and the row of videos, so the sheet does not jump. */
.hollow { display: flex; align-items: center; justify-content: center; height: 197px; }

.sheet .err button { margin-left: 10px; color: inherit; text-decoration: underline; }
.go .spin { width: 18px; height: 18px; }
.go svg { width: 18px; height: 18px; fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
</style>
