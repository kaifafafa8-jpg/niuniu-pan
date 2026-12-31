import { expect, test as base, type Page } from '@playwright/test'

// The KOL office against the API of docs/contract.md in memory. Rule_LateAnswers: the pages read everything again behind
// whatever the KOL is doing, and an answer may come late or not at all; neither his work nor what he sees may suffer from it.
// The numbers are those of docs/cases.md, as far as they are about what only the page does.

const version = (text: string, more = {}) =>
  ({ status: 4, text, media_type: 0, image_urls: [] as (string | null)[], image_small_urls: [] as (string | null)[], video_url: null as string | null, ...more })
const pictures = (status: number, ...urls: (string | null)[]) => version('有图', { status, media_type: 1, image_urls: urls, image_small_urls: urls })
const film = (status: number) => version('有短片', { status, media_type: 2 })
const sentAt = '2026-01-01T01:00:00.123456Z'

// What the server keeps of a post: what was written, sent in and judged. videos: their statuses, by id.
const kept = {
  id: '1', kind: 'resource', media: 'video' as string | null, folder_name: '夏天', price: null as number | null, grade: null as number | null, version: '100', live: null as ReturnType<typeof version> | null, draft: version('旧的正文') as ReturnType<typeof version> | null,
  videos: { 11: 5 } as Record<string, number>, sent_at: null as string | null, reason: null as string | null, down_reason: null as string | null,
  hidden: false, pinned: false,
}
type Kept = typeof kept
const passed = { live: version('线上的正文'), draft: null, videos: { 11: 3 }, grade: 2 } // online, and nothing has changed since
const paid = { kind: 'paid', price: 50 }, plain = { kind: 'plain', media: null, folder_name: '', videos: {} }

// What it answers of it: the lists and submission() of the contract.
function kolPost(p: Kept) {
  const n = (...statuses: number[]) => Object.values(p.videos).filter(v => statuses.includes(v)).length, w = (p.draft ?? p.live)!
  return {
    ...p, cover_url: null, saved_at: '2026-01-01T00:00:00Z', published_at: p.live && '2026-01-01T00:00:00.5Z',
    list: p.live && !p.down_reason ? (p.hidden ? 'hidden' : 'published') : p.sent_at ? 'waiting' : p.reason || p.down_reason ? 'rejected' : 'draft',
    uploading: w.status === 1 || n(1) > 0, own_failed: w.status === 3, processing: w.status === 2 || n(2) > 0,
    nothing: p.live ? !p.draft && !p.down_reason && !n(2, 5) : p.kind !== 'plain' && !n(2, 3, 5),
    videos: { uploading: n(1), processing: n(2), failed: n(4), fresh: n(5), live: n(3), refused: n(6) },
  }
}

class Api {
  posts = [structuredClone(kept)] // the paid ones in the order of 付费精品
  red: string[] = [] // the lists that have a red dot
  asked: { what: string; body: any }[] = [] // every write
  keys = new Map<string, string>() // what was made by which key
  slow?: () => void // set: the next answer to a read of the post, or to a write, waits until this is called
  offline = false
  lose = false // the next write is done, and nobody hears of it
  set(...posts: Partial<Kept>[]) {
    this.posts = posts.map((p, i) => structuredClone({ ...kept, id: `${i + 1}`, ...p }))
  }

  get shelf() {
    return this.posts.filter(p => p.kind === 'paid' && kolPost(p).list === 'published')
  }

  write(what: string, body: any): [number, object?] {
    const [, id, last] = /^\w+ \/posts\/(\d+)(\/[\w-]+)?$/.exec(what) ?? []
    const post = this.posts.find(p => p.id === id), method = what.split(' ')[0]
    const no: [number, object] = [409, { error: { code: 'INVALID_STATE', message: '' } }]
    const upload = (token: string) => ({ url: 'https://upload.test/files/', token, max_bytes: 1, expires_at: '2036-01-01T00:00:00Z' })
    const uploads = (p: Kept) => p.draft!.image_urls.map((url, slot) => (url ? null : upload(`${p.version}:${slot}`)))
    if (what === 'POST /posts') {
      const { kind, media = null, folder_name = '', price = null } = body
      const made = this.posts.find(p => p.id === this.keys.get(body.key)) ?? { ...kept, id: '7', version: '700', kind, media, folder_name, price, videos: {},
        draft: { ...version(body.text), media_type: body.media_type } }
      if (!this.keys.has(body.key)) this.posts.push(made)
      this.keys.set(body.key, made.id)
      return [201, { post: kolPost(made), uploads: uploads(made) }]
    }
    if (what === 'PUT /paid-order') {
      const now = this.shelf.map(p => p.id)
      if ([...now].sort().join() !== [...body.post_ids].sort().join()) return no
      this.posts = [...body.post_ids.map((id: string) => this.posts.find(p => p.id === id)), ...this.posts.filter(p => !now.includes(p.id))]
      return [204]
    }
    if (!post) {
      const [, video, cover] = /^\w+ \/videos\/(\d+)(\/cover-upload)?$/.exec(what) ?? [], of = this.posts.find(p => video in p.videos)
      if (of && cover) return of.videos[video] === 6 ? no : [200, { upload: upload('cover') }]
      if (method === 'DELETE' && of) delete of.videos[video]
      return of ? [204] : [404, { error: { code: 'NOT_FOUND', message: '' } }]
    }
    if (last === '/videos') {
      if (post.sent_at) return no
      const video = this.keys.get(body.key) ?? `${20 + Object.keys(post.videos).length}`
      post.videos[video] ??= 1
      this.keys.set(body.key, video)
      return [201, { video: { id: video }, upload: post.videos[video] === 1 ? upload(video) : null }]
    }
    if (method === 'DELETE' && !last) return (this.posts = this.posts.filter(p => p !== post)), [204]
    if (method === 'PUT' && !last) {
      if (post.sent_at || body.from !== post.version) return no
      const urls = body.keep.map((n: number | null) => (n === null ? null : (post.draft ?? post.live)!.image_urls[n]))
      post.draft = { ...version(body.text, { status: urls.includes(null) ? 1 : 4, media_type: body.media_type, image_urls: urls, image_small_urls: urls }) }
      post.version = `${+post.version + 1}`
      return [200, { post: kolPost(post), uploads: uploads(post) }]
    }
    if (last === '/cover-upload') return [200, { upload: upload('front') }]
    if (method === 'PATCH') Object.assign(post, body)
    if (last === '/draft') post.draft = null
    if (last === '/hidden') post.hidden = body.hidden
    if (last === '/pinned') post.pinned = body.pinned
    if (last === '/sent') {
      if (body.sent && !post.sent_at && body.from !== post.version) return no
      post.sent_at = body.sent ? sentAt : null
    }
    return [200, kolPost(post)]
  }
}

