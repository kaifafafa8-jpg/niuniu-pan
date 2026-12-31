import { createCipheriv } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { test as base, expect, type BrowserContext, type Page, type Request, type Route } from '@playwright/test'
import { picture as stand, stored } from '../../e2e-picture'
import { clipDir, segmentCount } from './clip'
import { signed, vector } from './list'

export type Video = { id: string; title: string; duration_sec: number; cover_url: string | null; ready_at: string }
export type Picture = { id: string; url: string; width: number; height: number; ready_at: string }
export type Kol = { id: string; name: string; avatar_url: string | null; bio: string; fans: number }
// price: of a paid post. down: taken down.
export type Folder = {
  id: string; name: string; videos: (Video | Picture)[]; pinned: boolean; seen_at: string; cover_url: string | null; kol: Kol; price: number | null; down: boolean
}

// Users can watch a video since READY, a new one since FRESH. The server writes as many digits after the seconds as it
// needs: FRESH is the later one, but as text it comes before READY.
const READY = '2026-01-01T00:00:00Z', FRESH = '2026-01-01T00:00:00.250001Z'

let lastId = 0
export const video = (title: string, more: Partial<Video> = {}): Video =>
  ({ id: String(++lastId), title, duration_sec: 720, cover_url: null, ready_at: READY, ...more })
export const newVideo = (title: string) => video(title, { ready_at: FRESH })
export const picture = (width: number, height: number): Picture => ({ id: String(++lastId), url: stand(`picture-${lastId}`, width, height), width, height, ready_at: READY })
export const kol = (name: string, more: Partial<Kol> = {}): Kol => ({ id: String(++lastId), name, avatar_url: null, bio: '', fans: 0, ...more })
const cook = kol('山野厨房')
export const folder = (name: string, ...videos: Video[]): Folder =>
  ({ id: String(++lastId), name, videos, pinned: false, seen_at: READY, cover_url: null, kol: cook, price: null, down: false })
export const paid = (kol: Kol, name: string, ...videos: (Video | Picture)[]): Folder => ({ ...folder(name), videos, kol, price: 50 })
// What the server keeps in seen_at when the user has seen the folder: the time of its newest video, not that of the visit.
const newest = (f: Folder) => f.videos.map(v => v.ready_at).sort((a, b) => Date.parse(b) - Date.parse(a))[0] ?? '1970-01-01T00:00:00Z'
const updated = (f: Folder) => Date.parse(newest(f)) > Date.parse(f.seen_at)

const key = Buffer.from('an AES-128 key !')
const plain = (code: string) => code.toUpperCase().replace(/[\s-]/g, '')
const cdnHeaders = { 'Access-Control-Allow-Origin': '*' }

// Two drive domains with one API service behind them, as during a switch. The built page is served on both.
export const OLD = 'http://localhost:4173', NEW = 'https://drive-b.test'
export const BACKUPS = ['https://backup.test/list', 'https://bucket.test/list']

// The drive API of docs/contract.md for one user, in memory. A test arranges the fields and reads calls.
export class Api {
  // The domain list everybody is given, except where lists says something else for one address.
  list = signed({ v: 1, drive: OLD, backups: BACKUPS, mail: 'help@example.com' })
  lists: Record<string, string> = {}
  key = vector.key
  find = 'https://discover.test'
  // Domains that cannot be reached, by origin: the connection is refused at once, or there is never an answer.
  blocked: Record<string, 'refused' | 'silent'> = {}
  // Every GET /domains and /list, on any domain. calls has only the rest.
  asked: Request[] = []
  user = { id: '1' }
  // Another account; logging in to it makes it the user, with a drive of its own.
  other = { id: '32', recovery: 'H6ZV-0QJ8-M3SA-7YEG', banned: false }
  folders: Folder[] = [] // newest save first, as GET /saves returns them
  bought: Folder[] = [] // the latest first, as GET /purchases returns them
  pins = new Set<string>() // the KOLs that are pinned there
  published: Folder[] = [] // what a post offers, saved or bought or not
  orders: {
    id: string; method: string; status: 'pending' | 'paid' | 'closed' | 'mismatch' | 'refund'
    months?: number; from?: string | null; folder_id?: string; price?: number
  }[] = []
  member = true
  usersCreated = 0
  recovery = ''
  session = ''
  calls: string[] = []
  // Answers a call in place of the server: an error, or no connection.
  fail: (call: string) => [status: number, code: string] | 'offline' | undefined = () => undefined
  cdnDown = false
  segments = 0 // asked from the CDN so far
  // Holds an answer back, already made up, until the promise settles.
  hold: (call: string, origin: string) => Promise<unknown> | undefined = () => undefined

