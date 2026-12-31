<script lang="ts">
// Skipped ones go to the end, for this reviewer until the page is closed: one hard case must not hold up the rest. Outlives
// a look at the other pages.
const skipped = ref<string[]>([])
watch(queue, q => {
  // One that is gone starts anew when it comes back.
  skipped.value = skipped.value.filter(id => q?.items.some(i => i.id === id))
  if (!q) refused.value = undefined // logged out
})
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { ApiError, api, errorText } from '../../shared/client'
import { gradeName } from '../../shared/grades'
import { keys } from '../keys'
import { held, hold, queue, refresh, refused, send, shown, takeBack, waiting, type Waiting } from '../queue'
import type { Item, Verdict } from '../types'
import ItemView from './ItemView.vue'

const same = (e: unknown, ...codes: string[]) => e instanceof ApiError && codes.includes(e.code)
const name = (i: Item) => `${i.kol.name}：${i.text?.trim().replace(/^(.{14}).+/s, '$1…') || i.folder || '（没有正文）'}`

const item = shallowRef<Item>()
const marks = shallowRef<Verdict['videos']>({}) // what this reviewer had said about its videos, when it comes back
const notice = ref('') // what has happened since the last verdict
const say = (words: string) => notice.value.includes(words) || (notice.value += words)
const trouble = ref('') // the next one could not be read

// Set when the page itself puts another item on the screen: a key or a click meant for the one before must not judge what
// the reviewer has not seen. Until the reviewer says so, by the button that has the focus, nothing here takes a verdict.
const locked = ref(false)
const go = useTemplateRef('go')
const view = useTemplateRef('view')
watch(go, button => button?.focus())
function carryOn() {
  locked.value = false
  notice.value = ''
}

// What another reviewer has on the screen is left to them.
const turn = computed(() => {
  const free = waiting.value.filter(q => !q.by)
  return [...free.filter(q => !skipped.value.includes(q.id)), ...skipped.value.flatMap(id => free.find(q => q.id === id) ?? [])]
})

const rest = computed(() => turn.value.filter(q => q.id !== shown.value))
const other = computed(() => waiting.value.find(q => q.id === shown.value)?.by)

// The next one is read ahead, so that it is there at once.
const key = (q: Waiting) => `${q.id} ${q.stamp}`
const fetchItem = (q: Waiting) => api<Item>('GET', `/queue/${q.id}`)
let ahead: { key: string; item: Promise<Item | void> } | undefined

// Shows this item, or with none given the one that has waited longest.
let stamp: string | null // of what is shown, or on its way to the screen
let asked = 0
async function open(given?: Waiting) {
  const n = ++asked
  const q = given ?? turn.value[0]
  item.value = undefined
  shown.value = q?.id
  if (!q) return
  stamp = q.stamp
  try {
    const next = (ahead?.key === key(q) && (await ahead.item)) || (await fetchItem(q))
    if (n !== asked) return // meanwhile another one was asked for
    show(next)
  } catch (e) {
    if (n !== asked) return
    shown.value = undefined // tried again with the next answer of the queue
    if (same(e, 'NOT_FOUND')) refresh() // gone since the queue was read
    else trouble.value = errorText(e)
    return
  }
  const since = performance.now()
  await refresh() // the others are told
  if (n !== asked) return
  // One of them has told the server first, after the queue was read. As long as no verdict can be meant for it (ItemView),
  // it is left to them.
  if (!given && performance.now() - since < 400 && queue.value?.items.find(i => i.id === q.id)?.by) return void open()
  const after = rest.value[0]
  ahead = after && { key: key(after), item: fetchItem(after).catch(() => {}) }
}
function show(it: Item, before: Verdict['videos'] = {}) {
  item.value = it
  trouble.value = ''
  marks.value = before
  shown.value = it.id
  stamp = it.stamp
}