const test = base.extend<{ api: Api }>({
  api: async ({ page }, use) => {
    const api = new Api(), problems: string[] = []
    page.on('pageerror', e => problems.push(e.message))
    page.on('console', m => m.text().includes('Content Security Policy') && problems.push(m.text()))
    page.on('dialog', d => problems.push(`${d.type()} ${d.message()}`)) // one of the browser's own
    await page.route('**/api/v1/kol/**', async route => {
      const { pathname, searchParams } = new URL(route.request().url()), path = pathname.replace('/api/v1/kol', ''), method = route.request().method()
      if (api.offline) return route.abort('internetdisconnected')
      const id = /^\/posts\/(\d+)/.exec(path)?.[1], post = api.posts.find(p => p.id === id)
      let answer: [number, object?]
      if (method !== 'GET') {
        const body = route.request().postDataJSON()
        api.asked.push({ what: `${method} ${path}`, body })
        answer = api.write(`${method} ${path}`, body)
        if (api.lose) return (api.lose = false), route.abort('connectionreset')
      } else if (path === '/me') {
        answer = [200, { id: '3', account: 'a', name: 'n', bio: '', avatar_url: null, fans_base: 0, fans: 0, find: 'https://find.test' }]
      } else if (path === '/posts/counts') {
        const count = (list: string) => ({ count: api.posts.filter(p => kolPost(p).list === list).length, red: api.red.includes(list) })
        answer = [200, { draft: count('draft'), waiting: count('waiting'), rejected: count('rejected'), published: count('published'), hidden: count('hidden') }]
      } else if (path === '/paid') {
        answer = [200, { items: api.shelf.map(kolPost) }]
      } else if (path === '/posts') {
        answer = [200, { items: api.posts.map(kolPost).filter(p => p.list === searchParams.get('list')), next_cursor: null }]
      } else if (post && path.endsWith('/videos')) {
        const items = Object.entries(post.videos).map(([id, status]) => ({ id, title: `视频${id}`, status, size_bytes: 1, duration_sec: null, cover_url: null,
          picture_url: post.media === 'picture' && [3, 5, 6].includes(status) ? `https://static.test/${id}#00` : null,
          created_at: '2026-01-01T00:00:00Z', reason: status === 6 ? '画面有水印' : null }))
        answer = [200, { items, next_cursor: null }]
      } else {
        answer = post ? [200, kolPost(post)] : [404, { error: { code: 'NOT_FOUND', message: '' } }]
      }
      const waits = method !== 'GET' ? !path.endsWith('/sent') : path === '/posts/counts' || (post && !path.endsWith('/videos'))
      if (api.slow && waits) await new Promise<void>(go => (api.slow = go))
      return route.fulfill({ status: answer[0], json: answer[1] })
    })
    for (const cdn of ['upload', 'static']) await page.route(`https://${cdn}.test/**`, route => route.abort())
    await page.addInitScript(() => localStorage.setItem('kol_token', 'mine'))
    await use(api)
    expect(problems).toEqual([])
  },
})

// A post is on the screen once its buttons are: a test holds back an answer of its own then.
async function open(page: Page, hash = '#/posts/1') {
  await page.goto(`/${hash}`)
  await expect(page.getByRole('button', { name: /^(取消)?置顶$/ }).first()).toBeEnabled()
}
const comeBack = 'document.dispatchEvent(new Event("visibilitychange"))' // to the tab: the page reads everything again
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })

// The next answer waits, once asked for by ask, until what this returns is called.
async function hold(api: Api, ask: () => Promise<unknown>) {
  const waits = (api.slow = () => {})
  await ask()
  await expect.poll(() => api.slow !== waits).toBe(true)
  const release = api.slow
  api.slow = undefined
  return release
}

test('Rule_LateAnswers_编辑框开着时别处存了新的一版_保存带的仍是打开时的版本_不会盖掉它', async ({ page, api }) => {
  await open(page)
  await button(page, '编辑').click()
  Object.assign(api.posts[0], { version: '200', draft: version('手机上刚改的') })
  await page.evaluate(comeBack)
  await expect(page.locator('section').getByText('手机上刚改的')).toBeAttached()
  await expect(page.locator('#form-text')).toHaveValue('旧的正文')
  await expect(page.locator('dialog').getByText('已刷新')).toBeHidden()
  await page.locator('#form-text').fill('电脑上改的')
  await button(page, '保存草稿').click()
  await expect(button(page, '刷新后再改')).toBeVisible()
  expect(api.asked).toMatchObject([{ what: 'PUT /posts/1', body: { from: '100', text: '电脑上改的' } }])
  expect(api.posts[0].draft!.text).toBe('手机上刚改的')
})

test('Rule_LateAnswers_提交之后才回来的旧应答_不会盖掉新的样子', async ({ page, api }) => {
  await open(page)
  const release = await hold(api, () => page.evaluate(comeBack))
  await button(page, '提交审核').click()
  await expect(button(page, '取消送审')).toBeVisible()
  const old = page.waitForResponse('**/api/v1/kol/posts/1')
  release()
  await old
  await page.waitForTimeout(100)
  await expect(button(page, '取消送审')).toBeVisible()
})

for (const [name, post, list, waits, back] of [
  ['新帖唯一的视频处理失败', {}, 'draft', '排队中', { videos: { 11: 4 }, sent_at: null }],
  ['新帖没通过', {}, 'draft', '排队中', { reason: '太糊', sent_at: null }],
  ['已发布的帖子新加的视频处理失败', { ...passed, videos: { 11: 3, 12: 2 } }, 'published', '处理中', { videos: { 11: 3, 12: 4 }, sent_at: null }],
  ['已发布的帖子修改没通过', { ...passed, draft: version('改过的') }, 'published', '修改待审核', { reason: '太糊', sent_at: null }],
] as const) {
  for (const where of ['列表', '帖子页']) {
    test(`Rule_LateAnswers_提交之后又退回来_${name}_${where}不再说在等审核`, async ({ page, api }) => {
      api.set(post)
      await open(page, where === '列表' ? `#/posts?list=${list}` : '#/posts/1')
      await button(page, '提交审核').click()
      await expect(page.getByText('已提交审核。')).toBeVisible()
      if (list === 'draft' && where === '列表') await page.getByRole('link', { name: '待审核' }).click()
      await expect(page.getByText(waits, { exact: true })).toBeVisible()
      await page.evaluate(comeBack)
      Object.assign(api.posts[0], back)
      await page.evaluate(comeBack)
      for (const gone of ['已提交审核。', '排队中', '修改待审核', '处理中']) await expect(page.locator('section').getByText(gone, { exact: true })).toBeHidden()
      if (where === '帖子页') await expect(button(page, '编辑')).toBeEnabled()
    })
  }
}

