import { computed, ref, shallowRef } from 'vue'
import { api, getToken } from '../shared/client'
import type { Item, Verdict } from './types'

// by: another reviewer has it on the screen. find: where Phone.vue finds the 发现 page.
export type Waiting = { id: string; version: string; by: string | null }
type Queue = { name: string; items: Waiting[]; top: number; find: string }

export const TOP = 3 // 夯 a day, the reviewers' own rule. A reminder: the fourth one is not refused.

// What waits for a verdict, the longest waiting first, and how many posts got 夯 today from all reviewers. App.vue asks
// for it every few seconds, the desk whenever something changes there.
export const queue = shallowRef<Queue>()
export const shown = ref<string>() // the folder on the screen of the desk. The server tells it to the other reviewers.
let seq = 0
let latest = Promise.resolve()
async function read(n: number) {
  const token = getToken()
  // Out of sight, nobody is looking at what is shown. Otherwise a page that was left open would keep it from the others.
  const at = [!document.hidden && shown.value, held.value?.item.id].filter(Boolean).join()
  const answer = await api<Queue>('GET', `/queue?at=${at}`).catch(() => undefined) // the next tick asks again
  if (n !== seq) return latest // overtaken: who waits for this one gets the answer that counts
  if (!answer || getToken() !== token) return // logged out meanwhile
  queue.value = answer
  away.value = away.value.filter(id => onWay.has(id))
}
export const refresh = () => (latest = read(++seq))

// A verdict stays here for 10 seconds, so that it can be taken back: the server has no way to undo one. It leaves at once
// when the next one is given, when the page is out of sight or left, and at the logout.
type Given = { item: Item; verdict: Verdict }
export const held = shallowRef<Given>()
export const refused = shallowRef<Given & { error: unknown }>()
let timer = 0
export function hold(given: Given) {
  send()
  held.value = given
  timer = window.setTimeout(send, 10_000)
}
export function takeBack() {
  const given = held.value
  held.value = undefined
  clearTimeout(timer)
  return given
}
export let sent: Promise<void> = Promise.resolve() // when the last one has been answered
const onWay = new Set<string>() // folders whose verdict the server has not answered yet
const away = ref<string[]>([]) // those, and the ones it answered since the queue was read: still in there
export function send() {
  const given = takeBack()
  if (!given) return
  const { id, version } = given.item
  const token = getToken()
  onWay.add(id)
  away.value = [...away.value, id]
  const answered = async (error?: unknown) => {
    onWay.delete(id)
    if (getToken() !== token) return // logged out
    await refresh()
    if (!error) return
    away.value = away.value.filter(a => a !== id) // still to be judged, also when the queue could not be read
    refused.value = { ...given, error }
  }
  sent = api('PUT', `/queue/${id}`, { version, ...given.verdict }, true).then(() => answered(), answered)
}
document.addEventListener('visibilitychange', () => document.hidden && send())

// What is left to judge.
export const waiting = computed(() => (queue.value?.items ?? []).filter(q => q.id !== held.value?.item.id && !away.value.includes(q.id)))