  // As "admin domain set --drive" does it: a newer list, everywhere at once.
  move(drive: string, v = 2) {
    this.list = signed({ v, drive, backups: BACKUPS, mail: 'help@example.com' })
  }
  urls = () => this.asked.map(r => r.url().replace('/api/v1/domains', ''))

  async start(context: BrowserContext) {
    await context.route(`${NEW}/**`, async r => {
      const { pathname } = new URL(r.request().url())
      await this.hold(`GET ${pathname}`, NEW)
      return r.fulfill({ response: await r.fetch({ url: OLD + pathname }) })
    })
    await context.route('**/api/v1/**', r => this.api(r))
    for (const url of BACKUPS) await context.route(url, r => this.domains(r))
    await context.route('https://cdn.test/**', r => this.segment(r))
    await context.route('https://static.test/**', r => r.fulfill(stored(new URL(r.request().url()).pathname)))
    // The payment app opens over the shell, and the shell's page stays.
    await context.route('https://pay.test/**', r => r.fulfill({ status: 204 }))
    // Stands for web/discover, on its two domains: it says ready and keeps what it hears.
    await context.route(/^https:\/\/discover(-b)?\.test\/$/, r => r.fulfill({ contentType: 'text/html', body: `<meta charset="utf-8"><h1>发现</h1><script>
      heard = []
      addEventListener('message', e => heard.push(e.data))
      parent.postMessage({ type: 'ready' }, location.ancestorOrigins[0])
    </script>` }))
  }

  private async domains(r: Route) {
    const { origin, pathname } = new URL(r.request().url())
    this.asked.push(r.request())
    if (this.blocked[origin] === 'refused') return r.abort('connectionreset')
    if (this.blocked[origin] === 'silent') return
    await this.hold('GET /domains', origin)
    const failure = this.fail('GET /domains')
    if (failure === 'offline') return r.abort('internetdisconnected')
    const headers = { 'Access-Control-Allow-Origin': '*', 'Cache-Control': 'no-store' }
    if (failure) return r.fulfill({ status: failure[0], headers, json: { error: { code: failure[1], message: '' } } })
    const list = this.lists[origin] ?? this.list
    return r.fulfill(pathname === '/list' ? { headers, contentType: 'text/plain', body: list } : { headers, json: { list, key: this.key, find: this.find } })
  }

  private get me() {
    return { ...this.user, is_member: this.member, member_days_left: this.member ? 30 : 0, discover_token: `${this.user.id}.signature` }
  }

  // The money for an order is in: the server adds its days, or puts the folder into 网盘.
  pay(order = this.orders.at(-1)!) {
    order.status = 'paid'
    if (!order.folder_id) return void (this.member = true)
    const f = this.published.find(f => f.id === order.folder_id)!
    this.bought.unshift(Object.assign(f, { seen_at: newest(f) }))
  }

  private login() {
    return { session_token: (this.session = `session-${++lastId}`), me: this.me }
  }

