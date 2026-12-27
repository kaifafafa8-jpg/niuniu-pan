import { expect, test as base, type Page } from '@playwright/test'

// A verdict that is given and not sent yet exists in this page only. Every other rule of the back offices is the server's.

type Put = { id: string; token: string; body: { version: string; grade: number; reason?: string } }

// The review API of docs/contract.md, as far as the desk asks for it, in memory. A test arranges the fields and reads puts.
class Api {
  // Folder and version, the longest waiting first.
  queue: [id: string, version: string][] = [['1', 'a'], ['2', 'a'], ['3', 'a'], ['4', 'a']]
  puts: Put[] = []
  refuse?: string // the code of the answer to a verdict

  async start(page: Page) {
    await page.route('**/api/v1/review/**', route => {
      const url = new URL(route.request().url()), id = url.pathname.split('/')[5]
      const answer = (status: number, json?: object) => route.fulfill({ status, json })
      if (route.request().method() === 'PUT') {
        const { version, ...body } = route.request().postDataJSON()
        this.puts.push({ id, token: route.request().headers().authorization, body: { version, ...body } })
        if (this.refuse) return answer(409, { error: { code: this.refuse, message: '' } })
        this.queue = this.queue.filter(q => q[0] !== id)
        return answer(204)
      }
      if (!id && url.pathname.endsWith('/queue')) return answer(200, { name: '小红', top: 0, find: 'https://find.test', items: this.queue.map(([id, version]) => ({ id, version, by: null })) })
      const waiting = this.queue.find(q => q[0] === id)
      if (!waiting) return url.pathname.endsWith('/verdicts') ? answer(200, { items: [], next_cursor: null }) : answer(404, { error: { code: 'NOT_FOUND', message: '' } })
      return answer(200, {
        id, version: waiting[1], kind: 'new', kol: { id: '7', name: 'KOL', avatar_url: null }, waiting_since: '2026-01-01T00:00:00Z', publish_at: '2026-01-01T00:00:00Z',
        live: null, hidden: null, saves: 0, rejected: null, text: `第 ${id} 条`, text_before: null, pictures: [], pictures_gone: 0, film: null, folder: 'f', videos: [], videos_gone: [],
      })
    })
  }
}

const test = base.extend<{ api: Api }>({
  api: async ({ page }, use) => {
    const api = new Api(), problems: string[] = []
    page.on('pageerror', e => problems.push(e.message))
    await api.start(page)
    await page.clock.install({ time: '2026-01-01T01:00:00Z' })
    await page.addInitScript(() => localStorage.setItem('review_token', 'mine'))
    await page.goto('/')
    await use(api)
    expect(problems).toEqual([])
  },
})
const words = (page: Page) => page.locator('.words')

// Shown long enough for the key to count, which a second press of the last one must not.
async function judge(page: Page, folder: string, key: string) {
  await expect(words(page)).toHaveText(`第 ${folder} 条`)
  await page.clock.runFor(500)
  await page.keyboard.press(key)
}

test('Rule_HeldVerdict_十秒后才发出', async ({ page, api }) => {
  await judge(page, '1', '2')
  await expect(words(page)).toHaveText('第 2 条')
  await page.clock.runFor(9900)
  expect(api.puts).toEqual([])
  await page.clock.runFor(200)
  await expect.poll(() => api.puts).toEqual([{ id: '1', token: 'Bearer mine', body: { version: 'a', grade: 2, videos: {} } }])
  await expect(words(page)).toHaveText('第 2 条')
  await page.keyboard.press('z') // too late: nothing happens
  await page.clock.runFor(20000)
  await expect(words(page)).toHaveText('第 2 条')
  expect(api.puts).toHaveLength(1)
})

test('Rule_HeldVerdict_撤销就一个请求都不发', async ({ page, api }) => {
  await judge(page, '1', '5')
  await page.clock.runFor(500)
  await page.keyboard.press('1') // the reason
  await expect(words(page)).toHaveText('第 2 条')
  await page.clock.runFor(8000)
  await page.keyboard.press('z')
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(60000)
  expect(api.puts).toEqual([])
  await judge(page, '1', '3')
  await page.clock.runFor(10000)
  await expect.poll(() => api.puts.map(p => p.body.grade)).toEqual([3])
})

test('Rule_HeldVerdict_给出下一条_切到后台_离开页面_退出登录时立刻发出', async ({ page, api }) => {
  const sent = () => api.puts.map(p => p.id).join()
  await judge(page, '1', '1')
  await judge(page, '2', '1')
  await expect.poll(sent).toBe('1')
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { value: true, configurable: true })
    document.dispatchEvent(new Event('visibilitychange'))
    Object.defineProperty(document, 'hidden', { value: false })
  })
  await expect.poll(sent).toBe('1,2')
  await judge(page, '3', '1')
  await page.getByRole('link', { name: '已审记录' }).click()
  await expect.poll(sent).toBe('1,2,3')
  await page.getByRole('link', { name: '待审核' }).click()
  await judge(page, '4', '1')
  await expect(page.getByText('都审完了')).toBeVisible()
  await page.getByRole('button', { name: '退出登录' }).click()
  await expect.poll(sent).toBe('1,2,3,4')
  expect(api.puts.every(p => p.token === 'Bearer mine')).toBe(true)
})

test('Rule_HeldVerdict_没有生效的回到面前并说明', async ({ page, api }) => {
  await judge(page, '1', '1')
  api.queue[0][1] = 'b' // the KOL has changed something
  api.refuse = 'INVALID_STATE'
  await expect(words(page)).toHaveText('第 2 条')
  await page.clock.runFor(10000)
  await expect(page.getByRole('status')).toContainText('「KOL：第 1 条」的结果没有生效')
  await judge(page, '1', '1')
  // This time somebody else was faster: nothing to come back.
  await expect(words(page)).toHaveText('第 2 条')
  api.queue.shift()
  await page.clock.runFor(10000)
  await expect(page.getByRole('status')).toContainText('它已经不在待审核里了')
  await expect(words(page)).toHaveText('第 2 条')
  expect(api.puts.map(p => p.body.version)).toEqual(['a', 'b'])
})
