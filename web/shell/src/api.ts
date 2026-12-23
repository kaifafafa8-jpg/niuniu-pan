import { ref, type Ref } from 'vue'

// The shell keeps three things in localStorage on 域名2: the recovery code, the session token and the
// two sort choices. The recovery code is the account itself, so this page must never render HTML that a
// KOL wrote (CI checks).
const RECOVERY = 'recovery_code'
const TOKEN = 'session_token'

export class ApiError extends Error {
  constructor(readonly code: string, readonly status: number) {
    super(code)
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  const token = localStorage.getItem(TOKEN)
  if (token) headers.Authorization = `Bearer ${token}`
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await fetch(`/api/v1${path}`, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  } catch {
    throw new ApiError('NETWORK', 0)
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(data?.error?.code ?? 'INTERNAL', res.status)
  return data as T
}

// The app is rendered only in state "ready"; every other state is one full-screen message.
// kicked: the token was replaced by a login elsewhere. reset: the recovery code no longer works either
// (an admin reset it). busy: rate limited. network: offline or a 5xx.
export type State = 'boot' | 'ready' | 'network' | 'busy' | 'kicked' | 'reset' | 'banned'
export const state = ref<State>('boot')

function screenFor(e: unknown, on401: State): State {
  if (!(e instanceof ApiError)) return 'network'
  if (e.code === 'USER_BANNED') return 'banned'
  if (e.status === 401) return on401
  if (e.code === 'RATE_LIMITED') return 'busy'
  return 'network'
}

// What the 发现 page gets: good only for follows. It never sees the session token.
export const discoverToken = ref('')
type Me = { discover_token: string }

// boot creates an account only when this device has no recovery code. With one, any failure keeps it:
// creating a new user then would silently drop the old account and its membership (contract M1).
export async function boot() {
  state.value = 'boot'
  try {
    if (localStorage.getItem(RECOVERY)) {
      discoverToken.value = (await request<Me>('GET', '/me')).discover_token
    } else {
      const r = await request<{ recovery_code: string; session_token: string; me: Me }>('POST', '/users')
      localStorage.setItem(RECOVERY, r.recovery_code)
      localStorage.setItem(TOKEN, r.session_token)
      discoverToken.value = r.me.discover_token
    }
    state.value = 'ready'
  } catch (e) {
    state.value = screenFor(e, 'kicked')
  }
}

export async function relogin() {
  const code = localStorage.getItem(RECOVERY)
  if (!code) return void (state.value = 'reset')
  state.value = 'boot'
  try {
    const r = await request<{ session_token: string; me: Me }>('POST', '/sessions', { recovery_code: code })
    localStorage.setItem(TOKEN, r.session_token)
    discoverToken.value = r.me.discover_token
    state.value = 'ready'
  } catch (e) {
    state.value = screenFor(e, 'reset')
  }
}

// call is every request made while the app runs. A 401 or a ban leaves the app for the matching
// full-screen state; the app is rebuilt after a re-login, so every page reloads its data. An answer to
// the token from before the re-login says nothing about the new one, nor may it interrupt the re-login.
export async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const token = localStorage.getItem(TOKEN)
  try {
    return await request<T>(method, path, body)
  } catch (e) {
    const current = state.value === 'ready' && token === localStorage.getItem(TOKEN)
    if (current && e instanceof ApiError && (e.status === 401 || e.code === 'USER_BANNED')) state.value = screenFor(e, 'kicked')
    throw e
  }
}

// ready_at: since when it can be played.
export type Video = { id: string; title: string; duration_sec: number | null; cover_url: string | null; ready_at: string }

export const errorText = (e: unknown, fallback: string) =>
  e instanceof ApiError && e.code === 'RATE_LIMITED' ? '操作太频繁，请稍后再试' : fallback

type Page<T> = { items: T[]; next_cursor: string | null }

// Both lists are read to the end before showing: sorting happens here, so it needs every item.
async function fetchAll<T>(path: string): Promise<T[]> {
  const items: T[] = []
  let cursor: string | null = null
  do {
    const page: Page<T> = await call('GET', `${path}?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`)
    items.push(...page.items)
    cursor = page.next_cursor
  } while (cursor)
  return items
}

// loader reloads a list while the old one stays on screen. Loads can overlap (each visit starts one), so
// only the newest is applied. drop makes it none: what is on its way is out of date.
export function loader<T>(path: string, items: Ref<T[] | null>, error: Ref<string>, onNotFound?: () => void) {
  let seq = 0
  const load = async () => {
    const n = ++seq
    try {
      const all = await fetchAll<T>(path)
      if (n !== seq) return
      items.value = all
      error.value = ''
    } catch (e) {
      if (n !== seq) return
      if (onNotFound && e instanceof ApiError && e.code === 'NOT_FOUND') onNotFound()
      else error.value = errorText(e, '加载失败')
    }
  }
  load.drop = () => { seq++ }
  return load
}
