import { expect, test as base, type Page } from '@playwright/test'
import { picture as stand, stored } from '../../e2e-picture'

// What exists in the pages of the review office only: a verdict that is given and not sent yet, which item comes next, which
// buttons there are, and how often the phone loads. Every other rule is the server's.

type Write = { what: string; token: string; body: { stamp?: string; grade?: number; reason?: string | null; videos?: Record<string, string> } }

const video = (id: string, status: 3 | 5 | 6) =>
  ({ id, title: `视频 ${id}`, status, duration_sec: 1, cover_url: null, picture_url: null as string | null, change: null, reason: status === 6 ? '侵权' : null })

// The review API of docs/contract.md, as far as these pages ask for it, in memory. A test arranges the fields and reads writes.
class Api {
  // Post and stamp, the longest waiting first.
  queue: [id: string, stamp: string][] = [['1', 'a'], ['2', 'a'], ['3', 'a'], ['4', 'a']]
  items: Record<string, object> = {} // by post, what is different from the plain one below
  writes: Write[] = []
  refuse?: string // the code of the answer to a write
  offline = false
  slow?: (() => void)[] // writes that get no answer until these are called
  today = { resource: [50, 10, 5, 15, 20], plain: [30, 2, 3, 5, 20], paid: [6, 0, 0, 1, 5] } // of each kind: all, 不通过, 顶级, 人上人, NPC
  out = false // the login has ended
  at: string | null = '' // what the page said last that the reviewer has in front of him
  gone = '' // no longer there to be judged, which the queue shows only once the page has asked for it twice
  deleted = '' // a post that is gone altogether
  taken = '' // the post that another reviewer tells the server of just before this one does
  history: object[] = []

  told = false
  asked = 0

