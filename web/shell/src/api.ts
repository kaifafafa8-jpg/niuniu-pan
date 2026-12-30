import { ref, shallowRef, watch, type Ref } from 'vue'

// The shell keeps nine things in localStorage on the drive domain: the recovery code, the session token, the four sort
// choices, the order being paid, and the domain list with the key it is signed with (connect.ts). The recovery code is
// the account itself, so this page must never render HTML that a KOL wrote (CI checks).
export const RECOVERY = 'recovery_code'
export const TOKEN = 'session_token'
const ORDER = 'order'

export class ApiError extends Error {
  constructor(readonly code: string, readonly status: number) {
    super(code)
  }
}

async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = {}
  const token = localStorage.getItem(TOKEN)
  if (token) headers.Authorization = `Bearer ${token}`
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  let res: Response, data
  try {
    res = await fetch(`/api/v1${path}`, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal })
    if (res.status === 204) return undefined as T
    data = await res.json().catch(e => { if (res.ok) throw e }) // broken off, or dropped, half way
  } catch {
    throw new ApiError('NETWORK', 0)
  }
  if (!res.ok) throw new ApiError(data?.error?.code ?? 'INTERNAL', res.status)
  return data as T
}

// The app is rendered only in state "ready"; every other state is one full-screen message.
// kicked: the token was replaced by a login elsewhere. reset: the recovery code no longer works either
// (an admin reset it). busy: rate limited. network: the domain answers, but not this request, or with a 5xx.
export type State = 'boot' | 'ready' | 'network' | 'busy' | 'kicked' | 'reset' | 'banned'
export const state = ref<State>('boot')

export function screenFor(e: unknown, on401: State): State {
  if (!(e instanceof ApiError)) return 'network'
  if (e.code === 'USER_BANNED') return 'banned'
  if (e.status === 401) return on401
  if (e.code === 'RATE_LIMITED') return 'busy'
  return 'network'
}

// Who this is, as the server last said; set whenever state is "ready". discover_token is what the 发现 page
// gets: good only for follows. That page never sees the session token.
export type Me = { id: string; is_member: boolean; member_days_left: number; discover_token: string }
export const me = ref<Me>()
export async function refreshMe() {
  const token = localStorage.getItem(TOKEN)
  const answer = await call<Me>('GET', '/me')
  if (token === localStorage.getItem(TOKEN)) me.value = answer // or it is about the account before a switch
}

type Login = { session_token: string; me: Me }
function enter(r: Login) {
  localStorage.setItem(TOKEN, r.session_token)
  me.value = r.me
  state.value = 'ready'
}

// The first request of the app. It creates an account only when this device has no recovery code. With one, any failure
// keeps it: creating a new user then would silently drop the old account and its membership (contract M1).
export async function firstRequest(signal: AbortSignal) {
  if (!localStorage.getItem(RECOVERY)) {
    const r = await request<Login & { recovery_code: string }>('POST', '/users', undefined, signal)
    localStorage.setItem(RECOVERY, r.recovery_code)
    enter(r)
  } else if (localStorage.getItem(TOKEN)) {
    me.value = await request<Me>('GET', '/me', undefined, signal)
    state.value = 'ready'
  } else await logIn(signal)
}

export async function logIn(signal: AbortSignal) {
  enter(await request<Login>('POST', '/sessions', { recovery_code: localStorage.getItem(RECOVERY) }, signal))
}

// People type I, L and O for the digits they look like, and the server reads them so too.
export const plainCode = (code: string) => code.toUpperCase().replace(/[\s-]/g, '').replace(/[IL]/g, '1').replace(/O/g, '0')
export const isCode = (plain: string) => /^[0-9A-HJKMNP-TV-Z]{16}$/.test(plain)
export const shownCode = (plain: string) => plain.replace(/.{4}(?=.)/g, '$&-')
export const ownCode = () => plainCode(localStorage.getItem(RECOVERY) ?? '')

// Into another account. This device forgets the one it had, but only once the server knows the new one, and
// only if the user is still waiting for it. Not through call: a wrong code is a 401 too, and says nothing
// about the account in use.
export async function switchTo(code: string, given: () => boolean) {
  const r = await request<Login>('POST', '/sessions', { recovery_code: code })
  if (given()) return
  localStorage.setItem(RECOVERY, code)
  order.value = result.value = null
  enter(r)
}

// What the user is paying for and the server has not answered yet. It is kept on the device: a phone often
// kills this app while the user pays in another. all: 重新支付 adds one, and the money for the one before may
// still come in. left: the user has closed the purchase sheet.
// One is for a membership of so many months, or for a resource. to: the video that led to the membership, with what its
// folder page needs.
export type Resource = { fid: string; name: string; price: number; kol: { id: string; name: string } }
type One = { id: string; months?: number; resource?: Resource; to?: { fid: string; vid: string; name: string; seen: string } }
export type Order = { all: One[]; left?: boolean }
export const order = shallowRef<Order | null>(JSON.parse(localStorage.getItem(ORDER) ?? 'null'))
watch(order, o => (o ? localStorage.setItem(ORDER, JSON.stringify(o)) : localStorage.removeItem(ORDER)), { flush: 'sync' })

// The answer the user has not seen yet; the purchase sheet shows it. mismatch: money that does not match the order opens
// nothing. refund: nor does that for a resource that was taken down meanwhile, or was there already. An order that ran out
// has no answer here: it is only gone.
const answers = ['paid', 'refund', 'mismatch'] as const // one at a time, the good news first
export const result = shallowRef<{ status: (typeof answers)[number]; order: One } | null>(null)

// Asks the server, which asks the payment company if it does not know yet. Only its answer ends the waiting;
// a failed request never does.
export async function ask() {
  const mine = order.value
  if (!mine) return
  const all = await Promise.all(mine.all.map(async order =>
    ({ order, ...(await call<{ status: 'pending' | 'closed' | (typeof answers)[number] }>('GET', `/orders/${order.id}`)) })))
  // The others have their turn after that.
  const [done] = answers.flatMap(status => all.filter(o => o.status === status)).map(o => ({ order: o.order, status: o.status as (typeof answers)[number] }))
  const member = done?.status === 'paid' && !!done.order.months
  if (member) await refreshMe()
  if (order.value !== mine) return // another order has joined, or another account
  const rest = all.filter(o => o.order !== done?.order && o.status !== 'closed').map(o => o.order)
  if (rest.length === all.length) return
  // Back to the video once: after the good news for the first membership there is no more need to.
  order.value = rest.length ? { ...mine, all: member ? rest.map(({ to, ...o }) => o) : rest } : null
  if (done) result.value = done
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
