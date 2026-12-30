import { ref, watch } from 'vue'
import { receive, token } from './shell'
import { notify } from './ui'

export type Kol = { id: string; name: string; avatar_url: string | null }
export type Kind = 'resource' | 'plain' | 'paid' // a folder to save, none at all, a folder to buy
export type KolPage = Kol & { bio: string; fans: number; followed: boolean; kinds: Kind[] } // kinds: of the posts that are there
export type Size = { width: number; height: number }
export type Post = {
  id: string // also that of its folder, for the shell
  kol: Kol
  kind: Kind
  // Of its folder: what is in it and how many, the price in yuan of a paid one, and whether this user has it in 网盘:
  // saved, or bought.
  media: 'video' | 'picture' | null
  count: number
  price: number | null
  owned: boolean
  text: string
  media_type: 0 | 1 | 2 // text only, images, one video
  image_urls: string[] // for the whole screen
  image_small_urls: string[] // the same ones, for the list
  video_url: string | null
  video_poster_url: string | null
  // One per image, or the video's: the page reserves the room before anything has loaded.
  media_sizes: Size[]
  folder_name: string
  published_at: string
  pinned: boolean // only the KOL's own page puts these first
  badge: 'top' | 'hang' | null // what the platform says of it. The server sends no 'hang' yet.
}
// Saved, bought or deleted from 网盘 since the lists were loaded. The shell says so.
const changes = ref<Record<string, boolean>>({})
receive('owned', data => (changes.value[String(data.folder_id)] = data.on === true))
export const isOwned = (post: Post) => changes.value[post.id] ?? post.owned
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

// Whom this user follows, in one place: for the row at the top of the feed and for the button of a KOL on every post
// and on the KOL page. null until known, and then no button shows: a wrong 关注 would be tapped.
// has_new: there is a video newer than the newest one this user has seen on the KOL's page. Missing after a tap on 关注.
export const followed = ref<readonly (Kol & { has_new?: boolean })[] | null>(null)
export const follows = (id: string) => !!followed.value?.some(k => k.id === id)
// Every list that loads anew asks too: a failure is made good by the same 重试 or pull, and a KOL's new name
// or face arrives with the posts. Those with something new come first, then the latest followed. This is the only place
// that orders them: a face must not jump away under the finger because its dot has gone.
export async function loadFollowed() {
  if (!token.value) return
  const before = followed.value
  await followsSent()
  const list = await request<{ items: (Kol & { has_new: boolean })[] }>('GET', '/follows').catch(() => null)
  // Not over a change made meanwhile, each of which makes a new array: the answer may be from before it.
  if (list && before === followed.value) followed.value = list.items.sort((a, b) => Number(b.has_new) - Number(a.has_new))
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
// could arrive in the wrong order. A tap meanwhile is sent after it.
const waiting = new Map<string, Promise<void>>()
export const followsSent = () => Promise.all(waiting.values())
export function follow(kol: Kol, on: boolean) {
  const { id } = kol
  const at = followed.value!.findIndex(k => k.id === id)
  mark(kol, on)
  followChanges.value++
  if (!waiting.has(id)) waiting.set(id, sendFollow(kol, on, at).finally(() => waiting.delete(id)))
}
async function sendFollow(kol: Kol, on: boolean, at: number): Promise<void> {
  const sent = await request(on ? 'PUT' : 'DELETE', `/kols/${kol.id}/follow`).then(() => true, () => false)
  if (follows(kol.id) !== on) return sent ? sendFollow(kol, !on, 0) : undefined
  if (sent) return
  mark(kol, !on, at)
  notify(on ? '关注失败，请重试' : '取消关注失败，请重试')
}
