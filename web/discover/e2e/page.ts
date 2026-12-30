import { readFileSync } from 'node:fs'
import { test as base, expect, type BrowserContext, type FrameLocator, type Page, type Request, type Route } from '@playwright/test'
import { picture, stored } from '../../e2e-picture'
import { film } from './film'

export type Kol = { id: string; name: string; avatar_url: string | null; bio: string; fans: number }
export type Size = { width: number; height: number }
export type Post = {
  id: string; kol: Kol; kind: 'resource' | 'plain' | 'paid'; media: 'video' | 'picture' | null; count: number; price: number | null; owned: boolean
  text: string; media_type: 0 | 1 | 2; image_urls: string[]; image_small_urls: string[]; video_url: string | null; video_poster_url: string | null
  media_sizes: Size[]; folder_name: string; published_at: string; pinned: boolean; badge: string | null
}

let lastId = 0
export const kol = (name: string, more: Partial<Kol> = {}): Kol => ({ id: String(++lastId), name, avatar_url: null, bio: '', fans: 0, ...more })

// The built page answers under a public name: Chrome lets no public page, as the shell is, embed localhost.
export const APP = 'https://discover.test'
const STATIC = 'https://static.test'
const post = (author: Kol, text: string, more: Partial<Post>): Post => ({
  id: String(++lastId), kol: author, kind: 'resource', media: 'video', count: 12, price: null, owned: false, text, media_type: 0, image_urls: [], image_small_urls: [], video_url: null, video_poster_url: null,
  media_sizes: [], folder_name: text, published_at: '2026-01-01T00:00:00Z', pinned: false, badge: null, ...more,
})
export const words = post as (author: Kol, text: string, more?: Partial<Post>) => Post
// The sizes of the large ones.
export const images = (author: Kol, text: string, ...sizes: [number, number][]) => post(author, text, {
  media_type: 1, media_sizes: sizes.map(([width, height]) => ({ width, height })),
  image_urls: sizes.map(([w, h], i) => picture(`${lastId}-${i}-large`, w, h)),
  image_small_urls: sizes.map(([w, h], i) => {
    const scale = Math.min(1, 720 / h)
    return picture(`${lastId}-${i}-small`, Math.round(w * scale), Math.round(h * scale))
  }),
})
export const clip = (author: Kol, text: string) => post(author, text, {
  media_type: 2, media_sizes: [{ width: 360, height: 640 }], video_url: `${STATIC}/${++lastId}/video.mp4`, video_poster_url: picture(`${lastId}-poster`, 360, 640),
})

// The discover API of docs/contract.md for one user, in memory. A test arranges the fields and reads calls.
export class Api {
  posts: Post[] = [] // newest first, as GET /feed returns them
  shelf: Post[] = [] // the paid ones of a KOL in the KOL's own order, as 付费精品 has them
  followed: Kol[] = [] // the latest first, as GET /follows returns them
  fresh = new Set<Kol>() // who has posted since this user was last on their page
  calls: string[] = []
  files: string[] = [] // asked from the static host, by the end of the address
  // Answers a call in place of the server: an error, or no connection.
  fail: (call: string) => number | 'offline' | undefined = () => undefined
  // Holds an answer back, already made up, until the promise settles.
  hold: (call: string) => Promise<unknown> | undefined = () => undefined