test('Rule_LateAnswers_读不到又读到了_视频都在_读的错误收回', async ({ page, api }) => {
  api.offline = true
  await page.goto('/#/posts/1')
  await expect(page.getByText('网络错误，请重试')).toBeVisible()
  api.offline = false
  await page.evaluate(comeBack)
  await expect(page.getByText('视频11')).toBeVisible()
  await expect(page.getByText('网络错误，请重试')).toBeHidden()
})

for (const [where, hash] of [['列表', '#/posts?list=draft'], ['帖子页', '#/posts/1']])
  test(`Rule_LateAnswers_操作没有成功_${where}读得到读不到都说着`, async ({ page, api }) => {
    const refused = page.getByText('没有提交：这条帖子刚有变化，请看一眼再提交。'), offline = page.getByText('网络错误，请重试')
    await open(page, hash)
    await page.evaluate(comeBack)
    const readAgain = async () => {
      const read = page.waitForResponse('**/posts/counts').catch(() => {}), readPost = page.waitForResponse('**/posts/1').catch(() => {})
      await page.evaluate(comeBack)
      await Promise.race([read, readPost])
      await page.evaluate(() => new Promise(done => setTimeout(done, 100))) // on the screen
    }
    api.offline = true // the reads after it fail too
    await button(page, '提交审核').click()
    await expect(offline).toBeVisible()
    api.offline = false
    await readAgain()
    await expect(offline).toBeVisible()
    api.posts[0].version = '200'
    await button(page, '提交审核').click()
    await expect(refused).toBeVisible()
    await readAgain()
    await expect(refused).toBeVisible()
  })

test('Rule_LateAnswers_页签上的数字没有读到_列表说着', async ({ page, api }) => {
  await open(page, '#/posts?list=draft')
  await page.route('**/posts/counts', route => route.abort())
  await page.evaluate(comeBack)
  await expect(page.getByText('网络错误，请重试')).toBeVisible()
})

test('Rule_LateAnswers_改名还没有回音时续传选错了文件_改名成功以后还说着_选对了收回', async ({ page, api }) => {
  api.set({ videos: { 11: 1 } })
  await open(page)
  await button(page, '改文件夹名字').click()
  await page.getByRole('dialog').getByRole('textbox').fill('冬天')
  const release = await hold(api, () => page.getByRole('dialog').getByRole('textbox').press('Enter'))
  const pick = (name: string, content: string) =>
    page.locator('label', { hasText: '续传' }).locator('input').setInputFiles({ name, mimeType: 'video/mp4', buffer: Buffer.from(content) })
  await pick('别的.mp4', 'xx')
  const wrong = page.getByText('「别的.mp4」不是原来的文件')
  await expect(wrong).toBeVisible()
  release()
  await expect(button(page, '置顶')).toBeEnabled() // the page shows what came of it
  await expect(wrong).toBeVisible()
  await pick('原来的.mp4', 'x')
  await expect(wrong).toBeHidden()
})

test('Rule_LateAnswers_保存还没有回音时_编辑框关不掉', async ({ page, api }) => {
  await open(page)
  await button(page, '编辑').click()
  await page.locator('#form-text').fill('改过的')
  const release = await hold(api, () => button(page, '保存草稿').click())
  await expect(button(page, '取消')).toBeDisabled()
  await page.locator('#form-text').press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(1) // and it does not ask either
  release()
  await expect(page.getByText('草稿已保存。')).toBeVisible()
})

test('Rule_LateAnswers_换列表时断网_不把上一个列表的帖子当成这一个的', async ({ page, api }) => {
  await open(page, '#/posts?list=draft')
  await expect(page.getByRole('link', { name: '旧的正文' })).toBeVisible()
  api.offline = true
  await page.getByRole('link', { name: '已发布' }).click()
  await expect(page.getByText('网络错误，请重试')).toBeVisible()
  await expect(page.getByRole('link', { name: '旧的正文' })).toBeHidden()
  api.offline = false
  await page.evaluate(comeBack)
  await expect(page.getByText('还没有已发布的帖子。')).toBeVisible()
})

const oneFilm = { name: 'a.mp4', mimeType: 'video/mp4', buffer: Buffer.from('a') }

test('Rule_LateAnswers_选完视频马上离开这一页_不会被带走', async ({ page, api }) => {
  await open(page)
  const release = await hold(api, () => page.locator('input[type=file][multiple]').setInputFiles(oneFilm))
  await page.goto('/#/posts?list=published')
  await expect(page.getByText('还没有已发布的帖子。')).toBeVisible()
  const read = page.waitForResponse('**/api/v1/kol/posts/1')
  release()
  await read
  await page.waitForTimeout(100)
  expect(page.url()).toContain('list=published')
})

test('Rule_LateAnswers_删除还没有回音就离开_不会被带走', async ({ page, api }) => {
  await open(page)
  await button(page, '删除').first().click()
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
  await open(page, '#/posts/1?tab=live')
  const counts = page.waitForResponse('**/api/v1/kol/posts/counts')
  release()
  await counts
  await page.waitForTimeout(100)
  expect(page.url()).toContain('/posts/1?tab=live')
})

const png = { name: 'b.png', mimeType: 'image/png', buffer: Buffer.from('b') }

test('1.2 帖子自己的图片上传断了：去掉它再保存就能提交；正在这一页上传：不能编辑也不能提交', async ({ page, api }) => {
  api.set({ draft: pictures(1, null) })
  await open(page)
  await expect(page.getByText('1 张图片没传完，点“编辑”重新选。')).toBeVisible()
  await expect(button(page, '提交审核')).toBeDisabled()
  await button(page, '编辑').click()
  await button(page, '移除第 1 个').click()
  await page.getByLabel('纯文字').check()
  await button(page, '保存草稿').click()
  await expect(button(page, '提交审核')).toBeEnabled()

  await button(page, '编辑').click()
  await page.getByLabel('图片（1–9 张').check()
  await page.locator('dialog input[type=file]').setInputFiles(png)
  await button(page, '保存草稿').click()
  await expect(page.getByText('图片上传中 0%，传完才能编辑和提交。')).toBeVisible()
  await expect(button(page, '编辑')).toBeDisabled()
  await expect(button(page, '提交审核')).toBeDisabled()
})

