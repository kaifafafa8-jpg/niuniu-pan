import { createServer, type Server } from 'node:http'
import type { AddressInfo } from 'node:net'
import { readdirSync, readFileSync } from 'node:fs'
import type { Page } from '@playwright/test'
import { BACKUPS, expect, folder, OLD, test as base, video } from './shell'
import { signed } from './list'

// 离线网页. A site of its own, with the built page and the headers it has in the other tests, that can be blocked and can
// get a new version. The other tests run without the service worker: it would come between them and the API they play.

const dist = new URL('../node_modules/.e2e/dist/', import.meta.url)
const types: Record<string, string> = { html: 'text/html', js: 'text/javascript', css: 'text/css' }

class Site {
  files: Record<string, string> = {}
  blocked = false // as most often: no answer, and no error either
  policy = ''
  asked: string[] = []
  server: Server = createServer((req, res) => {
    this.asked.push(req.url!)
    if (this.blocked) return
    const body = this.files[req.url!]
    if (body === undefined) return void res.writeHead(404).end()
    res.writeHead(200, { 'Content-Type': types[req.url!.split('.').at(-1)!] ?? 'text/html', 'Content-Security-Policy': this.policy }).end(body)
  })
  get origin() {
    return `http://localhost:${(this.server.address() as AddressInfo).port}`
  }

  async start() {
    this.policy = (await fetch(OLD)).headers.get('content-security-policy')!
    this.deploy('一')
    await new Promise<void>(done => this.server.listen(0, () => done()))
  }
  // Every version has its name in the title and other names for its files, as the hashes give them.
  deploy(version: string, without?: string) {
    const name = (file: string) => file.replace('index-', `index-${{ 一: 'a', 二: 'b' }[version]}`)
    this.files = {
      '/': readFileSync(new URL('index.html', dist), 'utf8').replace('牛牛网盘', version).replaceAll('/index-', name('/index-')),
      '/sw.js': readFileSync(new URL('sw.js', dist), 'utf8'),
    }
    for (const f of readdirSync(new URL('assets/', dist))) if (!f.endsWith(without ?? '?')) this.files[`/assets/${name(f)}`] = readFileSync(new URL(`assets/${f}`, dist), 'utf8')
  }
}

const test = base.extend<{ site: Site }>({
  site: async ({ api }, use) => {
    const site = new Site()
    await site.start()
    api.list = signed({ v: 1, drive: site.origin, backups: BACKUPS, mail: 'help@example.com' })
    await use(site)
    site.server.closeAllConnections()
    site.server.close()
  },
})
test.use({ serviceWorkers: 'allow' })

const running = (page: Page) => expect(page.locator('.tabbar')).toBeVisible()
const kept = (page: Page) => page.evaluate(async () => (await (await caches.open('shell')).keys()).map(r => new URL(r.url).pathname).sort())
const assets = (site: Site) => Object.keys(site.files).filter(f => f.startsWith('/assets/'))
async function opened(page: Page, site: Site) {
  await page.goto(site.origin)
  await running(page)
  await expect.poll(() => kept(page)).toEqual(['/', ...assets(site)].sort())
}

test('AC76_成功打开过一次之后_drive没有应答也马上显示外壳', async ({ page, api, site }) => {
  await opened(page, site)
  site.blocked = true
  api.blocked[site.origin] = 'silent'
  const res = await page.reload()
  await expect(page.locator('.brand')).toBeVisible({ timeout: 1000 })
  await expect(page.getByText('连接中，请稍候...')).toBeVisible()
  // The page from the phone is under the same policy as the one from the server.
  expect(res!.fromServiceWorker()).toBe(true)
  expect(res!.headers()['content-security-policy']).toBe(site.policy)
  await expect(page.getByRole('heading', { name: '连接失败' })).toBeVisible({ timeout: 9000 })
})

test('AC76_发了新版_第二次打开用上新版', async ({ page, site }) => {
  await opened(page, site)
  site.deploy('二')
  await page.reload()
  await running(page)
  await expect(page).toHaveTitle('一')
  // Only the files of the new version are kept: the old ones would pile up.
  await expect.poll(() => kept(page)).toEqual(['/', ...assets(site)].sort())
  site.blocked = true
  await page.reload()
  await expect(page).toHaveTitle('二')
  await running(page)
})

for (const [name, spoil] of [
  ['少一个文件', (s: Site) => s.deploy('二', '.css')],
  ['不是外壳的网页', (s: Site) => (s.files = { ...s.files, '/': '<h1>维护中</h1>' })],
  ['报错', (s: Site) => { delete s.files['/'] }],
] as const) {
  test(`AC76_新版没有存齐_仍然用旧的_${name}`, async ({ page, site }) => {
    await opened(page, site)
    const old = assets(site)
    spoil(site)
    site.asked = []
    await page.reload()
    await running(page)
    await expect.poll(() => site.asked).toContain('/')
    await page.waitForTimeout(300)
    site.blocked = true
    await page.reload()
    await running(page)
    await expect(page).toHaveTitle('一')
    expect(await kept(page)).toEqual(expect.arrayContaining(['/', ...old]))
  })
}

test('Rule_OfflinePageStoresNoApi_接口的应答不经过它_也不存下来', async ({ page, api, site }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.folders = [f]
  await opened(page, site)
  await page.reload() // from here on the worker is in charge of the page
  await running(page)
  const answers: [string, boolean][] = []
  page.on('response', r => answers.push([new URL(r.url()).pathname, r.fromServiceWorker()]))
  await page.locator('.tabbar').getByText('网盘').click()
  await page.locator('.rows .name').click()
  await page.locator('.cards .title').click()
  await expect.poll(() => answers.some(([path]) => path.endsWith('.ts'))).toBe(true)
  await page.reload()
  await expect(page.locator('video')).toBeAttached()
  const own = answers.filter(([path]) => path.startsWith('/api/') || path.endsWith('.ts'))
  expect(own.length).toBeGreaterThan(5)
  expect(own.filter(([, worker]) => worker)).toEqual([])
  expect(await page.evaluate(() => caches.keys())).toEqual(['shell'])
  expect(await kept(page)).toEqual(['/', ...assets(site)].sort())
})

test('不支持Service_Worker的浏览器照常使用', async ({ page, site }) => {
  await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'serviceWorker', { get: () => undefined }))
  await page.goto(site.origin)
  await running(page)
})
