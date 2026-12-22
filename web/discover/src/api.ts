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
  const res = await fetch(`/api/v1${path}`, { method, headers: token.value ? { Authorization: `Bearer ${token.value}` } : {} })
  if (!res.ok) throw new Error(`${method} ${path}: ${res.status}`)
  return res.status === 204 ? (undefined as T) : res.json()
}

// Whom this user follows, in one place: the same KOL has a button on every post and on the KOL page.
// null until known, and then no button shows: 关注 would flash before it turns into 已关注. If it cannot be
// read, every button says 关注; following twice does no harm.
export const followed = ref<ReadonlySet<string> | null>(null)
// Counts the changes made here, so the 关注 feed knows it is out of date.
export const followChanges = ref(0)

watch(token, async t => {
  const { kol_ids } = await request<{ kol_ids: string[] }>('GET', '/follows').catch(() => ({ kol_ids: [] }))
  if (t === token.value) followed.value = new Set(kol_ids)
})

function mark(id: string, on: boolean) {
  const next = new Set(followed.value)
  if (on) next.add(id)
  else next.delete(id)
  followed.value = next
}

// The button answers at once and goes back if the server refuses.
export async function follow(id: string, on: boolean) {
  mark(id, on)
  try {
    await request(on ? 'PUT' : 'DELETE', `/kols/${id}/follow`)
    followChanges.value++
  } catch {
    mark(id, !on)
    notify(on ? '关注失败，请重试' : '取消关注失败，请重试')
  }
}
