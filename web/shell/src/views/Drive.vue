<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { call, errorText, loader } from '../api'
import { byName, folderIcon, stored, tab } from '../ui'

type SavedFolder = {
  folder_id: string; name: string; kol: { id: string; name: string; avatar_url: string | null }; saved_at: string
  video_count: number
}

const router = useRouter()
const route = useRoute()
const folders = ref<SavedFolder[] | null>(null)
const error = ref('')
const load = loader('/saves', folders, error)

// Reload every time the list comes into view (tab switch, or back from a folder): a KOL's rename or new
// videos must show on the next look (AC 6, 10, 11). The old list stays on screen meanwhile.
watch(() => tab.value === 'drive' && route.path === '/', on => on && load(), { immediate: true })

// The server returns newest saves first, so "oldest" is that order reversed.
const sorts = { recent: '最近保存', oldest: '最早保存', name: '名字' } as const
const sort = stored('sort_folders', Object.keys(sorts) as (keyof typeof sorts)[])
const shown = computed(() => {
  const list = folders.value ?? []
  if (sort.value === 'oldest') return [...list].reverse()
  if (sort.value === 'name') return [...list].sort((a, b) => byName(a.name, b.name))
  return list
})

const open = (f: SavedFolder) => router.push({ path: `/folders/${f.folder_id}`, state: { name: f.name } })

// The ⋯ menu is placed against the button, above it when the button is near the bottom of the screen.
const menu = ref<{ folder: SavedFolder; style: Record<string, string> } | null>(null)
function openMenu(folder: SavedFolder, e: MouseEvent) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  const right = `${innerWidth - r.right}px`
  const up = r.bottom > innerHeight - 160
  menu.value = { folder, style: up ? { right, bottom: `${innerHeight - r.top}px` } : { right, top: `${r.bottom}px` } }
}

// Deleting is one folder at a time, after a confirm: once the author hides the post it cannot be saved
// again (AC 9). Only this user's save goes; the KOL's folder and other users are untouched (AC 8).
const confirming = ref<SavedFolder | null>(null)
const deleting = ref(false)
const deleteError = ref('')
function askDelete() {
  confirming.value = menu.value!.folder
  menu.value = null
  deleteError.value = ''
}
async function remove() {
  const id = confirming.value!.folder_id
  deleting.value = true
  deleteError.value = ''
  try {
    await call('DELETE', `/saves/${id}`)
    folders.value = folders.value!.filter(f => f.folder_id !== id)
    confirming.value = null
    load()
  } catch (e) {
    deleteError.value = errorText(e, '删除失败，请重试')
  }
  deleting.value = false
}
</script>

<template>
  <section>
    <header class="head"><h1>网盘</h1></header>
    <p v-if="error" class="load-error">{{ error }}<button @click="load">重试</button></p>

    <div v-if="folders?.length === 0" class="blank">
      <svg class="icon big" viewBox="0 0 24 24" aria-hidden="true"><path :d="folderIcon" /></svg>
      <p class="blank-title">网盘还是空的</p>
      <p class="muted">在「发现」里看到喜欢的内容，<br />点保存，它就会出现在这里</p>
      <button class="primary" @click="tab = 'discover'">去发现</button>
    </div>

    <template v-else-if="folders">
      <div class="toolbar">
        <span>{{ folders.length }} 个文件夹</span>
        <label class="sort">
          {{ sorts[sort] }}<svg viewBox="0 0 12 12" aria-hidden="true"><path d="M3 4.5 6 7.5l3-3" /></svg>
          <select v-model="sort" aria-label="排序">
            <option v-for="(label, key) in sorts" :key="key" :value="key">{{ label }}</option>
          </select>
        </label>
      </div>
      <ul class="rows">
        <li v-for="f in shown" :key="f.folder_id" @click="open(f)">
          <svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path :d="folderIcon" /></svg>
          <div class="text">
            <p class="name">{{ f.name }}</p>
            <p class="muted">{{ f.video_count }} 个视频</p>
          </div>
          <button class="plain more" aria-label="更多" @click.stop="openMenu(f, $event)">
            <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg>
          </button>
        </li>
      </ul>
    </template>

    <p v-else-if="!error" class="loading">加载中…</p>

    <Teleport to="body">
      <div v-if="menu" class="backdrop clear" @click="menu = null" />
      <div v-if="menu" class="menu" :style="menu.style">
        <button class="plain danger" @click="askDelete">删除</button>
      </div>
      <div v-if="confirming" class="backdrop" @click.self="!deleting && (confirming = null)">
        <div class="dialog" role="dialog" aria-modal="true">
          <p class="dialog-title">删除「{{ confirming.name }}」？</p>
          <p class="muted">删除后，如果作者已下架该内容，将无法再次保存。</p>
          <p v-if="deleteError" class="err">{{ deleteError }}</p>
          <div class="actions">
            <button :disabled="deleting" @click="confirming = null">取消</button>
            <button class="primary danger" :disabled="deleting" @click="remove">{{ deleting ? '删除中…' : '删除' }}</button>
          </div>
        </div>
      </div>
    </Teleport>
  </section>
</template>

<style>
.rows { list-style: none; margin: 0; padding: 0 0 24px; border-top: 1px solid var(--line); }
.rows li { display: flex; align-items: center; gap: 14px; padding: 0 8px 0 20px; min-height: 64px; border-bottom: 1px solid var(--line); cursor: pointer; }
.rows li:active { background: var(--hover); }
.rows .text { flex: 1; min-width: 0; padding: 10px 0; }
.rows .name { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.icon { flex: none; width: 26px; height: 26px; fill: none; stroke: var(--muted); stroke-width: 1.3; stroke-linejoin: round; }
.icon.big { width: 56px; height: 56px; stroke-width: .9; }
.more { flex: none; display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; }
.more svg { width: 20px; height: 20px; fill: var(--muted); }

.blank { display: flex; flex-direction: column; align-items: center; gap: 10px; padding: 18vh 32px 0; text-align: center; }
.blank-title { margin-top: 6px; font: 600 18px/1.4 var(--serif); }
.blank .muted { font-size: 14px; line-height: 1.7; }
.blank button { margin-top: 14px; }

.backdrop { position: fixed; inset: 0; z-index: 50; background: rgba(31, 30, 29, .36); display: flex; align-items: center; justify-content: center; padding: 24px; }
.backdrop.clear { background: none; }
.menu { position: fixed; z-index: 51; min-width: 120px; padding: 4px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); box-shadow: 0 6px 24px rgba(31, 30, 29, .08); }
.menu button { display: block; width: 100%; padding: 10px 14px; border-radius: 6px; text-align: left; }
.menu button:active { background: var(--hover); }
.danger { color: var(--danger); }
.dialog { width: 100%; max-width: 320px; padding: 22px 20px 16px; border-radius: 12px; background: var(--surface); }
.dialog-title { margin-bottom: 8px; font: 600 17px/1.4 var(--serif); overflow-wrap: anywhere; }
.dialog .muted { font-size: 14px; line-height: 1.6; }
.dialog .err { margin-top: 8px; }
.actions { display: flex; justify-content: flex-end; gap: 10px; margin-top: 20px; }
button.primary.danger { background: var(--danger); border-color: var(--danger); color: #fff; }
</style>
