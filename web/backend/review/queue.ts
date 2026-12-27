import { ref } from 'vue'
import { api } from '../shared/client'

type Queue = { name: string; items: { id: string; version: string }[]; top: number }

export const TOP = 3 // 夯 a day, the reviewers' own rule. A reminder: the fourth one is not refused.

// What waits for a verdict, the longest waiting first, and how many posts got 夯 today from all reviewers. App.vue asks
// for it every few seconds, the desk after every verdict.
export const queue = ref<Queue>()
let seq = 0
let latest = Promise.resolve()
async function read(n: number) {
  const answer = await api<Queue>('GET', '/queue').catch(() => undefined) // the next tick asks again
  if (n !== seq) return latest // overtaken: who waits for this one gets the answer that counts
  if (answer) queue.value = answer
}
export const refresh = () => (latest = read(++seq))
