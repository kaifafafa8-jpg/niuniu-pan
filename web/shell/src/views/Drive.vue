<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { call, errorText, loader, result } from '../api'
import { bought, loadBought, pinnedFirst } from '../bought'
import { retry } from '../connect'
import Menu from '../Menu.vue'
import SortMenu from '../SortMenu.vue'
import { folderIcon, justSaved, notify, owned, part, returns, sorted, stored, tab } from '../ui'
import Bought from './Bought.vue'

// seen_at: the ready_at of the newest video this user has seen in the folder, 1970 if none. has_update: there is a newer one.
type SavedFolder = { folder_id: string; name: string; video_count: number; pinned: boolean; has_update: boolean; seen_at: string }

const router = useRouter()
const route = useRoute()
// Known before the first look at this page, so that the two parts do not come up under the finger. Of this user alone.
part.value = 'saved'
bought.value = null
loadBought()
watch(result, r => r?.status === 'paid' && r.order.resource && loadBought())
const folders = ref<SavedFolder[] | null>(null)
const error = ref('')
const load = loader('/saves', folders, error)

const sorts = { recent: '最近保存', oldest: '最早保存', name: '名字顺序', name_desc: '名字倒序' }
const sort = stored('sort_folders', Object.keys(sorts) as (keyof typeof sorts)[])

// Reload every time the list comes into view (tab switch, or back from a folder): a KOL's rename or new
// videos must show on the next look (AC 6, 10, 11). The old list stays on screen meanwhile. After a long time away it
// starts at the top.
const pane = ref<HTMLElement>()
const marked = ref('')
let known = returns.value
watch([() => tab.value === 'drive' && route.path === '/', returns], async ([on]) => {
  if (!on) return
  loadBought()
  const id = justSaved.value
  justSaved.value = marked.value = ''
  if (id) {
    part.value = 'saved'
    sort.value = 'recent'
  }
  if (id || known !== returns.value) pane.value!.scrollTop = 0
  known = returns.value
  // Marked only once it is in its place: the old list may not have it, or have it further down.
  await load()
  if (!id) return
  marked.value = id
  await nextTick()
  // Not always the first one: the pinned folders are above it.
  pane.value!.querySelector('.marked')?.scrollIntoView({ block: 'center' })
}, { immediate: true })

// A part is a list that comes into view, so it is read anew too.
function show(p: typeof part.value) {
  part.value = p
  pane.value!.scrollTop = 0
  p === 'bought' ? loadBought() : load()
}

// Pinned folders are on top; the sort holds for them as for the others.
const shown = computed(() => pinnedFirst(sorted(folders.value ?? [], sort.value, f => f.name), f => f.pinned))

function open(f: SavedFolder) {
  f.has_update = false
  router.push({ path: `/folders/${f.folder_id}`, state: { name: f.name, seen: f.seen_at } })
  // Until the list has loaded anew, which it does on the way back. An answer from before would bring both back.
  f.seen_at = ''
  load.drop()
}

// The row jumps to another place, often out of sight, so a line says what happened.
async function pin(f: SavedFolder) {
  try {
    await call(f.pinned ? 'DELETE' : 'PUT', `/saves/${f.folder_id}/pin`)
    notify(f.pinned ? '已取消置顶' : '已置顶')
  } catch (e) {
    notify(errorText(e, '操作失败，请重试'))
  }
  load()
}

// Deleting is one folder at a time, after a confirm: once the author hides the post it cannot be saved
// again (AC 9). Only this user's save goes; the KOL's folder and other users are untouched (AC 8).
const confirming = ref<SavedFolder | null>(null)
const deleting = ref(false)
const deleteError = ref('')
function askDelete(f: SavedFolder) {
  confirming.value = f
  deleteError.value = ''
}
async function remove() {
  const id = confirming.value!.folder_id
  deleting.value = true
  deleteError.value = ''
  try {
    await call('DELETE', `/saves/${id}`)
    owned.value = { fid: id, on: false }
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
  <section ref="pane">
    <header class="head"><h1>网盘</h1></header>
    <nav v-if="bought?.length" class="parts" role="tablist">
      <button v-for="(name, p) in { saved: '已保存', bought: '已购买' }" :key="p" class="plain" role="tab" :aria-selected="p === part" @click="show(p)">{{ name }}</button>
    </nav>
    <Bought v-if="part === 'bought'" />
    <template v-else>
      <p v-if="error" class="load-error">{{ error }}<button @click="retry(load)">重试</button></p>

      <div v-if="folders?.length === 0" class="blank">
        <svg class="icon big" viewBox="0 0 24 24" aria-hidden="true"><path :d="folderIcon" /></svg>
        <p class="blank-title">网盘还是空的</p>
        <p class="muted">在「发现」里看到喜欢的内容，<br />点保存，它就会出现在这里</p>
        <button class="primary" @click="tab = 'discover'">去发现</button>
      </div>

      <template v-else-if="folders">
        <div class="toolbar">
          <span>{{ folders.length }} 个文件夹</span>
          <SortMenu v-model="sort" :items="sorts" />
        </div>
        <ul class="rows">
          <li v-for="f in shown" :key="f.folder_id" :class="{ marked: f.folder_id === marked, pinned: f.pinned }" @click="open(f)">
            <svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path :d="folderIcon" /></svg>
            <div class="text">
              <p class="name">{{ f.name }}</p>
              <p class="muted">
                <span v-if="f.pinned" class="pin">置顶</span>{{ f.video_count }} 个视频<span v-if="f.has_update" class="fresh">有更新</span>
              </p>
            </div>
            <Menu class="more" label="更多" :items="{ pin: f.pinned ? '取消置顶' : '置顶', remove: '删除' }" danger="remove" @pick="$event === 'pin' ? pin(f) : askDelete(f)">
              <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg>
            </Menu>
          </li>
        </ul>
      </template>

      <p v-else-if="!error" class="loading">加载中…</p>
    </template>

    <Teleport to="body">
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
.parts { display: flex; gap: 24px; margin-bottom: 6px; padding: 0 20px; border-bottom: 1px solid var(--line); }
.parts button { position: relative; height: 40px; color: var(--muted); font-size: 16px; border-radius: 0; }
.parts button:active { background: none; }
.parts button[aria-selected='true'] { color: var(--ink); font-weight: 600; }
.parts button[aria-selected='true']::after { content: ''; position: absolute; left: 0; right: 0; bottom: -1px; height: 2px; background: var(--ink); }
.rows { list-style: none; margin: 0; padding: 0 0 24px; border-top: 1px solid var(--line); }
.rows li { display: flex; align-items: center; gap: 14px; padding: 0 8px 0 20px; min-height: 64px; border-bottom: 1px solid var(--line); cursor: pointer; }
.rows li:active { background: var(--hover); }
.rows .pinned { background: #f3f0e6; }
.pin { margin-right: 8px; color: var(--accent); }
.fresh { margin-left: 8px; color: var(--danger); }
.fresh::before { content: ''; display: inline-block; width: 7px; height: 7px; margin-right: 4px; border-radius: 50%; background: currentColor; vertical-align: 1px; }
/* 立即查看 and 查看资源 land here, and it fades by itself. */
.rows li.marked { animation: marked 4s ease-out; }
@keyframes marked { 0%, 60% { background: #e4ecf7; box-shadow: inset 3px 0 var(--accent); } }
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

button.primary.danger { background: var(--danger); border-color: var(--danger); color: #fff; }
</style>
