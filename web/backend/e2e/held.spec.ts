import { expect, test as base, type Page } from '@playwright/test'

// A verdict that is given and not sent yet exists in this page only. Every other rule of the back offices is the server's.

type Put = { id: string; token: string; body: { version: string; grade: number; reason?: string } }

// The review API of docs/contract.md, as far as the desk asks for it, in memory. A test arranges the fields and reads puts.
class Api {
  // Folder and version, the longest waiting first.
  queue: [id: string, version: string][] = [['1', 'a'], ['2', 'a'], ['3', 'a'], ['4', 'a']]
  puts: Put[] = []
  refuse?: string // the code of the answer to a verdict
  offline = false
  slow?: (() => void)[] // verdicts that get no answer until these are called
  today = [12, 8, 21, 45] // verdicts, by grade
  out = false // the login has ended
  at: string | null = '' // what the page said last that the reviewer has in front of him
  gone = '' // no longer there to be judged, which the queue shows only once the page has asked for it twice
  taken = '' // the folder that another reviewer tells the server of just before this one does
  down = false // in 已审记录: taken down by a reviewer, and a new video waits
  fresh = false // in 已审记录: never passed
  videos: object[] = []

  told = false
  asked = 0

  async start(page: Page) {
    await page.route('**/api/v1/review/**', async route => {
      if (this.offline) return route.abort('internetdisconnected')
      const url = new URL(route.request().url()), id = url.pathname.split('/')[5]
      const answer = (status: number, json?: object) => route.fulfill({ status, json })
      if (this.out) return answer(401, { error: { code: 'UNAUTHENTICATED', message: '' } })
      if (route.request().method() === 'PUT') {
        const { version, ...body } = route.request().postDataJSON()
        this.puts.push({ id, token: route.request().headers().authorization, body: { version, ...body } })
        await new Promise<void>(go => this.slow?.push(go) ?? go())
        if (this.refuse) return answer(409, { error: { code: this.refuse, message: '' } })
        if (url.pathname.includes('/folders/')) return answer(204)
        this.queue = this.queue.filter(q => q[0] !== id)
        this.today[body.grade]++
        return answer(204)
      }
      if (!id && url.pathname.endsWith('/queue')) {
        this.at = url.searchParams.get('at')
        this.told ||= !!this.at?.split(',').includes(this.taken)
        return answer(200, { name: '小红', today: this.today, find: 'https://find.test', items: this.queue.map(([id, version]) => ({ id, version, by: this.told && id === this.taken ? '小李' : null })) })
      }
      if (id && id === this.gone && ++this.asked === 2) this.queue = this.queue.filter(q => q[0] !== id)
      const waiting = id !== this.gone && this.queue.find(q => q[0] === id)
      if (!waiting) return url.pathname.endsWith('/verdicts') ? answer(200, { items: [], next_cursor: null }) : answer(404, { error: { code: 'NOT_FOUND', message: '' } })
      return answer(200, {
        id, version: waiting[1], kind: 'new', kol: { id: '7', name: 'KOL', avatar_url: null }, waiting_since: '2026-01-01T00:00:00Z', publish_at: '2026-01-01T00:00:00Z',
        ...(this.down ? { kind: 'again', status: 7, live: null } : this.fresh ? { status: 4, live: null } : url.pathname.includes('/folders/') ? { kind: null, status: 5, live: { grade: 2, published_at: '2026-01-01T00:00:00Z' } } : { status: 4, live: null }), hidden: null, saves: 0, rejected: null, again: false, text: `第 ${id} 条`, text_before: null, pictures: [], pictures_gone: 0, film: null, folder: 'f', videos: this.videos, videos_gone: [],
      })
    })
  }
}

const test = base.extend<{ api: Api }>({
  api: async ({ page }, use) => {
    const api = new Api(), problems: string[] = []
    page.on('pageerror', e => problems.push(e.message))
    page.on('console', m => m.text().includes('Content Security Policy') && problems.push(m.text()))
    await api.start(page)
    await page.clock.install({ time: '2026-01-01T01:00:00Z' })
    await page.addInitScript(() => localStorage.setItem('review_token', 'mine'))
    await page.goto('/')
    await use(api)
    expect(problems).toEqual([])
  },
})
const words = (page: Page) => page.locator('.words')

