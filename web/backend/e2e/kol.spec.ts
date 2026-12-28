import { expect, test as base } from '@playwright/test'

// The pages read everything again behind whatever the KOL is doing, and an answer may come late or not at all. Neither his
// work nor what he sees may suffer from it.

// The API of docs/contract.md for one draft, as far as the pages ask for it, in memory.
class Api {
  post = {
    id: '1', folder_name: 'f', list: 'draft', version: '100', status: 4, reason: null, text: '旧的正文', media_type: 0, image_urls: [], image_small_urls: [],
    video_url: null, video_poster_url: null, media_sizes: [], draft: null, sent_at: null as string | null, saved_at: '2026-01-01T00:00:00Z', published_at: null as string | null, pinned: false,
    was_live: false, videos: { uploading: 0, processing: 0, failed: 0, fresh: 1, live: 0, refused: 0 }, todo: null,
  }
  videos: object[] = []
  saved: { from: string; text: string }[] = []
  slow?: () => void // set: the next answer to a read of the post, or to a write, waits until this is called
  offline = false
}

const test = base.extend<{ api: Api }>({
  api: async ({ page }, use) => {
    const api = new Api(), problems: string[] = []
    page.on('pageerror', e => problems.push(e.message))
    page.on('console', m => m.text().includes('Content Security Policy') && problems.push(m.text()))
    await page.route('**/api/v1/kol/**', async route => {
      const path = new URL(route.request().url()).pathname.replace('/api/v1/kol', ''), body = route.request().postDataJSON()
      const answer = (status: number, json: object) => route.fulfill({ status, json })
      const get = route.request().method() === 'GET'
      if (api.offline) return route.abort('internetdisconnected')
      if (path === '/posts/counts' && api.slow) await new Promise<void>(go => (api.slow = go))
      if (path === '/posts/counts') return answer(200, { draft: 0, waiting: 0, rejected: 0, published: 0, hidden: 0, [api.post.list]: 1 })
      if (path === '/posts') return answer(200, { items: route.request().url().includes(`list=${api.post.list}`) ? [api.post] : [], next_cursor: null })
      if (get && path.endsWith('/videos')) return answer(200, { items: api.videos, next_cursor: null })
      if (path.endsWith('/sent')) return answer(200, (api.post = { ...api.post, list: api.post.was_live ? api.post.list : 'waiting', sent_at: '2026-01-01T01:00:00Z' }))
      const now = api.post
      if (api.slow) await new Promise<void>(go => (api.slow = go))
      if (get) return answer(200, now)
      if (route.request().method() === 'DELETE') return route.fulfill({ status: 204 })
      if (path.endsWith('/videos')) {
        api.videos = [{ id: '9', title: 'a.mp4', status: 1, size_bytes: 1, duration_sec: null, cover_url: null, reason: null, created_at: '2026-01-01T00:00:00Z' }]
        return answer(201, { video: api.videos[0], upload: { url: 'https://upload.test/files/', token: 't', max_bytes: 1, expires_at: '2036-01-01T00:00:00Z' } })
      }
      api.saved.push(body)
      return body.from === api.post.version ? answer(200, { post: api.post, uploads: [] }) : answer(409, { error: { code: 'INVALID_STATE', message: '' } })
    })
    await page.route('https://upload.test/**', route => route.abort())
    await page.addInitScript(() => localStorage.setItem('kol_token', 'mine'))
    await page.goto('/#/posts/1')
    await expect(page.getByRole('button', { name: '提交审核' })).toBeEnabled() // read, so that a test holds back its own answer
    await use(api)
    expect(problems).toEqual([])
  },
})
const comeBack = 'document.dispatchEvent(new Event("visibilitychange"))' // to the tab: the page reads everything again

// The next answer waits, once asked for by ask, until what this returns is called.
async function hold(api: Api, ask: () => Promise<unknown>) {
  const waits = (api.slow = () => {})
  await ask()
  await expect.poll(() => api.slow !== waits).toBe(true)
  const release = api.slow
  api.slow = undefined
  return release
}

test('Rule_LateAnswers_编辑框开着时别处存了新的一版_保存被拒_不会盖掉它', async ({ page, api }) => {
  await page.getByRole('button', { name: '编辑' }).click()
  api.post = { ...api.post, version: '200', text: '手机上刚改的' }
  await page.evaluate(comeBack)
  await expect(page.locator('section').getByText('手机上刚改的')).toBeAttached()
  await expect(page.locator('#form-text')).toHaveValue('旧的正文')
  await page.locator('#form-text').fill('电脑上改的')
  await page.getByRole('button', { name: '保存草稿' }).click()
  await expect(page.getByText('没有保存：这条帖子在别处改过')).toBeVisible()
  expect(api.saved).toMatchObject([{ from: '100', text: '电脑上改的' }])
})