// The KOL and the other reviewers go on while an item is on the screen.
function check() {
  if (!shown.value) return void open()
  const now = waiting.value.find(q => q.id === shown.value)
  if (now?.stamp === stamp) return
  say(now ? '这条刚有变化，已换成最新的，请重新看。' : '刚才那条不用审了：别人已经审完，KOL 取消了送审，或者账号停用了。' + (turn.value.length ? '已换下一条。' : ''))
  locked.value = true
  open(now)
}
watch(waiting, check)
onMounted(check)
onBeforeUnmount(() => {
  asked++
  shown.value = undefined
  send()
})

// Comes back to the screen, whatever is there. What the server has refused is read again, also when it is the same
// submission: one of its videos may have been judged on its own meanwhile.
watch(refused, r => {
  if (!r) return
  refused.value = undefined
  const q = waiting.value.find(w => w.id === r.item.id)
  const changed = same(r.error, 'INVALID_STATE', 'NOT_FOUND')
  const why = changed ? '它刚有变化，或者别人先审了' : errorText(r.error)
  say(`「${name(r.item)}」的结果没有生效：${why}。${q ? '请重新审。' : '它已经不在待审核里了。'}`)
  locked.value ||= !!q
  if (!changed && q?.stamp === r.item.stamp) bring(r)
  else if (q) open(q)
}, { immediate: true })

// Back on the screen as it was, without asking the server.
function bring({ item, verdict }: { item: Item; verdict: Verdict }) {
  asked++
  show(item, verdict.videos)
  refresh()
}

function judge(verdict: Verdict) {
  notice.value = ''
  hold({ item: item.value!, verdict })
  open()
}

// While a reason is asked for, neither button is on the screen: nor do their keys count, or what he writes would be lost.
const deaf = () => locked.value || !!view.value?.asking
function undo() {
  const given = !deaf() && takeBack()
  if (!given) return
  notice.value = ''
  bring(given)
}

function skip() {
  if (deaf() || !item.value || !rest.value.length) return
  const { id } = item.value
  skipped.value = [...skipped.value.filter(s => s !== id), id]
  notice.value = ''
  open()
}
keys({ KeyS: skip, KeyZ: undo })
</script>

<template>
  <p v-if="notice || trouble" class="strip" role="status">{{ notice }}{{ trouble }}<button v-if="locked" ref="go" @click="carryOn">知道了<kbd>回车</kbd></button></p>
  <p v-if="item && other" class="strip other">还有别人在看：{{ other }}</p>
  <ItemView v-if="item" ref="view" :key="`${item.id} ${item.stamp}`" :item="item" :before="marks" desk :locked="locked" @verdict="judge">
    <template #left>
      <p v-if="held" class="last" :class="{ err: !held.verdict.grade }">
        <span>上一条{{ held.verdict.grade ? `定为 ${gradeName(held.verdict.grade)}` : `不通过：${held.verdict.reason}` }}，10 秒后生效</span><small>{{ name(held.item) }}</small>
      </p>
    </template>
    <template #right>
      <button v-if="held" :disabled="locked" @click="undo">撤销上一条<kbd>Z</kbd></button>
      <button :disabled="locked || !rest.length" @click="skip">跳过<kbd>S</kbd></button>
    </template>
  </ItemView>
  <div v-else-if="queue && !turn.length" class="none">
    <h2>{{ waiting.length ? '剩下的都有人在看' : '都审完了' }}</h2>
    <p class="muted">有新的会自动出现在这里。</p>
    <button v-if="held" :disabled="locked" @click="undo">撤销上一条<kbd>Z</kbd></button>
  </div>
</template>

<style>
.strip { flex: none; margin: 0; padding: 6px 16px; background: var(--clay); color: #fff; text-align: center; }
.strip button { margin-left: 12px; }
.strip.other { background: var(--danger-ground); color: var(--danger); }
.last { display: grid; margin: 0; line-height: 1.4; }
.last * { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.last small { color: var(--muted); }
.item .right button { margin-left: 8px; }
.none { margin: auto; text-align: center; }
</style>