const hide = (page: Page, hidden: boolean) => page.evaluate(hidden => {
  Object.defineProperty(document, 'hidden', { value: hidden, configurable: true })
  document.dispatchEvent(new Event('visibilitychange'))
}, hidden)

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
  await judge(page, '1', '4')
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
  // Or a verdict that is sent as the page closes would be lost.
  await page.evaluate(() => {
    const send = window.fetch
    window.fetch = (url, init) => (init?.method === 'PUT' && !init.keepalive ? Promise.reject(new TypeError()) : send(url, init))
  })
  await judge(page, '1', '1')
  await judge(page, '2', '1')
  await expect.poll(sent).toBe('1')
  await expect.poll(() => api.at).toBe('3,2')
  await hide(page, true)
  await expect.poll(sent).toBe('1,2')
  // Nobody looks at the third one now, so the other reviewers may have it, half a minute after it was named last.
  await page.clock.runFor(5000)
  await expect.poll(() => api.at).toBe(null)
  await hide(page, false)
  await page.clock.runFor(5000)
  await expect.poll(() => api.at).toBe('3')
  await judge(page, '3', '1')
  await page.getByRole('link', { name: '已审记录' }).click()
  await expect.poll(sent).toBe('1,2,3')
  // A page without a desk may be a second tab: it must not speak for the desk.
  await page.clock.runFor(5000)
  await expect.poll(() => api.at).toBe(null)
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
  await page.keyboard.press('Enter')
  await expect(page.getByRole('status')).toBeHidden()
  await judge(page, '1', '1')
  // This time somebody else was faster: nothing to come back.
  await expect(words(page)).toHaveText('第 2 条')
  api.queue.shift()
  await page.clock.runFor(10000)
  await expect(page.getByRole('status')).toContainText('它已经不在待审核里了')
  await expect(words(page)).toHaveText('第 2 条')
  expect(api.puts.map(p => p.body.version)).toEqual(['a', 'b'])
})

test('Rule_HeldVerdict_断网时没发出去的也回到面前', async ({ page, api }) => {
  await judge(page, '1', '1')
  await expect(words(page)).toHaveText('第 2 条')
  api.offline = true
  await page.clock.runFor(10000)
  await expect(page.getByRole('status')).toContainText('的结果没有生效：网络错误，请重试。请重新审。')
  await expect(words(page)).toHaveText('第 1 条')
  api.offline = false
  await page.keyboard.press('Enter')
  await judge(page, '1', '3')
  await page.clock.runFor(10000)
  await expect.poll(() => api.puts.map(p => p.id + p.body.grade)).toEqual(['13'])
})

test('Rule_HeldVerdict_页面自己换上来的一条_确认看到了才收结论', async ({ page, api }) => {
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(500)
  await page.keyboard.press('4')
  await page.clock.runFor(500)
  await page.keyboard.press('6')
  await page.keyboard.type('画面')
  api.queue.shift() // somebody else was faster, in the middle of a word
  await page.clock.runFor(5000)
  await expect(words(page)).toHaveText('第 2 条')
  await expect(page.getByRole('status')).toContainText('刚才那条不用审了')
  await page.clock.runFor(1000)
  for (const key of ['1', '4', 's', 'z']) await page.keyboard.press(key)
  await expect(page.getByRole('button', { name: '顶级' })).toBeDisabled()
  await expect(words(page)).toHaveText('第 2 条')
  await expect(page.getByText('不通过，为什么？')).toBeHidden()
  // The rest of the word: it may have been for the first one, and so may the key after it.
  await page.clock.pauseAt('2026-01-01T02:00:00Z')
  await page.keyboard.press('Enter')
  await expect(page.getByRole('button', { name: '顶级' })).toBeEnabled()
  await page.keyboard.press('1')
  await expect(words(page)).toHaveText('第 2 条')
  await judge(page, '2', '1')
  await expect(words(page)).toHaveText('第 3 条')
  await page.clock.runFor(10000)
  await expect.poll(() => api.puts.map(p => p.id)).toEqual(['2'])
})

test('Rule_DoubleClick_审核台只算一条', async ({ page, api }) => {
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(500)
  await page.getByRole('button', { name: '顶级' }).dblclick()
  await expect(words(page)).toHaveText('第 2 条')
  await page.clock.runFor(500)
  await page.getByRole('button', { name: '不通过' }).click()
  await page.clock.runFor(500)
  await page.getByRole('button', { name: '侵权' }).dblclick()
  await expect(words(page)).toHaveText('第 3 条')
  await page.clock.runFor(10000)
  await expect.poll(() => api.puts.map(p => p.id + p.body.grade)).toEqual(['11', '20'])
})