test('1.3 9 张图坏了 1 张：只重选坏的那张，另外几张留用', async ({ page, api }) => {
  api.set({ draft: pictures(3, 'https://static.test/a#00', null, 'https://static.test/c#00') })
  await open(page)
  await expect(page.getByText('图片处理失败', { exact: true })).toHaveCSS('color', red)
  await expect(button(page, '提交审核')).toBeDisabled()
  await expect(page.getByText('1 张图片没传好，点“编辑”重新选。')).toBeVisible()
  await button(page, '编辑').click()
  await expect(page.getByText('没传好重新选')).toHaveCount(1)
  await page.locator('dialog figure input[type=file]').setInputFiles(png)
  const up = page.waitForRequest('https://upload.test/files/')
  await button(page, '保存草稿').click()
  expect(api.asked).toMatchObject([{ what: 'PUT /posts/1', body: { from: '100', keep: [0, null, 2] } }])
  expect(Buffer.from((await up).headers()['upload-metadata'].split(' ')[1], 'base64').toString()).toBe('101:1') // the token of the second place
})

test('1.4 视频正在上传：蓝色「待提交」，等它传完或删掉才能提交', async ({ page, api }) => {
  await open(page)
  await page.locator('input[type=file][multiple]').setInputFiles(oneFilm)
  await expect(page.locator('tr:has(progress)').getByText('待提交', { exact: true })).toHaveCSS('color', blue)
  await expect(page.getByText('有视频还没传完：传完它，或者删掉它，才能提交。')).toBeVisible()
  await expect(button(page, '提交审核')).toBeDisabled()
  expect(api.asked).toMatchObject([{ what: 'POST /posts/1/videos', body: { title: 'a.mp4', size_bytes: 1 } }])
})

for (const lose of [false, true]) {
  test(`1.8 删掉正在上传的视频、整条草稿${lose ? '，没等到回音' : ''}：不再往上传`, async ({ page, api }) => {
    await open(page)
    for (const deleted of [page.locator('tr:has(progress)'), page.locator('.head')]) {
      await page.locator('input[type=file][multiple]').setInputFiles(oneFilm)
      await expect(button(page, '提交审核')).toBeDisabled()
      await deleted.getByRole('button', { name: '删除' }).click()
      api.lose = lose
      await page.getByRole('dialog').getByRole('button', { name: '删除' }).click()
      await expect(page.locator('progress')).toBeHidden()
      if (lose) await expect(page.locator('.err').getByText(/^网络错误，请重试|内容已删除或已更新$/)).toBeVisible()
      if (api.posts.length) await expect(button(page, '提交审核')).toBeEnabled()
      await page.reload() // no question whether to leave, which there is as long as something is being uploaded
    }
    expect(api.posts).toEqual([])
  })
}

test('Rule_LateAnswers_换封面时视频刚被判了不通过_说明没有换_视频到未通过里', async ({ page, api }) => {
  api.set({ ...passed, videos: { 11: 3, 12: 3 } })
  await open(page)
  api.posts[0].videos[11] = 6
  await page.locator('tr', { hasText: '视频11' }).locator('input[type=file]').setInputFiles({ name: 'a.png', mimeType: 'image/png', buffer: Buffer.from('x') })
  await expect(page.getByText('没有换封面：这个视频刚有变化。')).toBeVisible()
  await expect(page.locator('.tabs a', { hasText: '未通过' })).toHaveText('未通过1')
})

test('1.9 两个页面都改了：后点的保存不成功，打的字留着，刷新后再改', async ({ page, api }) => {
  for (const post of [{}, { ...passed, draft: version('旧的正文') }]) {
    api.set(post)
    api.asked = []
    await open(page)
    await page.reload()
    await button(page, '编辑').click()
    await page.locator('#form-text').fill('这一页改的')
    Object.assign(api.posts[0], { version: '200', draft: { ...pictures(4, 'https://static.test/a#00', 'https://static.test/b#00'), text: '另一页先存的' } })
    await button(page, '保存草稿').click()
    await expect(page.getByText('没有成功：这条帖子在别处改过')).toBeVisible()
    await expect(page.locator('#form-text')).toHaveValue('这一页改的')
    await button(page, '刷新后再改').click()
    await expect(page.locator('dialog').getByText('另一页先存的')).toBeVisible()
    await expect(page.locator('#form-text')).toHaveValue('这一页改的')
    await button(page, '保存草稿').click()
    await expect(page.getByText('草稿已保存。')).toBeVisible()
    expect(api.asked.map(a => a.body)).toEqual([
      { from: '100', text: '这一页改的', media_type: 0, keep: [] }, { from: '200', text: '这一页改的', media_type: 1, keep: [0, 1] },
    ])
  }
})

test('1.10 保存在先：另一页的提交不成功，刷新成刚保存的内容，再点一次才提交', async ({ page, api }) => {
  await open(page)
  Object.assign(api.posts[0], { version: '200', draft: version('另一页先存的') })
  await button(page, '提交审核').click()
  await expect(page.getByText('没有提交：这条帖子刚有变化')).toBeVisible()
  await expect(page.getByText('另一页先存的')).toBeVisible()
  expect(api.posts[0].sent_at).toBeNull()
  await button(page, '提交审核').click()
  await expect(button(page, '取消送审')).toBeVisible()
  expect(api.asked.map(a => a.body.from)).toEqual(['100', '200'])
})

test('1.10 提交在先：另一页的保存不成功，打的字留着，取消送审之后才能存', async ({ page, api }) => {
  await open(page)
  await button(page, '编辑').click()
  await page.locator('#form-text').fill('这一页改的')
  api.posts[0].sent_at = sentAt
  await button(page, '保存草稿').click()
  await button(page, '刷新后再改').click()
  await expect(page.getByText('这条帖子正在等审核，要改先取消送审。')).toBeVisible()
  await expect(button(page, '保存草稿')).toBeDisabled()
  await page.getByRole('dialog').getByRole('button', { name: '取消送审' }).click()
  await expect(page.locator('#form-text')).toHaveValue('这一页改的')
  await button(page, '保存草稿').click()
  await expect(page.getByText('草稿已保存。')).toBeVisible()
  expect(api.posts[0].draft!.text).toBe('这一页改的')
})

