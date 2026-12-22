import { createCipheriv } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { test as base, expect, type BrowserContext, type Page, type Route } from '@playwright/test'
import { clipDir, segmentCount } from './clip'

export type Video = { id: string; title: string; duration_sec: number; cover_url: string | null }
export type Folder = { id: string; name: string; videos: Video[] }

let lastId = 0
export const video = (title: string, more: Partial<Video> = {}): Video =>
  ({ id: String(++lastId), title, duration_sec: 720, cover_url: null, ...more })
export const folder = (name: string, ...videos: Video[]): Folder => ({ id: String(++lastId), name, videos })

const key = Buffer.from('an AES-128 key !')
const me = { discover_token: '1.signature' }
const cdnHeaders = { 'Access-Control-Allow-Origin': '*' }

// The drive API of docs/contract.md for one user, in memory. A test arranges the fields and reads calls.
export class Api {
  folders: Folder[] = [] // newest save first, as GET /saves returns them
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
  hold: (call: string) => Promise<unknown> | undefined = () => undefined

  async start(context: BrowserContext) {
    await context.route('**/api/v1/**', r => this.api(r))
    await context.route('https://cdn.test/**', r => this.segment(r))
    await context.route('https://static.test/**', r =>
      r.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="960" height="540"/>' }))
    // Stands for web/discover: the least the shell needs from it.
    await context.route('https://discover.test/', r =>
      r.fulfill({ contentType: 'text/html', body: `<meta charset="utf-8"><h1>发现</h1><script>parent.postMessage({ type: 'ready' }, 'http://localhost:4173')</script>` }))
  }

  private login() {
    return { session_token: (this.session = `session-${++lastId}`), me }
  }

  private api(r: Route) {
    const url = new URL(r.request().url())
    const path = url.pathname.replace('/api/v1', '')
    const call = `${r.request().method()} ${path}`
    const ok = async (body: unknown, status = 200) => {
      await this.hold(call)
      return r.fulfill({ status, json: body })
    }
    const err = (status: number, code: string) => ok({ error: { code, message: '' } }, status)
    this.calls.push(call)
    const failure = this.fail(call)
    if (failure === 'offline') return r.abort('internetdisconnected')
    if (failure) return err(...failure)

    if (call === 'POST /users') {
      this.usersCreated++
      return ok({ recovery_code: (this.recovery = `RECOVERY-${++lastId}`), ...this.login() }, 201)
    }
    if (call === 'POST /sessions')
      return r.request().postDataJSON().recovery_code === this.recovery ? ok(this.login()) : err(401, 'UNAUTHENTICATED')
    // The player fetches these two by signature, without the token.
    const media = path.match(/^\/hls\/(\d+)\.(m3u8|key)$/)
    if (media) return r.fulfill({ body: media[2] === 'key' ? key : this.playlist(url.origin, media[1]) })
    if (r.request().headers().authorization !== `Bearer ${this.session}`) return err(401, 'UNAUTHENTICATED')

    const page = <T>(all: T[]) => {
      const from = Number(url.searchParams.get('cursor') ?? 0), to = from + Number(url.searchParams.get('limit') ?? 20)
      return ok({ items: all.slice(from, to), next_cursor: to < all.length ? String(to) : null })
    }
    const [, resource, id, sub] = path.split('/')
    const f = this.folders.find(f => f.id === id)
    if (call === 'GET /me') return ok(me)
    if (call === 'GET /saves')
      return page(this.folders.map(f => ({ folder_id: f.id, name: f.name, video_count: f.videos.length })))
    if (resource === 'saves' && sub === 'videos') return f ? page(f.videos) : err(404, 'NOT_FOUND')
    if (call === `DELETE /saves/${id}`) {
      this.folders = this.folders.filter(g => g !== f)
      return r.fulfill({ status: 204 })
    }
    if (resource === 'videos' && sub === 'play') {
      if (!this.folders.some(f => f.videos.some(v => v.id === id))) return err(404, 'NOT_FOUND')
      if (!this.member) return err(403, 'MEMBER_REQUIRED')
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
    await this.hold('segment')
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

export const tab = (page: Page, name: string) => page.locator('.tabbar').getByText(name).click()
export async function openDrive(page: Page) {
  await page.goto('/')
  await tab(page, '网盘')
}
export async function openFolder(page: Page, name: string) {
  await openDrive(page)
  await page.locator('.rows').getByText(name, { exact: true }).click()
}
export async function openPlayer(page: Page, f: Folder, title = f.videos[0].title) {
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

// A promise to give to hold, and the function that lets it go.
export function gate(): [Promise<void>, () => void] {
  let open = () => {}
  return [new Promise(r => (open = r)), () => open()]
}

export async function sortBy(page: Page, within: string, order: string) {
  await page.locator(within).getByRole('button', { name: /^排序/ }).click()
  await page.locator('.menu').getByText(order).click()
}
