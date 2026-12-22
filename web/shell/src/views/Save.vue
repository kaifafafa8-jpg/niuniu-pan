<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, call, errorText, type Video } from '../api'
import Cover from '../Cover.vue'
import { back, justSaved, tab } from '../ui'

// What 获得资源 opens. It belongs to the shell: only this page may save, and only by a tap of the user here.
const props = defineProps<{ id: string }>()
const router = useRouter()
const close = () => back(router, '/')

type Folder = { kol: { name: string }; video_count: number; videos: Video[] }
const folder = ref<Folder>()
const error = ref('')
const gone = ref(false)
// NOT_FOUND: the post was hidden or deleted while the feed still showed it (AC 9).
function fail(e: unknown, text: string) {
  gone.value = e instanceof ApiError && (e.code === 'NOT_FOUND' || e.code === 'NOT_SAVABLE')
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
let left = false
onBeforeUnmount(() => (left = true))
async function save() {
  error.value = ''
  step.value = 'saving'
  try {
    await Promise.all([call('POST', '/saves', { folder_id: props.id }), wait(STEP)])
  } catch (e) {
    step.value = 'idle'
    return fail(e, '保存失败，请重试')
  }
  step.value = 'saved'
  await wait(STEP)
  step.value = 'view'
}
function view() {
  if (left) return
  justSaved.value = props.id
  tab.value = 'drive'
  close()
}
const tap = () => (step.value === 'idle' ? save() : view())
</script>

<template>
  <div class="cloth" @click.self="close">
    <section class="sheet" role="dialog" aria-modal="true">
      <button class="plain shut" aria-label="关闭" @click="close"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18" /></svg></button>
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
        <p v-else class="err">{{ error }}<button v-if="!gone" class="plain" @click="load">重试</button></p>
      </div>
      <p v-if="folder && error" class="err">{{ error }}</p>
      <button class="primary go" :disabled="!folder || gone" @click="step !== 'saving' && tap()">
        <template v-if="step === 'idle'">立即保存</template>
        <template v-else-if="step === 'saving'"><i class="spin" />保存中</template>
        <template v-else-if="step === 'saved'"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="m3 8.5 3.2 3.2L13 5" /></svg>保存成功</template>
        <template v-else>立即查看</template>
      </button>
    </section>
  </div>
</template>

<style>
.cloth { position: fixed; inset: 0; z-index: 40; background: rgba(31, 30, 29, .36); }
.sheet {
  position: absolute; left: 0; right: 0; bottom: 0; margin: 0 auto; max-width: 480px; max-height: 100%; overflow-y: auto;
  padding: 24px 0 calc(var(--bottom) + 16px); border-radius: 16px 16px 0 0; background: var(--paper);
}
.sheet-enter-active, .sheet-leave-active { transition: background-color .25s; }
/* The second half of a double tap on 获得资源 would close it again. */
.sheet-enter-active { pointer-events: none; }
.sheet-enter-from, .sheet-leave-to { background-color: transparent; }
.sheet-enter-active .sheet, .sheet-leave-active .sheet { transition: transform .25s cubic-bezier(.2, .8, .3, 1); }
.sheet-enter-from .sheet, .sheet-leave-to .sheet { transform: translateY(100%); }

.sheet h2 { margin: 0 52px 2px 20px; font: 600 19px/1.4 var(--serif); overflow-wrap: break-word; }
.sheet > .muted { margin: 0 20px; font-size: 14px; }
.shut { position: absolute; top: 14px; right: 8px; display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; }
.shut svg { width: 22px; height: 22px; fill: none; stroke: var(--muted); stroke-width: 1.7; stroke-linecap: round; }

.shelf { display: flex; gap: 12px; margin: 18px 0 0; padding: 0 20px; overflow-x: auto; list-style: none; scrollbar-width: none; }
.shelf::-webkit-scrollbar { display: none; }
.shelf li { flex: none; width: 148px; }
.shelf .cover { border-radius: 8px; }
.shelf .time { right: 5px; bottom: 5px; padding: 0 6px; border-radius: 5px; font-size: 11px; line-height: 17px; }
.shelf .title { height: 40px; margin-top: 6px; font-size: 13px; line-height: 20px; }
.shelf .rest { display: flex; align-items: center; justify-content: center; width: 88px; height: 83px; }
/* As high as the title, the line under it and the row of videos, so the sheet does not jump. */
.hollow { display: flex; align-items: center; justify-content: center; height: 197px; }

.sheet > .err { margin: 12px 20px 0; text-align: center; }
.sheet .err button { margin-left: 10px; color: inherit; text-decoration: underline; }
.go { display: flex; align-items: center; justify-content: center; gap: 8px; width: calc(100% - 40px); height: 48px; margin: 18px 20px 0; font-size: 16px; font-weight: 600; }
.go .spin { width: 18px; height: 18px; }
.go svg { width: 18px; height: 18px; fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
</style>