test('2.10 保存新帖、传视频时没等到回音，再来一次：只有一条帖子、一个视频', async ({ page, api }) => {
  await page.goto('/#/posts')
  await button(page, '发帖').click()
  await page.locator('#form-text').fill('新的')
  await page.locator('#form-folder').fill('秋天')
  api.lose = true
  await button(page, '保存草稿').click()
  await expect(page.getByText('不会存成两条')).toBeVisible()
  await expect(page.locator('#form-text')).toBeDisabled() // the same again, or what he changed now would be lost
  await button(page, '保存草稿').click()
  await expect(page.getByText('草稿已保存。')).toBeVisible()
  expect(api.posts).toHaveLength(2)

  await open(page, '#/posts/7')
  api.lose = true
  await page.locator('input[type=file][multiple]').setInputFiles([oneFilm, { ...oneFilm, name: 'b.mp4' }])
  await expect(page.getByText('「a.mp4」没有传上去')).toBeVisible()
  await button(page, '重试').click()
  await expect(page.getByText('没有传上去')).toBeHidden()
  expect(Object.values(api.posts[1].videos)).toEqual([1, 1])
  const keys = api.asked.map(a => a.body.key)
  for (const key of keys) expect(key).toMatch(/^[0-9a-f]{32}$/)
  expect([keys[1], keys[4]]).toEqual([keys[0], keys[2]])
  expect(new Set(keys).size).toBe(3)
})

test('6.1 有修改版也有线上版：两个按钮切换，再保存一次修改版换成新的', async ({ page, api }) => {
  api.set({ ...passed, draft: version('改过的') })
  await open(page)
  await expect(page.locator('.words')).toHaveText('改过的')
  await button(page, '线上版（用户看到的）').click()
  await expect(page.locator('.words')).toHaveText('线上的正文')
  Object.assign(api.posts[0], { version: '200', draft: version('又改过的') })
  await page.evaluate(comeBack)
  await expect(page.locator('.words')).toHaveText('又改过的')
  api.posts[0].draft = null
  await page.evaluate(comeBack)
  await expect(page.locator('.words')).toHaveText('线上的正文')
  await expect(button(page, '修改版（未上线）')).toBeHidden()
})

const red = 'rgb(181, 51, 51)', blue = 'rgb(49, 102, 173)', green = 'rgb(26, 122, 76)', black = 'rgb(31, 30, 29)'
type Lines = [text: string, colour: string][]

// Every line of a cell, and nothing else.
async function reads(page: Page, row: number, cell: string, lines: Lines) {
  const found = page.locator('tr:has(td)').nth(row).locator(`td.${cell} > div`)
  await expect(found).toHaveText(lines.map(([text]) => text))
  for (const [i, [, colour]] of lines.entries()) await expect(found.nth(i).locator('a').or(found.nth(i)).last()).toHaveCSS('color', colour)
}

test('13.2 状态一栏', async ({ page, api }) => {
  const all: [list: string, post: Partial<Kept>, lines: Lines][] = [
    ['draft', {}, [['草稿', black]]],
    ['draft', { draft: pictures(1, null) }, [['草稿', black]]],
    ['draft', { draft: pictures(3, null) }, [['草稿', black], ['图片处理失败', red]]],
    ['draft', { draft: film(3) }, [['草稿', black], ['短片处理失败', red]]],
    ['draft', { videos: { 11: 4 } }, [['草稿', black]]],
    ['waiting', { sent_at: sentAt }, [['待审核', green], ['排队中', green]]],
    ['waiting', { sent_at: sentAt, reason: '太糊' }, [['待审核', green], ['排队中', green]]],
    ['waiting', { sent_at: sentAt, videos: { 11: 2 } }, [['待审核', green], ['处理中', green]]],
    ['waiting', { sent_at: sentAt, videos: { 11: 4 } }, [['待审核', green], ['处理中', green]]],
    ['waiting', { sent_at: sentAt, draft: pictures(3, null) }, [['待审核', green], ['处理中', green]]],
    ['waiting', { ...passed, sent_at: sentAt, down_reason: '有广告' }, [['待审核', green], ['已下架：有广告', red], ['排队中', green]]],
    ['rejected', { reason: '太糊' }, [['未通过：太糊', red]]],
    ['rejected', { ...passed, down_reason: '有广告' }, [['已下架：有广告', red]]],
    ['rejected', { ...passed, down_reason: '有广告', reason: '太糊' }, [['已下架：有广告', red], ['未通过：太糊', red]]],
    ['rejected', { reason: '太糊', draft: pictures(3, null) }, [['未通过：太糊', red], ['图片处理失败', red]]],
    ['published', passed, [['已发布', black]]],
    ['published', { ...passed, videos: { 11: 5 } }, [['已发布', black]]],
    ['published', { ...passed, draft: version('改过的') }, [['已发布', black], ['有未提交的修改', blue]]],
    ['published', { ...passed, draft: version('改过的'), sent_at: sentAt, reason: '太糊' }, [['已发布', black], ['修改待审核', green]]],
    ['published', { ...passed, draft: film(2), sent_at: sentAt }, [['已发布', black], ['处理中', green]]],
    ['published', { ...passed, draft: version('改过的'), reason: '太糊' }, [['已发布', black], ['修改未通过：太糊', red]]],
    ['published', { ...passed, draft: film(3) }, [['已发布', black], ['短片处理失败', red]]],
    ['hidden', { ...passed, hidden: true }, [['已隐藏', black]]],
    ['hidden', { ...passed, hidden: true, draft: version('改过的'), sent_at: sentAt }, [['已隐藏', black], ['修改待审核', green]]],
  ]
  for (const list of new Set(all.map(([list]) => list))) {
    const here = all.filter(row => row[0] === list)
    api.set(...here.map(row => row[1]))
    await open(page, `#/posts?list=${list}`)
    for (const [i, [, post, lines]] of here.entries()) await reads(page, i, 'state', post.grade ? [...lines, ['等级：人上人', black]] : lines)
  }
})

test('13.3 文件夹一栏，和帖子页的五个页签', async ({ page, api }) => {
  const videos = { 1: 3, 2: 3, 3: 3, 4: 3, 5: 5, 6: 4 } // the example of the list
  api.set({ ...passed, videos }, { ...passed, videos: { ...videos, 7: 1, 8: 2, 9: 6 } }, { ...passed, videos: {} })
  await open(page, '#/posts?list=published')
  await reads(page, 0, 'folder', [['已通过 4', black], ['待提交 1', blue], ['处理失败 1', red]])
  await reads(page, 1, 'folder', [['已通过 4', black], ['待提交 3', blue], ['未通过 1', red], ['处理失败 1', red]])
  await reads(page, 2, 'folder', [])

  api.set({ ...passed, videos, sent_at: sentAt })
  await page.evaluate(comeBack)
  await reads(page, 0, 'folder', [['已通过 4', black], ['待审核 1', green], ['处理失败 1', red]])
  api.set({ ...passed, videos: { 1: 3, 9: 6 }, down_reason: '有广告' }) // still black
  await open(page, '#/posts?list=rejected')
  await reads(page, 0, 'folder', [['已通过 1', black], ['未通过 1', red]])
  await page.getByRole('link', { name: '未通过 1' }).last().click()
  await expect(page.locator('td').getByText('画面有水印')).toHaveCSS('color', red)

  api.set({ ...passed, videos: { ...videos, 7: 1, 8: 2, 9: 6 } })
  const row = page.locator('td.narrow > div:first-child')
  await page.goto('/#/posts/1?tab=todo')
  await page.reload()
  await expect(row).toHaveText(['待提交', '待提交', '待提交（处理中）'])
  for (const div of await row.all()) await expect(div).toHaveCSS('color', blue)
  await expect(page.locator('.tabs a')).toHaveText(['已通过4', '待提交3', '待审核', '未通过1', '处理失败1'])
  api.set({ ...passed, videos: { 5: 5, 8: 2 }, sent_at: sentAt })
  await page.goto('/#/posts/1?tab=waiting')
  await page.reload()
  await expect(row).toHaveText(['待审核', '待审核（处理中）'])
  for (const div of await row.all()) await expect(div).toHaveCSS('color', green)
})

