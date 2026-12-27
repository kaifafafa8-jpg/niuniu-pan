<script lang="ts">
// Skipped ones go to the end, for this reviewer until the page is closed: one hard case must not hold up the rest. Outlives
// a look at the other pages.
const skipped = ref<string[]>([])
watch(queue, q => {
  if (q) return
  skipped.value = [] // logged out
  refused.value = undefined
})
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { ApiError, api, errorText } from '../../shared/client'
import { gradeName } from '../../shared/grades'
import { keys } from '../../shared/keys'
import { held, hold, queue, refresh, refused, send, shown, takeBack, waiting, type Waiting } from '../queue'
import type { Item, Verdict } from '../types'
import ItemView from './ItemView.vue'

const same = (e: unknown, ...codes: string[]) => e instanceof ApiError && codes.includes(e.code)
const name = (i: Item) => `${i.kol.name}：${i.text?.trim().slice(0, 14) || i.folder}`

const item = shallowRef<Item>()
const marks = shallowRef<Verdict['videos']>({}) // what this reviewer had said about its videos, when it comes back
const notice = ref('')

// What another reviewer has on the screen is left to them.
const turn = computed(() => {
  const free = waiting.value.filter(q => !q.by)
  return [...free.filter(q => !skipped.value.includes(q.id)), ...skipped.value.flatMap(id => free.find(q => q.id === id) ?? [])]
})

const rest = computed(() => turn.value.filter(q => q.id !== shown.value))

// The next one is read ahead, so that it is there at once.
const key = (q: Waiting) => `${q.id} ${q.version}`
const fetchItem = (q: Waiting) => api<Item>('GET', `/queue/${q.id}`)
let ahead: { key: string; item: Promise<Item | void> } | undefined

// Shows this item, or with none given the one that has waited longest.
let version = '' // of what is shown, or on its way to the screen
let asked = 0
async function open(q: Waiting | undefined = turn.value[0], before: Verdict['videos'] = {}) {
  const n = ++asked
  item.value = undefined
  shown.value = q?.id
  if (!q) return
  version = q.version
  try {
    const next = (ahead?.key === key(q) && (await ahead.item)) || (await fetchItem(q))
    if (n !== asked) return // meanwhile another one was asked for
    show(next, before)
    refresh() // the others are told
    const after = rest.value[0]
    ahead = after && { key: key(after), item: fetchItem(after).catch(() => {}) }
  } catch (e) {
    if (n !== asked) return
    shown.value = undefined // tried again with the next answer of the queue
    // NOT_FOUND: gone from the queue since it was read.
    if (!same(e, 'NOT_FOUND')) notice.value = errorText(e)
  }
}
function show(it: Item, before: Verdict['videos']) {
  item.value = it
  marks.value = before
  shown.value = it.id
  version = it.version
}

// The KOL and the other reviewers go on while an item is on the screen.
function check() {
  if (!shown.value) return void open()
  const now = waiting.value.find(q => q.id === shown.value)
  if (now?.version === version) return
  notice.value = now ? '这条刚有变化，已换成最新的，请重新看。' : '刚才那条不用审了：别人已经审完，或者 KOL 正在改、已经删掉。已换下一条。'
  open(now)
}
watch(waiting, check)
onMounted(check)
onBeforeUnmount(() => {
  asked++
  shown.value = undefined
  send()
})

// Comes back to the screen, whatever is there.
watch(refused, r => {
  if (!r) return
  refused.value = undefined
  const q = waiting.value.find(w => w.id === r.item.id)
  const why = same(r.error, 'INVALID_STATE', 'NOT_FOUND') ? '它刚有变化，或者别人先审了' : errorText(r.error)
  notice.value = `「${name(r.item)}」的结果没有生效：${why}。${q ? '请重新审这一条。' : '它已经不在待审核里了。'}`
  if (q) open(q, q.version === r.item.version ? r.verdict.videos : {})
}, { immediate: true })

function judge(verdict: Verdict) {
  notice.value = ''
  hold({ item: item.value!, verdict })
  open()
}

function undo() {
  const given = takeBack()
  if (!given) return
  notice.value = ''
  asked++
  show(given.item, given.verdict.videos)
  refresh()
}

function skip() {
  if (!item.value || !rest.value.length) return
  const { id } = item.value
  skipped.value = [...skipped.value.filter(s => s !== id), id]
  notice.value = ''
  open()
}
keys({ KeyS: skip, KeyZ: undo })
</script>

<template>
  <p v-if="notice" class="strip" role="status">{{ notice }}</p>
  <ItemView v-if="item" :key="`${item.id} ${item.version}`" :item="item" :before="marks" desk @verdict="judge">
    <template #left>
      <p v-if="held" class="last" :class="{ err: !held.verdict.grade }">
        <span>上一条{{ held.verdict.grade ? `定为 ${gradeName(held.verdict.grade)}` : `不通过：${held.verdict.reason}` }}，10 秒后生效</span><small>{{ name(held.item) }}</small>
      </p>
    </template>
    <template #right>
      <button v-if="held" @click="undo">撤销上一条<kbd>Z</kbd></button>
      <button :disabled="!rest.length" @click="skip">跳过<kbd>S</kbd></button>
    </template>
  </ItemView>
  <div v-else-if="queue && !turn.length" class="none">
    <h2>{{ waiting.length ? '剩下的都有人在看' : '都审完了' }}</h2>
    <p class="muted">有新的会自动出现在这里。</p>
    <button v-if="held" @click="undo">撤销上一条<kbd>Z</kbd></button>
  </div>
</template>

<style>
.strip { flex: none; margin: 0; padding: 6px 16px; background: var(--clay); color: #fff; text-align: center; }
.last { display: grid; margin: 0; line-height: 1.4; }
.last * { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.last small { color: var(--muted); }
.item .right button { margin-left: 8px; }
.none { margin: auto; text-align: center; }
</style>
