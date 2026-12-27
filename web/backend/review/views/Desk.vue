<script lang="ts">
// Outlives a look at the other pages: what is still on its way to the server, and what was skipped.

// The verdicts, the last one at the end: to take back, and to leave out of the queue until the server does.
// id: the server has it. left: and the queue was read since; what is in there again after that was put back by somebody.
type Done = { item: Item; verdict: Verdict; id?: string; left?: boolean }
const done = ref<Done[]>([])
// Skipped ones go to the end, for this reviewer until the page is closed: one hard case must not hold up the rest.
const skipped = ref<string[]>([])
const notice = ref('')
const sending = ref(0)
let line = Promise.resolve()
watch(queue, q => {
  if (!q) done.value = skipped.value = [] // logged out
  done.value.forEach(d => (d.left = !!d.id))
})
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, api, errorText, getToken } from '../../shared/client'
import { gradeName } from '../../shared/grades'
import { keys } from '../../shared/keys'
import { queue, refresh } from '../queue'
import type { Item, Verdict } from '../types'
import ItemView from './ItemView.vue'

type Waiting = { id: string; version: string }
const key = (q: Waiting) => `${q.id} ${q.version}`
const same = (e: unknown, ...codes: string[]) => e instanceof ApiError && codes.includes(e.code)
const name = (i: Item) => `${i.kol.name}：${i.text.trim().slice(0, 14) || i.folder}`

const item = ref<Item>()
const marks = ref<Verdict['videos']>({}) // what this reviewer had said about its videos, after an undo

const last = computed(() => done.value.at(-1))
const waiting = computed(() => {
  const judged = new Set(done.value.filter(d => !d.left).map(d => key(d.item)))
  const all = (queue.value?.items ?? []).filter(q => !judged.has(key(q)))
  return [...all.filter(q => !skipped.value.includes(q.id)), ...skipped.value.flatMap(id => all.find(q => q.id === id) ?? [])]
})

// The next one is read ahead, so that it is there at once.
const read = new Map<string, Promise<Item>>()
function get(q: Waiting) {
  if (!read.has(key(q))) read.set(key(q), api<Item>('GET', `/queue/${q.id}`).catch(e => (read.delete(key(q)), Promise.reject(e))))
  return read.get(key(q))!
}

// Shows this item, or with none given the one that has waited longest.
let wanted: Waiting | undefined
async function open(q: Waiting | undefined = waiting.value[0]) {
  wanted = q
  item.value = undefined
  marks.value = {}
  if (!q) return
  try {
    const next = await get(q)
    if (wanted !== q) return // meanwhile another one was asked for
    item.value = next
    const after = waiting.value.find(w => w.id !== q.id)
    if (after) get(after).catch(() => {}) // asked for again when its turn comes
  } catch (e) {
    // NOT_FOUND: gone from the queue since it was read. The next refresh leaves it out.
    if (!same(e, 'NOT_FOUND')) notice.value = errorText(e)
  }
}

// The KOL and the other reviewers go on while an item is on the screen.
function check() {
  if (!item.value) return void open()
  if (sending.value) return
  const now = waiting.value.find(q => q.id === item.value!.id)
  if (!now) notice.value = `「${name(item.value)}」刚被别人审完，或者被 KOL 删掉了，已换下一条。`
  else if (now.version !== item.value.version) notice.value = '这条刚有变化，已换成最新的，请重新看。'
  else return
  open(now)
}
watch([waiting, sending], check)
onMounted(check)
onBeforeUnmount(() => {
  notice.value = ''
  done.value = done.value.filter(d => !d.left) // may be changed over there: no longer for Z
})

// Verdicts are sent one after the other, and the screen does not wait for them: the next item is there with the key.
function send(what: () => Promise<unknown>, refused: (e: unknown) => void) {
  sending.value++
  const who = getToken() // not in the name of somebody who has logged in meanwhile
  line = line.then(async () => void (getToken() === who && (await what()))).catch(refused).then(refresh).then(() => void sending.value--)
}

function judge(verdict: Verdict) {
  const mine: Done = reactive({ item: item.value!, verdict })
  const { id, version } = mine.item
  done.value.push(mine)
  notice.value = ''
  open()
  send(async () => (mine.id = (await api<{ id: string }>('PUT', `/queue/${id}`, { version, ...verdict })).id), e => {
    done.value = done.value.filter(d => d !== mine)
    const why = same(e, 'INVALID_STATE', 'NOT_FOUND') ? '它刚有变化，或者别人先审了' : errorText(e)
    notice.value = `「${name(mine.item)}」的结果没有生效：${why}。还要审的话，它会再出现在这里。`
  })
}

function undo() {
  const mine = done.value.pop()
  if (!mine) return
  notice.value = ''
  wanted = undefined
  item.value = mine.item
  marks.value = mine.verdict.videos
  // Without an id it was refused: what stands now is the verdict of somebody else.
  send(async () => mine.id && api('DELETE', `/verdicts/${mine.id}`), e => {
    const late = same(e, 'INVALID_STATE', 'NOT_FOUND')
    if (!late) done.value.push(mine)
    notice.value = late ? '这条后来又有变化，撤销不了。请到【已审记录】里改。' : errorText(e)
    open()
  })
}

function skip() {
  if (!item.value || waiting.value.length < 2) return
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
      <p v-if="last" class="last" :class="{ err: !last.verdict.grade }">
        <span>上一条{{ last.verdict.grade ? `已定为 ${gradeName(last.verdict.grade)}` : `不通过：${last.verdict.reason}` }}</span><small>{{ name(last.item) }}</small>
      </p>
    </template>
    <template #right>
      <button v-if="last" @click="undo">撤销上一条<kbd>Z</kbd></button>
      <button :disabled="waiting.length < 2" @click="skip">跳过<kbd>S</kbd></button>
    </template>
  </ItemView>
  <div v-else-if="queue && !waiting.length" class="none">
    <h2>都审完了</h2>
    <p class="muted">有新的会自动出现在这里。</p>
    <button v-if="last" @click="undo">撤销上一条<kbd>Z</kbd></button>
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