test('13.4 页签红点：五个都照服务器说的亮，点开看过不灭', async ({ page, api }) => {
  await open(page, '#/posts?list=draft')
  const dots = page.locator('.tabs a:has(i)')
  await expect(dots).toHaveCount(0)
  api.red = ['draft', 'waiting', 'rejected', 'published', 'hidden']
  await page.evaluate(comeBack)
  await expect(dots).toHaveText(['草稿1', '待审核', '未通过', '已发布', '已隐藏'])
  for (const name of ['未通过', '草稿']) await page.locator('.tabs').getByRole('link', { name }).click()
  await expect(dots).toHaveCount(5)
  api.set({ videos: { 11: 4 } }) // it does not work it out by itself
  api.red = ['hidden']
  await page.evaluate(comeBack)
  await expect(dots).toHaveText(['已隐藏'])
})

// The buttons of the post, the same in the list and on its page; [name]: grey. And those of its videos, tab by tab.
async function offers(page: Page, api: Api, post: Partial<Kept>, list: string, buttons: string[], videos: Record<string, string[]> = {}) {
  api.set(post)
  const names = (under: string) => page.locator(under).evaluateAll(all => all.map(b => ((b as HTMLButtonElement).disabled ? `[${b.textContent}]` : b.textContent!.trim())))
  for (const [hash, under] of [[`#/posts?list=${list}`, 'td.actions button'], ['#/posts/1', '.head .end button']]) {
    await page.goto(`/${hash}`)
    await page.reload()
    await expect.poll(() => names(under), `${list} ${hash}`).toEqual(buttons)
  }
  for (const [tab, wanted] of Object.entries(videos)) {
    await page.locator('section > .tabs').getByRole('link', { name: tab }).click()
    await expect.poll(() => names('td.actions > *'), tab).toEqual(wanted)
  }
}
const all = ['播放', '封面', '改名', '删除'], five = { 11: 3, 12: 5, 13: 6, 14: 4 }

test('13.5 没上过线的帖子在【草稿】【未通过】里能做什么', async ({ page, api }) => {
  const mine = { '待提交': all, '未通过': ['播放', '删除'], '处理失败': ['删除'] }
  await offers(page, api, { videos: { 12: 5, 13: 6, 14: 4 } }, 'draft', ['提交审核', '编辑', '置顶', '删除'], mine)
  await expect(page.locator('label.btn', { hasText: '上传视频' })).not.toHaveClass(/off/)
  await expect(button(page, '改文件夹名字')).toBeEnabled()
  await offers(page, api, { videos: { 12: 5 }, reason: '太糊' }, 'rejected', ['提交审核', '编辑', '置顶', '删除'])
  await button(page, '编辑').click()
  await expect(button(page, '放弃修改')).toBeHidden() // there is nothing to go back to

  for (const [post, why] of [
    [{ videos: {} }, '至少要有 1 个视频'], [{ videos: { 13: 6, 14: 4 } }, '至少要有 1 个视频'],
    [{ videos: { 11: 1 } }, '有视频还没传完'], [{ draft: pictures(1, null) }, '1 张图片没传完'],
  ] as const) {
    await offers(page, api, post, 'draft', ['[提交审核]', '编辑', '置顶', '删除'])
    await expect(page.locator('.post').getByText(why)).toBeVisible()
    await page.goto('/#/posts?list=draft')
    await expect(page.locator('td.actions').getByText(why)).toBeVisible()
  }
  await offers(page, api, { videos: { 12: 2 } }, 'draft', ['提交审核', '编辑', '置顶', '删除']) // that is up to us
  await offers(page, api, { draft: film(2) }, 'draft', ['提交审核', '[编辑]', '置顶', '删除'])
})

test('13.6 帖子等审核时能做什么', async ({ page, api }) => {
  const waiting = { sent_at: sentAt, videos: five }, mine = { '已通过': all, '待审核': ['播放', '封面', '改名'], '未通过': ['播放', '删除'], '处理失败': ['删除'] }
  await offers(page, api, waiting, 'waiting', ['取消送审', '置顶'], mine)
  await expect(page.locator('label.btn', { hasText: '上传视频' })).toHaveClass(/off/)
  await expect(button(page, '改文件夹名字')).toBeEnabled()
  await offers(page, api, { ...passed, ...waiting }, 'published', ['取消送审', '置顶', '隐藏'], mine)
  await offers(page, api, { ...passed, ...waiting, hidden: true, pinned: true }, 'hidden', ['取消送审', '取消置顶', '取消隐藏'], mine)
  await offers(page, api, { ...passed, ...waiting, down_reason: '有广告' }, 'waiting', ['取消送审', '置顶', '隐藏'], mine)
  await button(page, '隐藏').click()
  await expect(button(page, '取消隐藏')).toBeEnabled()
  await button(page, '取消送审').click()
  await expect(button(page, '提交审核')).toBeEnabled()
  expect(api.asked.map(a => a.what)).toEqual(['PUT /posts/1/hidden', 'PUT /posts/1/sent'])
})

