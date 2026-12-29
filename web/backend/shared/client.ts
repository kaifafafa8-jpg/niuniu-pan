import { onUnmounted, ref, type Ref } from 'vue'

// The three back offices are three pages of one package, each on a subdomain of its own together with its own
// API. main.ts says which one this is. The token lives in localStorage until the next login elsewhere or a reset
// of the account makes the server answer 401.
export type Office = 'kol' | 'review' | 'admin'
let office: Office
export const enter = (name: Office) => void (office = name)

export const getToken = () => localStorage.getItem(`${office}_token`)
export const setToken = (t: string) => localStorage.setItem(`${office}_token`, t)

export function logout() {
  localStorage.removeItem(`${office}_token`)
  location.hash = '#/login'
}

export class ApiError extends Error {
  constructor(readonly code: string, readonly field?: string) {
    super(code)
  }
}

// keepalive: the request survives the page, which may be closing right now.
export async function api<T>(method: string, path: string, body?: unknown, keepalive = false): Promise<T> {
  const headers: Record<string, string> = {}
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await fetch(`/api/v1/${office}${path}`, { method, headers, keepalive, body: body === undefined ? undefined : JSON.stringify(body) })
  } catch {
    throw new ApiError('NETWORK')
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    if (res.status === 401 && !path.startsWith('/login')) logout()
    throw new ApiError(data?.error?.code ?? 'INTERNAL', data?.error?.field)
  }
  return data as T
}

type Page<T> = { items: T[]; next_cursor: string | null }

const pagePath = (path: string, cursor: string | null) =>
  `${path}${path.includes('?') ? '&' : '?'}limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`

// newest makes a function that reads and shows the answer. Reads may overlap (a poll tick and an action) and answer out of
// order: only the one begun last is shown, and whoever waits for an earlier one waits for that. An answer takes back
// the error of the read before it.
export function newest<T>(read: (overtaken: () => boolean) => Promise<T>, show: (answer: T) => void, error: Ref<string>) {
  let seq = 0
  let latest = Promise.resolve()
  let failed = ''
  async function go(n: number): Promise<void> {
    const overtaken = () => n !== seq
    try {
      const answer = await read(overtaken)
      if (overtaken()) return latest
      show(answer)
      if (error.value === failed) error.value = ''
      failed = ''
    } catch (e) {
      if (overtaken()) return latest
      error.value = failed = errorText(e)
    }
  }
  return () => (latest = go(++seq))
}

// pager backs a list shown 100 per page with "加载更多". load re-reads every page already on screen, so polling
// and actions refresh what is seen; again starts over, after a change of what path asks for.
export function pager<T>(path: () => string, items: Ref<T[]>, error: Ref<string>) {
  const more = ref<boolean>() // undefined before the first answer
  let pages = 1
  const load = newest(async overtaken => {
    const out: T[] = []
    let cursor: string | null = null
    for (let i = 0; i < pages; i++) {
      const page: Page<T> = await api('GET', pagePath(path(), cursor))
      out.push(...page.items)
      cursor = page.next_cursor
      if (!cursor || overtaken()) break
    }
    return { out, cursor }
  }, ({ out, cursor }) => {
    items.value = out
    more.value = cursor !== null
  }, error)
  // next shows one more page; all shows every page (new videos are appended at the end of a folder).
  const next = () => (pages++, load())
  const all = () => ((pages = Infinity), load())
  const again = () => ((pages = 1), (error.value = ''), load())
  return { load, more, next, all, again }
}

const fieldNames: Record<string, string> = {
  name: '名字', bio: '简介', title: '标题', text: '正文', size_bytes: '文件大小', folder_name: '文件夹名字', body: '内容',
  fans_base: '冷启动粉丝数', account: '账号', password: '密码（至少 12 个字符，中文不超过 24 个，不能还用临时密码）', to: '地址', reason: '原因',
}

const messages: Record<string, string> = {
  NETWORK: '网络错误，请重试',
  LOGIN_FAILED: '账号或密码错误',
  CODE_WRONG: '验证码不对，请输入 App 里最新的 6 位数字',
  ACCOUNT_DISABLED: '这个账号已停用，请联系管理员',
  ACCOUNT_TAKEN: '这个账号名已经有人用了',
  UNAUTHENTICATED: '登录已失效，请重新登录',
  RATE_LIMITED: '操作太频繁，请稍后再试（如果一直这样，请退出后重新登录）',
  NOT_FOUND: '内容已删除或已更新',
  INVALID_STATE: '当前状态不允许这个操作',
  NOT_REACHABLE: '新地址打不开，没有切换。请先检查它的解析、证书和服务器配置',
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

// Goes with a request that makes something, and with the same request again after no answer came: the server makes only one.
export const newKey = () => crypto.randomUUID().replaceAll('-', '')
// Whatever was asked for may have happened all the same.
export const unanswered = (e: unknown) => e instanceof ApiError && ['NETWORK', 'INTERNAL'].includes(e.code)

export type Upload = { url: string; token: string; max_bytes: number; expires_at: string }
