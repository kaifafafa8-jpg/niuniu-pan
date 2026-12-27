import { ref } from 'vue'
import { api } from '../shared/client'

type Queue = { name: string; items: { id: string; version: string }[]; done: number; top: number }

// What waits for a verdict, the longest waiting first; how many this reviewer has done today, and how many posts got 夯
// today from all of them. App.vue asks for it every few seconds, the desk after every verdict.
export const queue = ref<Queue>()
let seq = 0
export async function refresh() {
  const n = ++seq
  const answer = await api<Queue>('GET', '/queue').catch(() => undefined) // the next tick asks again
  if (answer && n === seq) queue.value = answer
}