  private api(r: Route) {
    const url = new URL(r.request().url())
    const path = url.pathname.replace('/api/v1', '')
    const call = `${r.request().method()} ${path}`
    if (call === 'GET /domains') return this.domains(r)
    const ok = async (body: unknown, status = 200) => {
      await this.hold(call, url.origin)
      return r.fulfill({ status, json: body })
    }
    const empty = async () => {
      await this.hold(call, url.origin)
      return r.fulfill({ status: 204 })
    }
    const err = (status: number, code: string) => ok({ error: { code, message: '' } }, status)
    this.calls.push(call)
    if (this.blocked[url.origin] === 'refused') return r.abort('connectionreset')
    if (this.blocked[url.origin] === 'silent') return
    const failure = this.fail(call)
    if (failure === 'offline') return r.abort('internetdisconnected')
    if (failure) return err(...failure)

    if (call === 'POST /users') {
      this.usersCreated++
      return ok({ recovery_code: (this.recovery = `7K3Q-M9XD-2HTW-${1000 + ++lastId}`), ...this.login() }, 201)
    }
    if (call === 'POST /sessions') {
      const code = plain(r.request().postDataJSON().recovery_code)
      if (code === plain(this.other.recovery)) {
        if (this.other.banned) return err(403, 'USER_BANNED')
        const { recovery, banned, ...user } = this.other
        this.other = { ...this.user, recovery: this.recovery, banned }
        this.user = user
        this.recovery = recovery
        this.folders = []
        this.bought = []
      }
      return code === plain(this.recovery) ? ok(this.login()) : err(401, 'UNAUTHENTICATED')
    }
    // The player fetches these two by signature, without the token.
    const media = path.match(/^\/hls\/(\d+)\.(m3u8|key)$/)
    if (media) return r.fulfill({ body: media[2] === 'key' ? key : this.playlist(url.origin, media[1]) })
    if (r.request().headers().authorization !== `Bearer ${this.session}`) return err(401, 'UNAUTHENTICATED')

    const page = <T>(all: T[]) => {
      const from = Number(url.searchParams.get('cursor') ?? 0), to = from + Number(url.searchParams.get('limit') ?? 20)
      return ok({ items: all.slice(from, to), next_cursor: to < all.length ? String(to) : null })
    }
    const [, resource, id, sub] = path.split('/')
    const f = (resource === 'purchases' ? this.bought : this.folders).find(f => f.id === id)
    if (call === 'GET /me') return ok(this.me)
    if (call === 'POST /orders') {
      const body = r.request().postDataJSON()
      // A second try at the same resource is the same order, at the price of then.
      const open = this.orders.find(o => body.folder_id && o.folder_id === body.folder_id && o.status === 'pending')
      if (body.folder_id) {
        const offered = this.published.find(f => f.id === body.folder_id && f.price)
        if (!offered) return err(404, 'NOT_FOUND')
        if (this.bought.includes(offered)) return err(409, 'INVALID_STATE')
        if (!offered.videos.length) return err(409, 'FOLDER_EMPTY')
        if (body.price !== (open?.price ?? offered.price)) return err(409, 'PRICE_CHANGED')
      }
      const order = open ?? { id: String(++lastId), ...body, status: 'pending' }
      if (!open) this.orders.push(order)
      return ok({ id: order.id, pay_url: `https://pay.test/${order.id}` }, 201)
    }
    if (resource === 'orders') return ok({ status: this.orders.find(o => o.id === id)!.status })
    if (call === 'GET /saves')
      return page(this.folders.map(f => ({
        folder_id: f.id, name: f.name, cover_url: f.cover_url, video_count: f.videos.length, pinned: f.pinned,
        has_update: updated(f), seen_at: f.seen_at,
      })))
    if (call === 'GET /purchases')
      return page(this.bought.map(f => ({
        folder_id: f.id, name: f.name, media: f.videos.some(v => 'url' in v) ? 'picture' : 'video', pinned: f.pinned, seen_at: f.seen_at, down: f.down,
        cover_url: f.down ? null : f.cover_url, count: f.down ? 0 : f.videos.length, has_update: !f.down && updated(f),
        kol: { ...f.kol, pinned: this.pins.has(f.kol.id) },
      })))
    if (resource === 'purchases' && id === 'kols') {
      this.pins[r.request().method() === 'PUT' ? 'add' : 'delete'](sub)
      return empty()
    }
    if (call === 'POST /saves') {
      const offered = this.published.find(f => f.id === r.request().postDataJSON().folder_id && !f.price)
      if (!offered) return err(404, 'NOT_FOUND')
      if (!this.folders.includes(offered)) offered.seen_at = newest(offered)
      this.folders = [offered, ...this.folders.filter(f => f !== offered)]
      return empty()
    }
    if (resource === 'folders') {
      const offered = [...this.published, ...this.folders, ...this.bought].find(f => f.id === id && !f.down)
      if (!offered) return err(404, 'NOT_FOUND')
      const { name, kol, price, videos } = offered, open = this.orders.find(o => o.folder_id === id && o.status === 'pending')
      return ok({ kol, name, count: videos.length, videos: price ? [] : videos.slice(0, 20), price: open?.price ?? price, bought: this.bought.includes(offered) })
    }
    const held = resource === 'saves' || resource === 'purchases'
    if (held && (!f || (f.down && sub === 'videos'))) return err(404, 'NOT_FOUND')
    if (held && sub === 'videos') {
      if (!url.searchParams.has('cursor') && updated(f!)) f!.seen_at = newest(f!)
      return page(f!.videos)
    }
    if (held && sub === 'pin') {
      f!.pinned = r.request().method() === 'PUT'
      return empty()
    }
    if (call === `DELETE /saves/${id}`) {
      this.folders = this.folders.filter(g => g !== f)
      return empty()
    }
    if (resource === 'videos' && sub === 'play') {
      const of = [...this.folders, ...this.bought].find(f => f.videos.some(v => v.id === id))
      if (!of || of.down) return err(404, 'NOT_FOUND')
      if (!of.price && !this.member) return err(403, 'MEMBER_REQUIRED')
      return ok({ url: `${url.origin}/api/v1/hls/${id}.m3u8?uid=1&sid=0&exp=0&sig=0`, expires_at: '2030-01-01T00:00:00Z' })
    }
    throw new Error(`${call} is not in the contract`)
  }