  async start(page: Page) {
    await page.route('**/api/v1/review/**', async route => {
      if (this.offline) return route.abort('internetdisconnected')
      const url = new URL(route.request().url()), path = url.pathname.slice('/api/v1/review'.length), [, list, id] = path.split('/')
      const answer = (status: number, json?: object) => route.fulfill({ status, json })
      if (this.out) return answer(401, { error: { code: 'UNAUTHENTICATED', message: '' } })
      if (route.request().method() !== 'GET') {
        const body = route.request().postDataJSON()
        this.writes.push({ what: `${route.request().method()} ${path}`, token: route.request().headers().authorization, body })
        await new Promise<void>(go => this.slow?.push(go) ?? go())
        if (this.refuse) return answer(409, { error: { code: this.refuse, message: '' } })
        if (list === 'queue') {
          this.queue = this.queue.filter(q => q[0] !== id)
          const { kind = 'resource' } = (this.items[id] ?? {}) as { kind?: keyof Api['today'] }
          this.today[kind][0]++, this.today[kind][1 + body.grade]++
        }
        return answer(204)
      }
      if (path === '/verdicts') return answer(200, { items: this.history, next_cursor: null })
      if (path === '/queue') {
        this.at = url.searchParams.get('at')
        this.told ||= !!this.at?.split(',').includes(this.taken)
        const items = this.queue.map(([id, stamp]) => ({ id, stamp, by: this.told && id === this.taken ? '小李' : null }))
        return answer(200, { name: '小红', today: this.today, find: 'https://find.test', items })
      }
      if (id === this.gone && ++this.asked === 2) this.queue = this.queue.filter(q => q[0] !== id)
      const waits = id !== this.gone && this.queue.find(q => q[0] === id)
      if (list === 'hls' || (list === 'queue' && !waits) || id === this.deleted) return answer(404, { error: { code: 'NOT_FOUND', message: '' } })
      // Online, with nothing in its folder: it can get any verdict.
      const plain = {
        id, kind: 'resource', media: 'video', price: null, cover_url: null,
        day: { date: '2026-01-01', n: { resource: [3, 1, 0, 1, 1], plain: [0, 0, 0, 0, 0], paid: [1, 0, 1, 0, 0] } },
        kol: { id: '7', name: 'KOL', avatar_url: null }, folder: 'f', text: `第 ${id} 条`, pictures: [], film: null, videos: [],
        online: true, grade: 2, published_at: '2026-01-01T00:00:00.123456Z', down_reason: null, hidden: null, saves: 0, waiting_since: null,
        stamp: null, label: null, rejected: null, text_before: null, pictures_gone: 0, films_gone: 0, videos_gone: [], refusal: null,
      }
      const sent = waits && list === 'queue' && { waiting_since: '2026-01-01T00:00:00.5Z', stamp: waits[1], label: 'change' }
      return answer(200, { ...plain, ...sent, ...this.items[id] })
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
async function judge(page: Page, post: string, key: string) {
  await expect(words(page)).toHaveText(`第 ${post} 条`)
  await page.clock.runFor(500)
  await page.keyboard.press(key)
}

test('Rule_HeldVerdict_十秒后才发出', async ({ page, api }) => {
  await judge(page, '1', '2')
  await expect(words(page)).toHaveText('第 2 条')
  await page.clock.runFor(9900)
  expect(api.writes).toEqual([])
  await page.clock.runFor(200)
  await expect.poll(() => api.writes).toEqual([{ what: 'PUT /queue/1', token: 'Bearer mine', body: { stamp: 'a', grade: 2, videos: {} } }])
  await expect(words(page)).toHaveText('第 2 条')
  await page.keyboard.press('z') // too late: nothing happens
  await page.clock.runFor(20000)
  await expect(words(page)).toHaveText('第 2 条')
  expect(api.writes).toHaveLength(1)
})

test('3.6 Rule_HeldVerdict_十秒内撤销_一个请求都不发_重新选', async ({ page, api }) => {
  await judge(page, '1', '4')
  await page.clock.runFor(500)
  await page.keyboard.press('1') // the reason
  await expect(words(page)).toHaveText('第 2 条')
  await page.clock.runFor(8000)
  await page.keyboard.press('z')
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(60000)
  expect(api.writes).toEqual([])
  await expect(page.locator('.today')).toContainText('今天已审 86')
  await judge(page, '1', '3')
  await page.clock.runFor(10000)
  await expect.poll(() => api.writes.map(w => w.body.grade)).toEqual([3])
})

test('3.7 Rule_HeldVerdict_给出下一条_切到后台_离开页面_退出登录时立刻发出', async ({ page, api }) => {
  const sent = () => api.writes.map(w => w.what.slice(-1)).join()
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
  await page.keyboard.press('z') // too late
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
  expect(api.writes.every(w => w.token === 'Bearer mine')).toBe(true)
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
  expect(api.writes.map(w => w.body.stamp)).toEqual(['a', 'b'])
})

// The same submission, but another reviewer has refused one of its videos in 已审记录, and this one has marked it too.
test('Rule_HeldVerdict_服务器不收的重新读一遍', async ({ page, api }) => {
  api.items[1] = { videos: [video('91', 3)] }
  await page.reload()
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(500)
  await page.keyboard.press('v')
  await page.clock.runFor(500)
  await page.keyboard.press('2')
  await judge(page, '1', '1')
  await expect(words(page)).toHaveText('第 2 条')
  api.items[1] = { videos: [video('91', 6)] }
  api.refuse = 'INVALID_STATE'
  await page.clock.runFor(10000)
  await expect.poll(() => api.writes.map(w => w.body)).toEqual([{ stamp: 'a', grade: 1, videos: { 91: '色情低俗' } }])
  await expect(words(page)).toHaveText('第 1 条')
  await expect(page.locator('.caption')).toHaveText('视频 91　不通过：侵权')
  api.refuse = undefined
  await page.keyboard.press('Enter')
  await judge(page, '1', '1')
  await page.clock.runFor(10000)
  await expect.poll(() => api.writes[1]?.body).toEqual({ stamp: 'a', grade: 1, videos: {} })
})

test('3.7 Rule_HeldVerdict_断网时没发出去的回到面前', async ({ page, api }) => {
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
  await expect.poll(() => api.writes.map(w => w.what + w.body.grade)).toEqual(['PUT /queue/13'])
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
  await expect.poll(() => api.writes.map(w => w.what)).toEqual(['PUT /queue/2'])
})

test('Rule_NextItem_最后一条被别人审完_不说换了下一条', async ({ page, api }) => {
  api.queue = [['1', 'a']]
  await page.reload()
  await expect(words(page)).toHaveText('第 1 条')
  api.queue = []
  await page.clock.runFor(5000)
  await expect(page.getByText('都审完了')).toBeVisible()
  await expect(page.getByRole('status')).toHaveText(/账号停用了。/)
  await expect(page.getByRole('status')).not.toContainText('已换下一条')
})

test('Rule_OwnReason_自己写原因时_数字键_跳过_撤销都不动它', async ({ page, api }) => {
  await judge(page, '1', '2')
  await judge(page, '2', '4')
  await page.clock.runFor(500)
  await page.keyboard.press('6')
  await page.keyboard.type('画面')
  await page.getByText('不通过，为什么？').click() // out of the field
  await page.clock.runFor(500)
  for (const key of ['1', '6', 's', 'z']) await page.keyboard.press(key)
  await expect(page.getByPlaceholder('写给 KOL 看的原因，回车提交')).toHaveValue('画面')
  await expect(words(page)).toHaveText('第 2 条')
  await page.getByPlaceholder('写给 KOL 看的原因，回车提交').press('Enter')
  await expect(words(page)).toHaveText('第 3 条')
  await page.clock.runFor(10000)
  await expect.poll(() => api.writes.map(w => [w.what, w.body.grade, w.body.reason])).toEqual([['PUT /queue/1', 2, undefined], ['PUT /queue/2', 0, '画面']])
})

test('AC101_改动一栏', async ({ page, api }) => {
  const film = (change: string) => ({ url: '/no.mp4', poster_url: null, change })
  for (const [item, changes] of [
    [{}, '没有，和上次一样'], [{ film: film('same') }, '没有，和上次一样'], [{ text_before: '旧', pictures_gone: 2 }, '正文，图片 −2'],
    [{ films_gone: 1 }, '短片 −1'], [{ film: film('new'), films_gone: 1 }, '短片 +1 −1'], [{ film: film('new'), pictures_gone: 3 }, '图片 −3，短片 +1'],
  ] as const) {
    api.items[1] = item
    await page.reload()
    await expect(page.getByText(/^改动：/)).toHaveText(`改动：${changes}`)
  }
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
  await expect.poll(() => api.writes.map(w => [w.what, w.body.grade])).toEqual([['PUT /queue/1', 1], ['PUT /queue/2', 0]])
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
  expect(api.writes).toEqual([])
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

test('Rule_NextItem_已经在面前的不换走_写着还有谁在看_照样收结论', async ({ page, api }) => {
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(500)
  api.taken = '1'
  await page.clock.runFor(5000)
  await expect(page.getByText('还有别人在看：小李')).toBeVisible()
  await judge(page, '1', '1')
  await expect(page.getByText('还有别人在看')).toBeHidden()
  await page.clock.runFor(10000)
  await expect.poll(() => api.writes.map(w => w.what)).toEqual(['PUT /queue/1'])
})

test('3.10 跳过_什么都不发_留在队列里_最后再给他', async ({ page, api }) => {
  await judge(page, '1', 's')
  await expect(words(page)).toHaveText('第 2 条')
  await expect.poll(() => api.at).toBe('2') // the others may have the first one now
  for (const post of ['2', '3', '4']) await judge(page, post, '1')
  await judge(page, '1', '1')
  await expect(page.getByText('都审完了')).toBeVisible()
  await page.clock.runFor(10000)
  await expect.poll(() => api.writes.map(w => w.what.slice(-1)).join()).toBe('2,3,4,1')
})

test('3.4 新帖的视频都被单独标了_只能点不通过', async ({ page, api }) => {
  const videos = [video('91', 3), video('92', 5), video('93', 6)]
  api.items[1] = { online: false, grade: null, published_at: null, label: 'again', videos }
  api.items[2] = { videos }
  await page.reload()
  const button = (name: string) => page.getByRole('button', { name })
  const click = async (name: string) => (await page.clock.runFor(500), await button(name).click())
  const mark = async () => {
    for (const title of ['视频 91', '视频 92']) for (const name of [title, '只是这个视频不通过', '侵权']) await click(name)
  }
  await expect(words(page)).toHaveText('第 1 条')
  await click('视频 93') // refused before
  await expect(page.locator('.caption')).toHaveText('视频 93　不通过：侵权')
  await mark()
  await expect(button('顶级')).toBeDisabled()
  await judge(page, '1', '1')
  await click('撤回，这个视频可以')
  await expect(button('顶级')).toBeEnabled()
  for (const name of ['只是这个视频不通过', '侵权', '用户看不到，KOL 看到原因', '有广告或联系方式']) await click(name)
  await expect(words(page)).toHaveText('第 2 条')
  await mark()
  await click('顶级') // online already: an empty folder is no obstacle
  await page.clock.runFor(10000)
  const marks = { 91: '侵权', 92: '侵权' }
  await expect.poll(() => api.writes.map(w => w.body)).toEqual([{ stamp: 'a', grade: 0, reason: '有广告或联系方式', videos: marks }, { stamp: 'a', grade: 1, videos: marks }])
})

test('Rule_HeldVerdict_留着的和路上的结论也算进今天的数字', async ({ page, api }) => {
  const bar = page.locator('.today > span'), top = page.locator('.today .tally tr').nth(1).locator('td').nth(3)
  await expect(bar).toContainText('我今天已审 86：资源帖 50 · 普通帖 30 · 付费帖 6')
  await expect(top).toHaveText('89%')
  await judge(page, '1', '1')
  await expect(bar).toContainText('我今天已审 87：资源帖 51')
  await expect(top).toHaveText('910%')
  await page.keyboard.press('z')
  await expect(bar).toContainText('我今天已审 86：资源帖 50')
  await expect(top).toHaveText('89%')
  api.slow = []
  await judge(page, '1', '1')
  await judge(page, '2', '1')
  await expect.poll(() => api.writes.length).toBe(1)
  await expect(bar).toContainText('我今天已审 88：资源帖 52')
  await page.clock.runFor(5000) // and the queue has been read again
  await expect(bar).toContainText('我今天已审 88：资源帖 52')
  api.slow[0]() // the server counts it now, and the page no longer
  await expect.poll(() => api.queue.length).toBe(3)
  await page.clock.runFor(1000)
  await expect(bar).toContainText('我今天已审 88：资源帖 52')
  api.refuse = 'INVALID_STATE'
  await page.clock.runFor(10000)
  await expect.poll(() => api.slow!.length).toBe(2)
  api.slow[1]()
  await expect(page.getByRole('status')).toContainText('没有生效')
  await expect(bar).toContainText('我今天已审 87：资源帖 51')
  const none = [0, 0, 0, 0, 0]
  api.today = { resource: none, plain: none, paid: none }
  await page.clock.runFor(5000)
  await expect(bar).toContainText('我今天已审 0：资源帖 0 · 普通帖 0 · 付费帖 0')
})

// The rows of a table, cell by cell: the number and under it its share.
const table = (page: Page, under: string) => page.locator(`${under} tr`).evaluateAll(rows => rows.map(r => [...r.children].map(c => c.textContent!.trim()).join(' ')))

test('AC128_我今天审的_按类型分开_每格有数字和占比', async ({ page, api: _ }) => {
  await expect(page.locator('.today .drop')).toBeHidden()
  await page.locator('.today').hover()
  await expect(page.locator('.today .drop')).toBeVisible()
  expect(await table(page, '.today')).toEqual([
    '我今天审的 发帖 进推荐 顶级 人上人 NPC 不通过',
    '总共 86 2934% 89% 2124% 4552% 1214%',
    '资源帖 50 2040% 510% 1530% 2040% 1020%',
    '普通帖 30 827% 310% 517% 2067% 27%',
    '付费帖 6 117% 00% 117% 583% 00%',
  ])
})

test('AC146_写明哪种帖子_付费帖带价格_有封面_和他当天发的帖', async ({ page, api }) => {
  const kind = page.locator('.post .kind'), day = page.locator('.day')
  await expect(kind).toHaveText('资源帖')
  await expect(day.locator('.here td').first()).toHaveText('资源帖')
  expect(await table(page, '.day')).toEqual([
    '今天发的帖 发帖 进推荐 顶级 人上人 NPC 不通过',
    '总共 4 250% 125% 125% 125% 125%',
    '资源帖 3 133% 00% 133% 133% 133%',
    '普通帖 0 0 0 0 0 0',
    '付费帖 1 1100% 1100% 00% 00% 00%',
  ])

  api.items[1] = { kind: 'paid', price: 50, media: 'picture', cover_url: 'https://static.test/front#00', videos: [{ ...video('91', 5), picture_url: 'https://static.test/91#00' }] }
  await page.reload()
  await expect(kind).toHaveText('付费帖 ¥50')
  await expect(page.locator('.files header')).toContainText('f1 张图片')
  await expect(page.locator('.files header .cover img')).toHaveCount(1)
  await expect(page.locator('.files li .cover svg')).toHaveCount(1) // the picture that stands for none
  await expect(page.locator('.board .picture img')).toHaveCount(1) // the picture itself, and no player
  await expect(page.locator('.board .player')).toHaveCount(0)
  await expect(page.getByRole('button', { name: '只是这张图片不通过' })).toBeVisible()

  // No folder: nothing has to be in it. And a draft that nobody has judged is on no day yet.
  api.items[1] = { kind: 'plain', media: null, folder: '', online: false, grade: null, published_at: null, label: 'new' }
  await page.reload()
  await expect(kind).toHaveText('普通帖')
  await expect(page.getByText('普通帖没有文件夹。')).toBeVisible()
  await expect(page.getByRole('button', { name: '顶级' })).toBeEnabled()
  api.items[1] = { ...api.items[1], day: null }
  await page.goto('/#/posts/1')
  await expect(kind).toHaveText('普通帖')
  await expect(day).toHaveCount(0)
})

test('AC146_长图_点一下和看图区一样宽_能往下滚着看完', async ({ page, api }) => {
  await page.route('https://static.test/**', route => route.fulfill(stored(new URL(route.request().url()).pathname)))
  const long = (id: string) => ({ ...video(id, 5), picture_url: stand(id, 300, 6000) })
  api.items[1] = { kind: 'paid', price: 50, media: 'picture', videos: [long('91'), long('92')] }
  await page.reload()
  const board = page.locator('.board .picture'), img = board.locator('img')
  const looks = () => board.evaluate(b => ({ fits: b.scrollHeight <= b.clientHeight, wide: Math.round(b.querySelector('img')!.getBoundingClientRect().height / b.clientWidth) }))
  await expect.poll(() => img.evaluate((i: HTMLImageElement) => i.naturalHeight)).toBe(6000)
  expect((await looks()).fits).toBe(true)
  await img.click()
  expect(await looks()).toEqual({ fits: false, wide: 20 })
  await page.mouse.wheel(0, 100000)
  await expect.poll(() => board.evaluate(b => b.scrollHeight - b.scrollTop - b.clientHeight)).toBeLessThan(2)
  await img.click()
  expect((await looks()).fits).toBe(true)
  // The next one starts from the whole of it.
  await img.click()
  await page.keyboard.press('ArrowDown')
  await expect(page.locator('.board .caption')).toContainText('视频 92')
  expect((await looks()).fits).toBe(true)
})

test('AC131_没有正文的普通帖_到处都点得开', async ({ page, api }) => {
  const none = { kind: 'plain', text: '', folder: '' }
  api.items[1] = { ...none, media: null }
  await page.route('https://find.test/', route => route.fulfill({ contentType: 'text/html', body: '' }))
  await page.route('**/api/v1/review/live?*', route => route.fulfill({ json: { items: [{ ...none, id: '1', kol: 'KOL', price: null, published_at: '2026-01-01T00:00:00.123456Z', grade: 2, saves: 0 }], next_cursor: null } }))
  api.history = [{ ...none, id: '5', post_id: '1', at: '2026-01-01T00:00:00.5Z', by: '小李', kol: 'KOL', action: 1, label: 'new', video: null, grade: 0, reason: '侵权', undone: null }]
  await page.reload()
  await expect(page.locator('.words')).toHaveText('（没有正文）')
  await page.clock.runFor(500)
  await page.keyboard.press('1')
  await expect(page.getByText('KOL：（没有正文）')).toBeVisible()
  for (const list of ['history', 'live']) {
    await page.goto(`/#/${list}`)
    await page.getByRole('link', { name: '（没有正文）' }).click()
    await expect(page.locator('.words')).toHaveText('（没有正文）')
  }
})

test('AC102_下架付费帖_写着多少人要人工退款', async ({ page, api }) => {
  await page.goto('/#/posts/1')
  for (const [item, words] of [
    [{ kind: 'paid', price: 50, saves: 3 }, '谁都看不到，买过的 3 人要人工退款'], [{ kind: 'paid', price: 50 }, '谁都看不到'],
    [{ saves: 3 }, '谁都看不到，保存过的 3 人也一样'], [{ kind: 'plain', media: null }, '谁都看不到'],
  ] as const) {
    api.items[1] = item
    await page.reload()
    await expect(page.getByRole('button', { name: /^下架/ }).locator('small')).toHaveText(words)
  }
})

test('Rule_DoubleClick_已审记录里只改一次', async ({ page, api }) => {
  api.slow = []
  await page.goto('/#/posts/1')
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(500)
  await page.getByRole('button', { name: '顶级' }).dblclick()
  await expect(page.getByRole('button', { name: '顶级' })).toBeDisabled() // until there is an answer
  await page.clock.runFor(1000)
  expect(api.writes).toHaveLength(1)
  api.slow[0]()
  await expect(page.getByText('已改为 顶级')).toBeVisible()
  await expect(page.getByRole('button', { name: 'NPC' })).toBeEnabled()
})

test('Rule_Record_帖子刚被删掉_不留着旧的样子', async ({ page, api }) => {
  await page.goto('/#/posts/1')
  await expect(words(page)).toHaveText('第 1 条')
  await page.clock.runFor(500)
  api.refuse = 'NOT_FOUND'
  api.deleted = '1'
  await page.getByRole('button', { name: '顶级' }).click()
  await expect(page.getByText('内容已删除或已更新')).toBeVisible()
  await expect(words(page)).toBeHidden()
})

const waiting_since = '2026-01-01T00:00:00Z'

test('AC102_单个视频', async ({ page, api }) => {
  const videos = [video('93', 3), video('95', 5), video('96', 6)]
  const only = page.getByRole('button', { name: '只是这个视频不通过' }), back = page.getByRole('button', { name: '放回这个视频' })
  const down = { online: false, down_reason: '侵权' }
  await page.goto('/#/posts/1')
  for (const state of [{}, down, { ...down, waiting_since }, { hidden: 'kol' }, { waiting_since }, { online: false, grade: null }]) {
    api.items[1] = { ...state, videos }
    await page.reload()
    await page.getByRole('button', { name: '视频 95' }).click()
    await expect(page.locator('.caption')).toHaveText('视频 95')
    await page.getByRole('button', { name: '视频 93' }).click()
    await expect(only).toBeVisible()
    await page.getByRole('button', { name: '视频 96' }).click()
    await expect(only).toBeHidden()
    await expect(back).toBeVisible()
  }
  await page.clock.runFor(500)
  await back.click()
  await expect(page.getByText('这个视频已放回')).toBeVisible()
  await page.getByRole('button', { name: '视频 93' }).click()
  for (const button of [only, page.getByRole('button', { name: '侵权' })]) {
    await page.clock.runFor(500)
    await button.click()
  }
  await expect.poll(() => api.writes).toMatchObject([
    { what: 'PUT /videos/96/verdict', body: { reason: null } }, { what: 'PUT /videos/93/verdict', body: { reason: '侵权' } },
  ])
})

test('AC102_按钮', async ({ page, api }) => {
  const buttons = [/^顶级/, /^下架/, /^恢复/, '撤回不通过'].map(name => page.getByRole('button', { name }))
  const [grade, down, restore, undo] = buttons
  const look = async (item: object) => {
    api.items[1] = item
    await page.reload()
    await expect(words(page)).toHaveText('第 1 条')
    await page.clock.runFor(500)
    return Promise.all(buttons.map(b => b.count()))
  }
  await page.goto('/#/posts/1')
  const off = { online: false, down_reason: '画质太差' }
  for (const waits of [{}, { waiting_since }]) {
    expect(await look({ ...waits, online: false, grade: null })).toEqual([0, 0, 0, 0])
    expect(await look({ ...waits, ...off })).toEqual([1, 0, 1, 0])
    await expect(page.getByText('已下架：画质太差')).toBeVisible()
    expect(await look(waits)).toEqual([1, 1, 0, 0])
  }
  const refusal = { id: '5', reason: '侵权', at: waiting_since, by: '小李' }
  for (const [no, words] of [['undone', '已撤回过'], ['waiting', '已重新提交，在队列里'], ['changed', 'KOL 已改动内容，或已下架/恢复']]) {
    expect(await look({ refusal: { ...refusal, undo: no } })).toEqual([1, 1, 0, 0])
    await expect(page.getByText(`不能撤回不通过：${words}`)).toBeVisible()
  }

  // From an older refusal: only the last one can be taken back.
  api.items[1] = { refusal: { ...refusal, undo: 'yes' } }
  api.history = ['5', '4'].map(id => ({
    id, post_id: '1', at: waiting_since, by: '小李', kol: 'KOL', text: `记录 ${id}`, folder: 'f',
    action: 1, label: 'new', video: null, grade: 0, reason: '侵权', undone: null,
  }))
  await page.goto('/#/history')
  await page.getByRole('link', { name: '记录 4' }).click()
  await expect(page.getByText('不能撤回不通过：后面已有新的结论')).toBeVisible()
  await expect(undo).toBeHidden()
  await page.getByRole('button', { name: '返回' }).click()
  await page.getByRole('link', { name: '记录 5' }).click()
  await undo.click()
  await expect(page.getByText('已撤回，这条重新等审核')).toBeVisible()

  await look(off)
  await restore.click()
  await expect(page.getByText('已恢复')).toBeVisible()
  await expect(grade).toBeEnabled() // read again
  await page.clock.runFor(500)
  await grade.click()
  await expect(page.getByText('已改为 顶级')).toBeVisible()
  await look({})
  await down.click()
  await page.clock.runFor(500)
  await page.getByRole('button', { name: '侵权' }).click()
  await expect.poll(() => api.writes.map(w => [w.what, w.body])).toEqual([
    ['POST /verdicts/5/undo', null], ['PUT /posts/1/down', { reason: null }], ['PUT /posts/1/grade', { grade: 1 }], ['PUT /posts/1/down', { reason: '侵权' }],
  ])
})

test('用户看到的页面_手机里的发现页只加载一次', async ({ page, api }) => {
  let loads = 0
  await page.route('https://find.test/', route => { loads++; return route.fulfill({ contentType: 'text/html', body: '<h1>推荐</h1>' }) })
  await page.route('**/api/v1/review/live?*', async route => {
    await page.waitForTimeout(300)
    await route.fulfill({ json: { items: [{ id: '1', kol: 'KOL', text: '第 1 条', folder: 'f', published_at: '2026-01-01T00:00:00.123456Z', grade: 2, saves: 0 }], next_cursor: null } })
  })
  await expect.poll(() => api.at).not.toBe('') // the page knows by now where the 发现 page is
  await page.getByRole('link', { name: '用户看到的页面' }).click()
  await expect(page.getByRole('link', { name: '第 1 条' })).toBeVisible()
  await expect(page.frameLocator('.phone iframe').locator('h1')).toBeVisible()
  expect(loads).toBe(1)
})
