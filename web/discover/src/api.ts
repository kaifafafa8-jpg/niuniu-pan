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
  pinned: boolean // at most one per KOL, and only their own page puts it first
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

// Whom this user follows, the latest first, in one place: for the row at the top of the feed and for the button
// of a KOL on every post and on the KOL page. null until known, and then no button shows: a wrong 关注 would
// be tapped.
export const followed = ref<readonly Kol[] | null>(null)
export const follows = (id: string) => !!followed.value?.some(k => k.id === id)
// Every list that loads anew asks too: a failure is made good by the same 重试 or pull, and a KOL's new name
// or face arrives with the posts.
export async function loadFollowed() {
  if (!token.value) return
  await followsSent()
  const before = followChanges.value
  const list = await request<{ items: Kol[] }>('GET', '/follows').catch(() => null)
  // Not over a change made meanwhile: the answer may be from before it.
  if (list && before === followChanges.value) followed.value = list.items
}
watch(token, loadFollowed)

// Counts the changes made here, so the 关注 feed knows it is out of date.
export const followChanges = ref(0)

function mark(kol: Kol, on: boolean, at = 0) {
  const rest = followed.value!.filter(k => k.id !== kol.id)
  if (on) rest.splice(at, 0, kol)
  followed.value = rest
}

// The button answers at once and goes back if the server refuses. One request at a time for a KOL: two
// could arrive in the wrong order.
const waiting = new Map<string, Promise<unknown>>()
export const followsSent = () => Promise.all(waiting.values())
export function follow(kol: Kol, on: boolean) {
  const { id } = kol
  if (waiting.has(id)) return
  const at = followed.value!.findIndex(k => k.id === id)
  mark(kol, on)
  followChanges.value++
  waiting.set(id, request(on ? 'PUT' : 'DELETE', `/kols/${id}/follow`)
    .catch(() => {
      mark(kol, !on, at)
      notify(on ? '关注失败，请重试' : '取消关注失败，请重试')
    })
    .finally(() => waiting.delete(id)))
}