  private playlist(origin: string, id: string) {
    const segments = Array.from({ length: segmentCount }, (_, n) => `#EXTINF:10.0,\nhttps://cdn.test/videos/${id}/${n}.ts?sign=0`)
    return ['#EXTM3U', '#EXT-X-VERSION:3', '#EXT-X-TARGETDURATION:10', '#EXT-X-MEDIA-SEQUENCE:0', '#EXT-X-PLAYLIST-TYPE:VOD',
      `#EXT-X-KEY:METHOD=AES-128,URI="${origin}/api/v1/hls/${id}.key?uid=1&sid=0&exp=0&sig=0"`, ...segments, '#EXT-X-ENDLIST'].join('\n')
  }

  // Encrypted as the contract says: AES-128-CBC, the IV is the segment's number.
  private async segment(r: Route) {
    this.segments++
    await this.hold('segment', 'https://cdn.test')
    if (this.cdnDown) return r.fulfill({ status: 403, headers: cdnHeaders })
    const n = Number(new URL(r.request().url()).pathname.match(/(\d+)\.ts$/)![1])
    const iv = Buffer.alloc(16)
    iv.writeUInt32BE(n, 12)
    const cipher = createCipheriv('aes-128-cbc', key, iv)
    return r.fulfill({ headers: cdnHeaders, body: Buffer.concat([cipher.update(readFileSync(`${clipDir}${n}.ts`)), cipher.final()]) })
  }
}

// Every test also fails on an uncaught error and on anything the page's CSP refuses.
export const test = base.extend<{ api: Api }>({
  api: async ({ context }, use) => {
    const api = new Api()
    const problems: string[] = []
    context.on('weberror', e => problems.push(e.error().message))
    context.on('console', m => m.text().includes('Content Security Policy') && problems.push(m.text()))
    await api.start(context)
    await use(api)
    expect(problems).toEqual([])
  },
})
export { expect }

// What the 发现 page says to the shell, and what it has heard from it.
const discover = (page: Page) => page.frames().find(f => f.url().startsWith('https://discover'))!
export const say = (page: Page, message: object) => discover(page).evaluate(m => parent.postMessage(m, location.ancestorOrigins[0]), message)
export const heard = async (page: Page) => discover(page).evaluate(() => (window as any).heard as { type: string }[])
export async function openDiscover(page: Page) {
  await page.goto('/')
  await expect.poll(() => discover(page) && heard(page)).toEqual([{ type: 'auth', discover_token: '1.signature' }])
}
export async function openSheet(page: Page, f: Folder) {
  await openDiscover(page)
  await say(page, { type: 'save', folder_id: f.id })
  await expect(page.locator('.sheet h2')).toBeVisible()
}

// Back from the payment app: the shell asks about its orders at once, not at its next turn 3 seconds later.
export const comeBack = (page: Page) => page.evaluate(() => void document.dispatchEvent(new Event('visibilitychange')))

export const tab = (page: Page, name: string) => page.locator('.tabbar').getByText(name).click()
export async function openDrive(page: Page) {
  await page.goto('/')
  await tab(page, '网盘')
}
export async function openFolder(page: Page, name: string) {
  await openDrive(page)
  await page.locator('.albums').getByText(name, { exact: true }).click()
}
export async function openPlayer(page: Page, f: Folder, title = (f.videos[0] as Video).title) {
  await openFolder(page, f.name)
  await page.locator('.cards').getByText(title, { exact: true }).click()
  await playing(page)
}

export const time = (page: Page) => page.locator('video').evaluate((v: HTMLVideoElement) => v.currentTime)
// The picture is really moving, not only asked to.
export async function playing(page: Page) {
  const from = await time(page)
  await expect.poll(() => time(page)).toBeGreaterThan(from + 0.2)
}

// What a player does when it gives up: the error event, and the reason in the element.
export const broken = (page: Page) => page.locator('video').evaluate((v: HTMLVideoElement) => {
  Object.defineProperty(v, 'error', { value: {}, configurable: true })
  v.dispatchEvent(new Event('error'))
  delete (v as { error?: unknown }).error
})

// A promise to give to hold, and the function that lets it go.
export function gate(): [Promise<void>, () => void] {
  let open = () => {}
  return [new Promise(r => (open = r)), () => open()]
}

export async function sortBy(page: Page, within: string, order: string) {
  await page.locator(within).getByRole('button', { name: /^排序/ }).click()
  await page.locator('.menu').getByText(order).click()
}