test('13.7 上过线的、不在等审核的帖子能做什么', async ({ page, api }) => {
  const mine = { '已通过': all, '待提交': all, '未通过': ['播放', '删除'], '处理失败': ['删除'] }
  await offers(page, api, { ...passed, videos: five }, 'published', ['提交审核', '编辑', '置顶', '隐藏'], mine)
  for (const videos of [{ 11: 3 }, { 11: 3, 13: 6, 14: 4 }, {}] as Kept['videos'][]) { // nothing to send in
    await offers(page, api, { ...passed, videos }, 'published', ['编辑', '置顶', '隐藏'])
    await offers(page, api, { ...passed, videos, hidden: true }, 'hidden', ['编辑', '置顶', '取消隐藏'])
  }
  await offers(page, api, { ...passed, videos: { 11: 3, 12: 1 } }, 'published', ['[提交审核]', '编辑', '置顶', '隐藏'])
  await offers(page, api, { ...passed, videos: {}, draft: version('改过的') }, 'published', ['提交审核', '编辑', '置顶', '隐藏']) // no video at all
  await offers(page, api, { ...passed, down_reason: '有广告' }, 'rejected', ['提交审核', '编辑', '置顶', '隐藏']) // just as it is
  await offers(page, api, { ...passed, draft: version('改过的') }, 'published', ['提交审核', '编辑', '置顶', '隐藏'])
  await button(page, '编辑').click()
  await button(page, '放弃修改').click()
  await page.getByRole('dialog', { name: '放弃修改？' }).getByRole('button', { name: '放弃修改' }).click()
  await expect(page.getByText('已放弃修改。')).toBeVisible()
  expect(api.asked.map(a => a.what)).toEqual(['DELETE /posts/1/draft'])
  await expect(page.locator('.words')).toHaveText('线上的正文')
})

const field = (page: Page, name: string) => page.getByRole('dialog').getByLabel(name)

test('AC131_发资源帖和付费帖_付费帖有标题金额和里面放什么', async ({ page, api }) => {
  api.set()
  await page.goto('/#/posts')
  await button(page, '发帖').click()
  await expect(field(page, '资源帖')).toBeChecked()
  await field(page, '正文').last().fill('免费的')
  await field(page, '文件夹名字').fill('秋天')
  await expect(field(page, '金额（元）')).toHaveCount(0)
  await button(page, '保存草稿').click()
  await expect(page.getByText('下一步：点文件夹名字，上传视频。')).toBeVisible()

  api.set()
  await button(page, '发帖').click()
  await field(page, '付费帖').check()
  await field(page, '正文').last().fill('要买的')
  await button(page, '保存草稿').click()
  await expect(page.getByText('请输入标题')).toBeVisible()
  await field(page, '标题').fill('写真集')
  for (const wrong of ['', '0', '1.5', '免费', '-1']) {
    await field(page, '金额（元）').fill(wrong)
    await button(page, '保存草稿').click()
    await expect(page.getByText('金额是 1 到 9999 的整数')).toBeVisible()
  }
  await field(page, '金额（元）').fill('50')
  await field(page, '图片').last().check()
  await button(page, '保存草稿').click()
  await expect(page.getByText('下一步：点标题，上传图片。')).toBeVisible()
  expect(api.asked.map(a => a.body)).toEqual([
    { key: expect.any(String), text: '免费的', media_type: 0, media_count: 0, kind: 'resource', folder_name: '秋天', media: 'video' },
    { key: expect.any(String), text: '要买的', media_type: 0, media_count: 0, kind: 'paid', folder_name: '写真集', media: 'picture', price: 50 },
  ])
  await expect(page.locator('td .kind')).toHaveText('付费帖')
  await expect(page.locator('td.folder')).toContainText('写真集¥50')
  await expect(page.locator('td.actions').getByText('至少要有 1 张图片')).toBeVisible()
  // The kind stays: the form of a post that is there does not ask for it.
  await button(page, '编辑').click()
  await expect(field(page, '付费帖')).toHaveCount(0)
})

test('AC131_发普通帖_没有文件夹_写好正文就能提交', async ({ page, api }) => {
  api.set()
  await page.goto('/#/posts')
  await button(page, '发帖').click()
  await field(page, '普通帖').check()
  await expect(field(page, '文件夹名字')).toHaveCount(0)
  await field(page, '正文').last().fill('只是说说')
  await button(page, '保存草稿').click()
  await expect(page.getByText('草稿已保存，可以提交审核了。')).toBeVisible()
  expect(api.asked[0].body).toEqual({ key: expect.any(String), text: '只是说说', media_type: 0, media_count: 0, kind: 'plain' })
  await expect(page.locator('td.folder')).toHaveText('没有文件夹')
  await button(page, '提交审核').click()
  await expect(page.getByText('已提交审核。')).toBeVisible()

  api.set({ ...plain, live: version('线上的正文'), draft: null, grade: 3 })
  await open(page)
  await expect(page.getByText('普通帖没有文件夹。')).toBeVisible()
  await expect(page.locator('.tabs, .folder, input[type=file]')).toHaveCount(0)
  await expect(page.locator('.head .end button')).toHaveText(['编辑', '置顶', '隐藏'])
})

test('AC131_改金额和标题_马上生效_金额只收1到9999的整数', async ({ page, api }) => {
  api.set({ ...passed, ...paid })
  await open(page)
  await expect(page.locator('.folder h3')).toHaveText(['夏天', '¥50'])
  await button(page, '改金额').click()
  const price = page.getByRole('dialog').getByRole('textbox')
  for (const wrong of ['0', '10.5', '八十']) {
    await price.fill(wrong)
    await price.press('Enter')
    await expect(page.getByText('金额是 1 到 9999 的整数')).toBeVisible()
    await price.fill('')
  }
  await price.fill('80')
  await price.press('Enter')
  await expect(page.getByText('金额已改为 ¥80。')).toBeVisible()
  await expect(page.locator('.folder h3')).toHaveText(['夏天', '¥80'])
  await button(page, '改标题').click()
  await page.getByRole('dialog').getByRole('textbox').fill('盛夏')
  await page.getByRole('dialog').getByRole('textbox').press('Enter')
  await expect(page.locator('.folder h3')).toHaveText(['盛夏', '¥80'])
  expect(api.asked).toEqual([{ what: 'PATCH /posts/1', body: { price: 80 } }, { what: 'PATCH /posts/1', body: { folder_name: '盛夏' } }])
})

test('AC131_图片文件夹_只收图片_说的都是图片_一张张的没有封面和名字', async ({ page, api }) => {
  api.set({ ...paid, media: 'picture', videos: { 11: 5, 12: 1, 13: 4 } })
  await open(page, '#/posts/1?tab=failed')
  await expect(page.locator('td.actions > *')).toHaveText(['删除'])
  await open(page, '#/posts/1?tab=todo')
  await expect(page.locator('td.actions').first().locator('> *')).toHaveText(['看大图', '删除'])
  await expect(page.locator('td.narrow').nth(2)).toHaveText('待提交上传未完成删除后重新上传') // no 续传
  const add = page.locator('label.btn', { hasText: '上传图片' }).locator('input')
  await expect(add).toHaveAttribute('accept', 'image/jpeg,image/png,image/webp,image/heic,.heic')
  await add.setInputFiles({ ...png, buffer: Buffer.alloc(20 * 1024 * 1024 + 1) })
  await expect(page.getByText('「b.png」超过 20MB，未上传')).toBeVisible()
  await add.setInputFiles(png)
  await expect(page.getByText('有图片还没传完')).toBeVisible()
  expect(api.asked).toMatchObject([{ what: 'POST /posts/1/videos', body: { title: 'b.png', size_bytes: 1 } }])
})