test('Rule_HeldVerdict_登录失效时留着的不发出_重新登录后也不说没生效', async ({ page, api }) => {
  await judge(page, '1', '1')
  await expect(words(page)).toHaveText('第 2 条')
  api.out = true
  await page.clock.runFor(5000)
  await expect(page).toHaveURL(/#\/login$/)
  await page.clock.runFor(10000)
  api.out = false
  await page.evaluate(() => {
    localStorage.setItem('review_token', 'next')
    location.hash = '#/'
  })
  await expect(words(page)).toHaveText('第 1 条')
  await expect(page.getByRole('status')).toBeHidden()
  expect(api.puts).toEqual([])
})

test('Rule_NextItem_别人刚拿走的_让给他_已经审完的_马上换下一条', async ({ page, api }) => {
  api.taken = '2'
  api.gone = '4'
  api.queue.push(['5', 'a'])
  await judge(page, '1', '1')
  await expect(words(page)).toHaveText('第 3 条')
  await expect.poll(() => api.at).toBe('3,1')
  await expect.poll(() => api.asked).toBe(1)
  // The page finds out as it reads ahead, and again when it is the turn of that one.
  await page.clock.pauseAt('2026-01-01T02:00:00Z') // so no poll helps
  await judge(page, '3', '1')
  await expect(words(page)).toHaveText('第 5 条')
})

test('Rule_HeldVerdict_留着的和路上的结论也算进今天的数字', async ({ page, api }) => {
  const bar = page.locator('.today')
  await expect(bar).toHaveText('今天已审 86 · 顶级 8（9%）· 人上人 21（24%）· NPC 45（52%）· 不通过 12（14%）')
  await judge(page, '1', '1')
  await expect(bar).toContainText('今天已审 87 · 顶级 9（10%）')
  await page.keyboard.press('z')
  await expect(bar).toContainText('今天已审 86 · 顶级 8（9%）')
  api.slow = []
  await judge(page, '1', '1')
  await judge(page, '2', '1')
  await expect.poll(() => api.puts.length).toBe(1)
  await expect(bar).toContainText('今天已审 88 · 顶级 10')
  await page.clock.runFor(5000) // and the queue has been read again
  await expect(bar).toContainText('今天已审 88 · 顶级 10')
  api.slow[0]() // the server counts it now, and the page no longer
  await expect.poll(() => api.queue.length).toBe(3)
  await page.clock.runFor(1000)
  await expect(bar).toContainText('今天已审 88 · 顶级 10')
  api.refuse = 'INVALID_STATE'
  await page.clock.runFor(10000)
  await expect.poll(() => api.slow!.length).toBe(2)
  api.slow[1]()
  await expect(page.getByRole('status')).toContainText('没有生效')
  await expect(bar).toContainText('今天已审 87 · 顶级 9')
  api.today = [0, 0, 0, 0]
  await page.clock.runFor(5000)
  await expect(bar).toHaveText('今天已审 0')
})

test('Rule_DoubleClick_已审记录里只改一次', async ({ page, api }) => {
  api.slow = []
  await page.goto('/#/folders/1')
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(500)
  await page.getByRole('button', { name: '顶级' }).dblclick()
  await expect(page.getByRole('button', { name: '顶级' })).toBeDisabled() // until there is an answer
  await page.clock.runFor(1000)
  expect(api.puts).toHaveLength(1)
  api.slow[0]()
  await expect(page.getByText('已改为 顶级')).toBeVisible()
  await expect(page.getByRole('button', { name: 'NPC' })).toBeEnabled()
})

// AC121: only a new version of the post in the queue stands in the way, and that the server knows.
test('AC121_被错下架_又有新视频在等审核_可以马上恢复', async ({ page, api }) => {
  api.down = true
  await page.goto('/#/folders/1')
  await expect(words(page)).toHaveText('第 1 条')
  await expect(page.getByText('要到【待审核】里审')).toBeVisible()
  await page.clock.runFor(500)
  await page.getByRole('button', { name: 'NPC' }).click()
  await expect(page.getByText('已改为 NPC')).toBeVisible()
  expect(api.puts).toMatchObject([{ id: '1', body: { grade: 3 } }])
})

// AC93: a new video stays 未审核 when an edit is turned down. It is known from the last time, and yet it was never online.
test('AC93_单个视频_还没上线过的在已审记录里没有按钮', async ({ page, api }) => {
  api.videos = [3, 5, 6].map(status => ({ id: `9${status}`, title: `视频 ${status}`, status, duration_sec: 1, cover_url: null, change: 'same', reason: status === 6 ? '侵权' : null }))
  await page.goto('/#/folders/1')
  const only = page.getByRole('button', { name: '只是这个视频不通过' }), back = page.getByRole('button', { name: '撤回，这个视频可以' })
  await page.getByRole('button', { name: '视频 3' }).click()
  await expect(only).toBeVisible()
  await page.getByRole('button', { name: '视频 5' }).click()
  await expect(only).toBeHidden()
  await page.getByRole('button', { name: '视频 6' }).click()
  await expect(back).toBeVisible()
})

test('AC102_没上线的不能下架_从没通过的什么都不能改', async ({ page, api }) => {
  const button = (name: string) => page.getByRole('button', { name })
  api.down = true
  await page.goto('/#/folders/1')
  await expect(button('下架')).toBeDisabled()
  await expect(button('顶级')).toBeEnabled()
  api.down = false
  api.fresh = true
  await page.reload()
  await expect(button('下架')).toBeDisabled()
  await expect(button('顶级')).toBeDisabled()
})
