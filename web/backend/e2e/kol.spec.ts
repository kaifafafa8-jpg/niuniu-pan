import { expect, test as base } from '@playwright/test'

// The page of a post reads it again behind whatever the KOL is doing. Neither his work nor what he sees may suffer from it.

// The API of docs/contract.md for one draft, as far as its page asks for it, in memory.
class Api {
  post = {
    id: '1', folder_name: 'f', list: 'draft', version: '100', status: 4, reason: null, text: '旧的正文', media_type: 0, image_urls: [], image_small_urls: [],
    video_url: null, video_poster_url: null, media_sizes: [], draft: null, sent_at: null as string | null, saved_at: '2026-01-01T00:00:00Z', published_at: null, pinned: false,
    was_live: false, videos: { uploading: 0, processing: 0, failed: 0, fresh: 1, live: 0, refused: 0 }, todo: null,
  }
  saved: { from: string; text: string }[] = []
  slow?: () => void // set: the next answer to a read waits until this is called
}

const test = base.extend<{ api: Api }>({
  api: async ({ page }, use) => {
    const api = new Api(), problems: string[] = []
    page.on('pageerror', e => problems.push(e.message))
    page.on('console', m => m.text().includes('Content Security Policy') && problems.push(m.text()))
    await page.route('**/api/v1/kol/**', async route => {
      const path = new URL(route.request().url()).pathname.replace('/api/v1/kol', ''), body = route.request().postDataJSON()
      const answer = (status: number, json: object) => route.fulfill({ status, json })
      if (path.endsWith('/videos')) return answer(200, { items: [], next_cursor: null })
      if (path.endsWith('/sent')) return answer(200, (api.post = { ...api.post, list: 'waiting', sent_at: '2026-01-01T01:00:00Z' }))
      if (route.request().method() === 'GET') {
        const now = api.post
        if (api.slow) await new Promise<void>(go => (api.slow = go))
        return answer(200, now)
      }
      api.saved.push(body)
      return body.from === api.post.version ? answer(200, { post: api.post, uploads: [] }) : answer(409, { error: { code: 'INVALID_STATE', message: '' } })
    })
    await page.addInitScript(() => localStorage.setItem('kol_token', 'mine'))
    await page.goto('/#/posts/1')
    await use(api)
    expect(problems).toEqual([])
  },
})
const comeBack = 'document.dispatchEvent(new Event("visibilitychange"))' // to the tab: the page reads everything again

test('Rule_PostPageRereads_编辑框开着时别处存了新的一版_保存被拒_不会盖掉它', async ({ page, api }) => {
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

test('Rule_PostPageRereads_提交之后才回来的旧应答_不会盖掉新的样子', async ({ page, api }) => {
  await expect(page.getByRole('button', { name: '提交审核' })).toBeEnabled()
  const waits = (api.slow = () => {})
  await page.evaluate(comeBack)
  await expect.poll(() => api.slow !== waits).toBe(true)
  const release = api.slow
  api.slow = undefined
  await page.getByRole('button', { name: '提交审核' }).click()
  await expect(page.getByRole('button', { name: '取消送审' })).toBeVisible()
  const old = page.waitForResponse('**/api/v1/kol/posts/1')
  release()
  await old
  await page.waitForTimeout(100)
  await expect(page.getByRole('button', { name: '取消送审' })).toBeVisible()
})