test('14.6 图片传完就是待提交_没有处理中_能看大图', async ({ page, api }) => {
  api.set({ ...paid, media: 'picture', videos: {} })
  await open(page)
  const headers = { 'Access-Control-Allow-Origin': '*', 'Access-Control-Expose-Headers': '*', 'Tus-Resumable': '1.0.0' }
  await page.route('https://upload.test/**', route => {
    if (route.request().method() === 'POST') return route.fulfill({ status: 201, headers: { ...headers, Location: 'https://upload.test/files/1' } })
    api.offline = true // the page has to know by itself
    api.posts[0].videos = { 20: 5 }
    return route.fulfill({ status: 204, headers: { ...headers, 'Upload-Offset': '1' } })
  })
  await page.locator('input[type=file][multiple]').setInputFiles(png)
  await expect(page.locator('td.narrow').first()).toHaveText('待提交')
  await expect(page.locator('td.actions > *')).toHaveText(['删除'])
  api.offline = false
  await page.reload()
  await expect(page.locator('td.narrow').first()).toHaveText('待提交')
  await expect(page.locator('td.actions > *')).toHaveText(['看大图', '删除'])
})

for (const [media, file, resumable] of [['video', oneFilm, 1], ['picture', png, 0]] as const)
  test(`14.6 传到一半关掉页面：${media === 'video' ? '视频留着续传的记录' : '图片不续传，不留记录'}`, async ({ page, api }) => {
    api.set({ ...paid, media })
    await open(page)
    const headers = { 'Access-Control-Allow-Origin': '*', 'Access-Control-Expose-Headers': '*', 'Tus-Resumable': '1.0.0' }
    await page.route('https://upload.test/**', route => (route.request().method() === 'POST'
      ? route.fulfill({ status: 201, headers: { ...headers, Location: 'https://upload.test/files/1' } }) : route.abort()))
    const half = page.waitForRequest(r => r.url() === 'https://upload.test/files/1')
    await page.locator('input[type=file][multiple]').setInputFiles(file)
    await half
    expect(await page.evaluate(() => Object.keys(localStorage).filter(k => k.startsWith('tus::')).length)).toBe(resumable)
  })

test('AC11_删除已通过的视频_付费帖写着买过的也看不到', async ({ page, api }) => {
  for (const [post, words] of [[{}, '保存过这个文件夹的用户也将看不到。'], [paid, '花钱买过的用户也将看不到。']] as const) {
    api.set({ ...passed, ...post })
    await page.goto('/#/posts/1?tab=live')
    await page.reload()
    await page.locator('td.actions').getByRole('button', { name: '删除' }).click()
    await expect(page.getByRole('dialog')).toContainText(words)
    await button(page, '取消').click()
  }
})

test('AC142_给文件夹换封面', async ({ page, api }) => {
  api.set(passed)
  await open(page)
  const up = page.waitForRequest('https://upload.test/files/')
  await page.locator('label.btn', { hasText: '换封面' }).locator('input').setInputFiles(png)
  expect(Buffer.from((await up).headers()['upload-metadata'].split(' ')[1], 'base64').toString()).toBe('front')
  expect(api.asked.map(a => a.what)).toEqual(['POST /posts/1/cover-upload'])
})

test('AC145_写着等级_有三个等级的说明', async ({ page, api }) => {
  api.set(...[1, 2, 3].map(grade => ({ ...passed, grade })))
  await open(page, '#/posts?list=published')
  await expect(page.locator('td.state')).toHaveText(['已发布等级：顶级', '已发布等级：人上人', '已发布等级：NPC'])
  await expect(page.locator('.rules')).toHaveText('等级由审核员定：顶级进推荐，排序再加 12 小时，还有【顶级】标签人上人进推荐NPC不进推荐，只在【关注】和你的主页里')
  await open(page, '#/posts/1')
  await expect(page.getByText('等级：顶级')).toBeVisible()
})

test('AC144_付费精品_只有已发布的付费帖_拖动排序_松手就存', async ({ page, api }) => {
  const names = page.locator('.sortlist .title')
  api.set({ ...passed, ...paid, folder_name: '甲' }, passed, { ...passed, ...paid, folder_name: '乙' }, { ...passed, ...paid, hidden: true }, { ...passed, ...paid, folder_name: '丙', price: 9 }, paid)
  await page.goto('/#/paid')
  await expect(names).toHaveText(['甲', '乙', '丙'])
  await expect(page.locator('.sortlist li').last()).toContainText('1 个视频¥9')
  // Below the last one, with the mouse: half a row further than its middle.
  const drag = async (from: number, to: number) => {
    const handle = (await page.locator('.handle').nth(from).boundingBox())!, row = (await page.locator('.sortlist li').nth(to).boundingBox())!
    await page.mouse.move(handle.x + 5, handle.y + 5)
    await page.mouse.down()
    await page.mouse.move(handle.x + 5, row.y + row.height * (to > from ? .9 : .1), { steps: 5 })
    await page.mouse.up()
  }
  await drag(0, 2)
  await expect(page.getByText('顺序已保存，用户现在看到的就是这个顺序。')).toBeVisible()
  await expect(names).toHaveText(['乙', '丙', '甲'])
  expect(api.asked).toEqual([{ what: 'PUT /paid-order', body: { post_ids: ['3', '5', '1'] } }])
  await page.reload()
  await expect(names).toHaveText(['乙', '丙', '甲'])

  // Nothing gets through: the old order stands there again.
  api.offline = true
  await drag(2, 0)
  await expect(page.locator('p.err')).toBeVisible()
  await expect(names).toHaveText(['乙', '丙', '甲'])
  api.offline = false

  // Taken down while he was elsewhere, and put back.
  api.posts.find(p => p.id === '5')!.down_reason = '有广告'
  await page.evaluate(comeBack)
  await expect(names).toHaveText(['乙', '甲'])
  api.posts.find(p => p.id === '5')!.down_reason = null
  await page.evaluate(comeBack)
  await expect(names).toHaveText(['乙', '丙', '甲'])

  // 17.8: another one goes online meanwhile.
  api.posts.find(p => p.id === '4')!.hidden = false
  await drag(2, 0)
  await expect(page.getByText('已发布的付费帖有变化，已刷新，请重新调整。')).toBeVisible()
  await expect(names).toHaveText(['乙', '丙', '甲', '夏天'])
})