test('Rule_LateAnswers_提交之后才回来的旧应答_不会盖掉新的样子', async ({ page, api }) => {
  const release = await hold(api, () => page.evaluate(comeBack))
  await page.getByRole('button', { name: '提交审核' }).click()
  await expect(page.getByRole('button', { name: '取消送审' })).toBeVisible()
  const old = page.waitForResponse('**/api/v1/kol/posts/1')
  release()
  await old
  await page.waitForTimeout(100)
  await expect(page.getByRole('button', { name: '取消送审' })).toBeVisible()
})

test('Rule_LateAnswers_提交之后又退回草稿的_不再说已提交审核', async ({ page, api }) => {
  await page.getByRole('button', { name: '提交审核' }).click()
  await expect(page.getByText('已提交审核。')).toBeVisible()
  await page.evaluate(comeBack)
  await page.waitForTimeout(100)
  await expect(page.getByText('已提交审核。')).toBeVisible()
  api.post = { ...api.post, list: 'draft', sent_at: null } // its only new video could not be processed
  await page.evaluate(comeBack)
  await expect(page.getByRole('button', { name: '提交审核' })).toBeVisible()
  await expect(page.getByText('已提交审核。')).toBeHidden()
})

test('Rule_LateAnswers_保存还没有回音时_编辑框关不掉', async ({ page, api }) => {
  await page.getByRole('button', { name: '编辑' }).click()
  await page.locator('#form-text').fill('改过的')
  const release = await hold(api, () => page.getByRole('button', { name: '保存草稿' }).click())
  await expect(page.getByRole('button', { name: '取消' })).toBeDisabled()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(1) // and it does not ask either
  release()
  await expect(page.getByText('草稿已保存。')).toBeVisible()
})

test('Rule_LateAnswers_换列表时断网_不把上一个列表的帖子当成这一个的', async ({ page, api }) => {
  await page.goto('/#/posts?list=draft')
  await expect(page.getByRole('link', { name: '旧的正文' })).toBeVisible()
  api.offline = true
  await page.getByRole('link', { name: '已发布' }).click()
  await expect(page.getByText('网络错误，请重试')).toBeVisible()
  await expect(page.getByRole('link', { name: '旧的正文' })).toBeHidden()
  api.offline = false
  await page.evaluate(comeBack)
  await expect(page.getByText('还没有已发布的帖子。')).toBeVisible()
})

test('Rule_LateAnswers_在已发布列表里提交的修改又退回_不再说已提交审核', async ({ page, api }) => {
  api.post = { ...api.post, list: 'published', status: 5, published_at: '2026-01-01T00:00:00Z', was_live: true } // sent in or not, it stays in this list
  await page.goto('/#/posts?list=published')
  await page.getByRole('button', { name: '提交审核' }).click()
  await expect(page.getByText('已提交审核。')).toBeVisible()
  api.post = { ...api.post, sent_at: null }
  await page.evaluate(comeBack)
  await expect(page.getByRole('button', { name: '提交审核' })).toBeVisible()
  await expect(page.getByText('已提交审核。')).toBeHidden()
})

test('Rule_LateAnswers_选完视频马上离开这一页_不会被带走', async ({ page, api }) => {
  const release = await hold(api, () => page.locator('input[type=file][multiple]').setInputFiles({ name: 'a.mp4', mimeType: 'video/mp4', buffer: Buffer.from('a') }))
  await page.goto('/#/posts?list=published')
  await expect(page.getByText('还没有已发布的帖子。')).toBeVisible()
  const read = page.waitForResponse('**/api/v1/kol/posts/1')
  release()
  await read
  await page.waitForTimeout(100)
  expect(page.url()).toContain('list=published')
})

test('Rule_LateAnswers_删除还没有回音就离开_不会被带走', async ({ page, api }) => {
  await page.getByRole('button', { name: '删除' }).click()
  const release = await hold(api, () => page.getByRole('dialog').getByRole('button', { name: '删除' }).click())
  await page.goto('/#/')
  await expect(page.getByRole('heading', { name: '基本信息' })).toBeVisible()
  const deleted = page.waitForResponse('**/api/v1/kol/posts/1')
  release()
  await deleted
  await page.waitForTimeout(100)
  expect(new URL(page.url()).hash).toBe('#/')
})

test('Rule_LateAnswers_列表还没打开就去了一条帖子_页签不会被换掉', async ({ page, api }) => {
  const release = await hold(api, () => page.goto('/#/posts'))
  await page.goto('/#/posts/1?tab=live')
  await expect(page.getByRole('button', { name: '提交审核' })).toBeEnabled()
  const counts = page.waitForResponse('**/api/v1/kol/posts/counts')
  release()
  await counts
  await page.waitForTimeout(100)
  expect(page.url()).toContain('/posts/1?tab=live')
})
