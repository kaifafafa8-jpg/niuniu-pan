import { computed, ref, shallowRef } from 'vue'
import { api, getToken } from '../shared/client'
import type { Kind } from '../shared/kinds'
import type { Item, Verdict } from './types'

// by: another reviewer has it on the screen. find: where Phone.vue finds the 发现 page.
export type Waiting = { id: string; stamp: string; by: string | null }
type Today = Record<Kind, number[]> // verdicts by their grade, 0 first
type Queue = { name: string; items: Waiting[]; today: Today; find: string }

// What waits for a verdict, the longest waiting first, and how many verdicts all reviewers have given today. App.vue asks
// for it every few seconds, the desk whenever something changes there.
export const queue = shallowRef<Queue>()
export const shown = ref<string>() // the post on the screen of the desk. The server tells it to the other reviewers.
let seq = 0
let latest = Promise.resolve()
async function read(n: number) {
  const token = getToken()
  // Out of sight, nobody is looking at what is shown. A page that has nothing to say does not send an empty answer: that
  // would wipe what the desk in another tab has said.
  const at = document.hidden ? '' : [shown.value, held.value?.item.id].filter(Boolean).join()
  const answer = await api<Queue>('GET', at ? `/queue?at=${at}` : '/queue').catch(() => undefined) // the next tick asks again
  if (n !== seq) return latest // overtaken: who waits for this one gets the answer that counts
  if (!answer || getToken() !== token) return // logged out meanwhile
  queue.value = answer
  away.value = away.value.filter(g => onWay.has(g))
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
const onWay = new Set<Given>() // the server has not answered yet
const away = shallowRef<Given[]>([]) // those, and the ones it answered since the queue was read: still in there
export function send() {
  const given = takeBack()
  const token = getToken()
  if (!given || !token) return // logged out by the server: the post still waits, for whoever is next
  const { id, stamp } = given.item
  onWay.add(given)
  away.value = [...away.value, given]
  const answered = async (error?: unknown) => {
    onWay.delete(given)
    if (getToken() === token) await refresh()
    if (!error || getToken() !== token) return // the second: logged out
    away.value = away.value.filter(g => g !== given) // still to be judged, also when the queue could not be read
    refused.value = { ...given, error }
  }
  sent = api('PUT', `/queue/${id}`, { stamp, ...given.verdict }, true).then(() => answered(), answered)
}
document.addEventListener('visibilitychange', () => document.hidden && send())

// Judged on this page, which the queue as it was read last does not know.
const given = computed(() => (held.value ? [...away.value, held.value] : away.value))
// The verdicts of today with those: what is gone from the queue on the screen is counted at once.
export const today = computed<Today>(() => {
  const n: Today = structuredClone(queue.value?.today) ?? { resource: [0, 0, 0, 0], plain: [0, 0, 0, 0], paid: [0, 0, 0, 0] }
  for (const { item, verdict } of given.value) n[item.kind][verdict.grade]++
  return n
})
// What is left to judge.
export const waiting = computed(() => (queue.value?.items ?? []).filter(q => !given.value.some(g => g.item.id === q.id)))
