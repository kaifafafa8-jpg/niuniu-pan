import { onUnmounted, type Ref } from 'vue'

// Every call goes to the KOL API on this same origin; the token lives in localStorage until the next
// login elsewhere or a password reset makes the server answer 401.
const TOKEN_KEY = 'kol_token'

export const getToken = () => localStorage.getItem(TOKEN_KEY)
export const setToken = (t: string) => localStorage.setItem(TOKEN_KEY, t)

export function logout() {
  localStorage.removeItem(TOKEN_KEY)
  location.hash = '#/login'
}

export class ApiError extends Error {
  constructor(readonly code: string, readonly field?: string) {
    super(code)
  }
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await fetch(`/api/v1/kol${path}`, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  } catch {
    throw new ApiError('NETWORK')
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    if (res.status === 401 && path !== '/login') logout()
    throw new ApiError(data?.error?.code ?? 'INTERNAL', data?.error?.field)
  }
  return data as T
}

// fetchAll walks every page. A KOL's folders, posts and the videos of one folder are few enough in
// alpha that one full list is simpler than paging UI and lets polling refresh everything at once.
export async function fetchAll<T>(path: string): Promise<T[]> {
  const items: T[] = []
  let cursor: string | null = null
  do {
    const q: string = cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''
    const page: { items: T[]; next_cursor: string | null } = await api('GET', `${path}?limit=50${q}`)
    items.push(...page.items)
    cursor = page.next_cursor
  } while (cursor)
  return items
}

const fieldNames: Record<string, string> = {
  name: '名称', bio: '简介', title: '标题', text: '正文', size_bytes: '文件大小', folder_id: '文件夹', body: '内容',
}

const messages: Record<string, string> = {
  NETWORK: '网络错误，请重试',
  KOL_LOGIN_FAILED: '账号或密码错误',
  UNAUTHENTICATED: '登录已失效，请重新登录',
  RATE_LIMITED: '操作太频繁，请稍后再试（如果一直这样，请退出后重新登录）',
  NOT_FOUND: '内容不存在或已删除',
  FOLDER_HAS_POST: '该文件夹已挂了帖子',
  INVALID_STATE: '当前状态不允许这个操作',
  FORBIDDEN_ORIGIN: '请从正式地址打开后台',
}

export function errorText(e: unknown): string {
  if (!(e instanceof ApiError)) return '出错了，请重试'
  if (e.code === 'INVALID_ARGUMENT') return `${fieldNames[e.field ?? ''] ?? '输入'}不合法`
  return messages[e.code] ?? '服务器错误，请重试'
}

// run performs an action of a page, then reloads the page's data, also after a failure: NOT_FOUND and
// INVALID_STATE mean the list on screen is stale.
export async function run(error: Ref<string>, load: () => Promise<unknown>, action: () => Promise<unknown>) {
  error.value = ''
  try {
    await action()
  } catch (e) {
    error.value = errorText(e)
  }
  await load()
}

// remove deletes a resource; one that is already gone counts as deleted.
export async function remove(path: string) {
  try {
    await api('DELETE', path)
  } catch (e) {
    if (!(e instanceof ApiError && e.code === 'NOT_FOUND')) throw e
  }
}

// poll reloads every 5s while needed() holds (the worker gives the page no signal when it finishes),
// never starting a load while the previous one runs: on a slow link they would pile up and, as only
// the newest response is applied, none would ever land.
export function poll(load: () => Promise<void>, needed: () => boolean) {
  let busy = false
  const timer = setInterval(async () => {
    if (busy || !needed()) return
    busy = true
    await load()
    busy = false
  }, 5000)
  onUnmounted(() => clearInterval(timer))
}

// loader builds a page's load function. Loads may overlap (a poll tick and an action), and their
// responses may arrive out of order, so only the newest one is applied.
export function loader<T>(fetch: () => Promise<T>, apply: (v: T) => void, error: Ref<string>): () => Promise<void> {
  let seq = 0
  return async () => {
    const n = ++seq
    try {
      const v = await fetch()
      if (n === seq) apply(v)
    } catch (e) {
      if (n === seq) error.value = errorText(e)
    }
  }
}

export type Upload = { url: string; token: string; max_bytes: number; expires_at: string }

export type Me = {
  id: string; account: string; name: string; bio: string; avatar_url: string | null; fans_base: number; fans: number
}

export type Folder = { id: string; name: string; post_id: string | null; created_at: string }

export type KolVideo = {
  id: string; title: string; duration_sec: number | null; status: number; size_bytes: number; created_at: string
}

export type KolPost = {
  id: string; text: string; media_type: number; image_urls: string[]; video_url: string | null
  folder: { id: string; name: string }; published_at: string | null; status: number
}