  async start(context: BrowserContext, server: string) {
    await context.route(`${APP}/**`, async r => r.fulfill({ response: await r.fetch({ url: r.request().url().replace(APP, server) }) }))
    await context.route(`${APP}/api/v1/**`, r => this.api(r))
    await context.route(`${STATIC}/**`, async r => {
      const pathname = r.request().url().slice(STATIC.length)
      this.files.push(pathname)
      await this.hold(pathname)
      if (pathname.endsWith('.mp4')) {
        // In ranges, like COS: without them a video cannot be wound forward.
        const body = readFileSync(film), from = Number(r.request().headers().range?.match(/\d+/)?.[0] ?? 0)
        return r.fulfill({ status: 206, contentType: 'video/mp4', headers: { 'Accept-Ranges': 'bytes', 'Content-Range': `bytes ${from}-${body.length - 1}/${body.length}` }, body: body.subarray(from) })
      }
      return r.fulfill(stored(pathname))
    })
    // Stands for the shell, on two domains: the frame it gives to this page, and what it hears from it. A test sends the
    // rest. #silent: it does not answer.
    await context.route(/^https:\/\/shell(-b)?\.test\//, r => r.fulfill({ contentType: 'text/html', body: `<meta charset="utf-8"><style>* { margin: 0; border: 0 }</style>
      <script>
        heard = []
        tell = m => document.querySelector('iframe').contentWindow.postMessage(m, '${APP}')
        addEventListener('message', e => {
          heard.push(e.data)
          if (e.data.type === 'ready' && !location.hash) tell({ type: 'auth', discover_token: '1.signature' })
        })
      </script>
      <iframe src="${APP}/" style="position: fixed; width: 100%; height: 100%" sandbox="allow-scripts allow-same-origin" allow="autoplay"></iframe>` }))
  }

  private api(r: Route) {
    const url = new URL(r.request().url())
    const path = url.pathname.replace('/api/v1', '')
    const call = `${r.request().method()} ${path}`
    this.calls.push(call + url.search)
    const answer = async (body: unknown, status = 200) => {
      await this.hold(call)
      return status === 204 ? r.fulfill({ status }) : r.fulfill({ status, json: body })
    }
    const failure = this.fail(call)
    if (failure === 'offline') return r.abort('internetdisconnected')
    if (failure) return answer({ error: { code: 'INTERNAL', message: '' } }, failure)

    const known = r.request().headers().authorization === 'Bearer 1.signature'
    const [, , id, sub] = path.split('/')
    if (call === 'GET /feed') {
      const own = url.searchParams.get('kol_id'), kind = url.searchParams.get('kind'), following = url.searchParams.has('following')
      if (following && !known) return answer({}, 401)
      let all = this.posts.filter(p => (own ? p.kol.id === own : !following || this.followed.includes(p.kol)))
      if (own) all = [...all.filter(p => p.pinned), ...all.filter(p => !p.pinned)]
      if (kind && !own) return answer({}, 400)
      if (kind) all = (kind === 'paid' ? this.shelf : all).filter(p => p.kind === kind && p.kol.id === own)
      const from = Number(url.searchParams.get('cursor') ?? 0)
      return answer({ items: all.slice(from, from + 20).map(p => ({ ...p, owned: known && p.owned })), next_cursor: from + 20 < all.length ? String(from + 20) : null })
    }
    const author = this.posts.map(p => p.kol).find(k => k.id === id)
    if (call === `GET /kols/${id}` && known && author) this.fresh.delete(author)
    const kinds = ['resource', 'plain', 'paid'].filter(kind => this.posts.some(p => p.kol === author && p.kind === kind))
    if (call === `GET /kols/${id}`) return author ? answer({ ...author, kinds, fans: author.fans + Number(this.followed.includes(author)), followed: known && this.followed.includes(author) }) : answer({}, 404)
    if (!known) return answer({}, 401)
    if (call === 'GET /follows') return answer({ items: this.followed.map(k => ({ ...k, has_new: this.fresh.has(k) })) })
    if (sub === 'follow' && author) {
      this.followed = this.followed.filter(k => k !== author)
      if (r.request().method() === 'PUT') this.followed.unshift(author)
      return answer(null, 204)
    }
    throw new Error(`${call} is not in the contract`)
  }
}

// app is this page, inside the frame. Every test also fails on an uncaught error and on anything the CSP refuses.
export const test = base.extend<{ api: Api; app: FrameLocator }>({
  api: async ({ context, baseURL }, use) => {
    const api = new Api()
    const problems: string[] = []
    context.on('weberror', e => problems.push(e.error().message))
    context.on('console', m => m.text().includes('Content Security Policy') && problems.push(m.text()))
    await api.start(context, baseURL!)
    await use(api)
    expect(problems).toEqual([])
  },
  app: async ({ page }, use) => use(page.frameLocator('iframe')),
})
export { expect }

// The list may be asked for before the shell has said who the user is, and is asked for again as soon as it has.
export const mine = (r: Request) => r.url().includes('/feed') && !!r.headers().authorization
export const open = (page: Page) => Promise.all([page.waitForRequest(mine), page.goto('https://shell.test/')])
// The posts of the list in front.
export const posts = (app: FrameLocator) => app.locator('.posts:not(.off) .post')
export const texts = (app: FrameLocator) => posts(app).locator('.words')

export const tell = (page: Page, message: object) => page.evaluate(m => (window as any).tell(m), message)
export const heard = (page: Page) => page.evaluate(() => (window as any).heard as { type: string }[])
// The phone's back key. The frame's history is the shell's.
export const back = (page: Page) => page.evaluate(() => history.back())

// Another page has just opened, and drops clicks for 0.3 s: they may be the second half of a double tap.
export const settled = (page: Page) => page.waitForTimeout(350)

// Call before open. Decrypting takes 0.3 s from here on, so that a picture can be given up meanwhile. Returns a function
// that counts the pictures left in memory that nothing on the page shows.
export async function watchMemory(page: Page, app: FrameLocator) {
  await page.addInitScript(() => {
    const { createObjectURL, revokeObjectURL } = URL, { decrypt } = SubtleCrypto.prototype
    const live = ((window as any).live = new Set<string>())
    URL.createObjectURL = blob => {
      const url = createObjectURL(blob)
      if ((blob as Blob).type === 'image/webp') live.add(url)
      return url
    }
    URL.revokeObjectURL = url => {
      live.delete(url)
      revokeObjectURL(url)
    }
    SubtleCrypto.prototype.decrypt = async function (...args) {
      await new Promise(r => setTimeout(r, 300))
      return decrypt.apply(this, args)
    }
  })
  return () => app.locator('body').evaluate(body =>
    [...(window as any).live as Set<string>].filter(url => !body.querySelector(`[src="${url}"], [poster="${url}"]`)).length)
}

// A promise to give to hold, and the function that lets it go.
export function gate(): [Promise<void>, () => void] {
  let open = () => {}
  return [new Promise(r => (open = r)), () => open()]
}
