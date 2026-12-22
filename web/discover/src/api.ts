import { ref, watch } from 'vue'
import { token } from './shell'
import { notify } from './ui'

export type Kol = { id: string; name: string; avatar_url: string | null }
export type KolPage = Kol & { bio: string; fans: number; followed: boolean }
export type Size = { width: number; height: number }
export type Post = {
  id: string
  kol: Kol
  text: string
  media_type: 0 | 1 | 2 // text only, images, one video
  image_urls: string[]
  video_url: string | null
  video_poster_url: string | null
  // One per image, or the video's: the page reserves the room before anything has loaded.
  media_sizes: Size[]
  folder: { id: string; name: string }
  published_at: string
}
export type Page<T> = { items: T[]; next_cursor: string | null }

export async function request<T>(method: string, path: string): Promise<T> {
  // A connection that hangs would leave a spinner without 重试, and a 关注 button that does nothing.
  const stop = new AbortController()
  const timer = setTimeout(() => stop.abort(), 10000)
  try {
    const res = await fetch(`/api/v1${path}`, { method, signal: stop.signal, headers: token.value ? { Authorization: `Bearer ${token.value}` } : {} })
    if (!res.ok) throw new Error(`${method} ${path}: ${res.status}`)
    return res.status === 204 ? (undefined as T) : await res.json()
  } finally {
    clearTimeout(timer)
  }
}

// Whom this user follows, in one place: the same KOL has a button on every post and on the KOL page.
// null until known, and then no button shows: a wrong 关注 would be tapped.
export const followed = ref<ReadonlySet<string> | null>(null)
// Every list that loads anew asks too, so a failure is made good by the same 重试 or pull.
export async function loadFollowed() {
  if (!token.value || followed.value) return
  const { kol_ids } = await request<{ kol_ids: string[] }>('GET', '/follows').catch(() => ({ kol_ids: null }))
  if (kol_ids && !followed.value) followed.value = new Set(kol_ids)
}
watch(token, loadFollowed)

// Counts the changes made here, so the 关注 feed knows it is out of date.
export const followChanges = ref(0)

function mark(id: string, on: boolean) {
  const next = new Set(followed.value)
  if (on) next.add(id)
  else next.delete(id)
  followed.value = next
}

// The button answers at once and goes back if the server refuses. One request at a time for a KOL: two
// could arrive in the wrong order.
const waiting = new Map<string, Promise<unknown>>()
export const followsSent = () => Promise.all(waiting.values())
export function follow(id: string, on: boolean) {
  if (waiting.has(id)) return
  mark(id, on)
  followChanges.value++
  waiting.set(id, request(on ? 'PUT' : 'DELETE', `/kols/${id}/follow`)
    .catch(() => {
      mark(id, !on)
      notify(on ? '关注失败，请重试' : '取消关注失败，请重试')
    })
    .finally(() => waiting.delete(id)))
}
