import type { Locator } from '@playwright/test'
import { away, frozen, stay } from '../../e2e-away'
import { picture } from '../../e2e-picture'
import { back, clip, expect, gate, heard, images, kol, open, posts, settled, tell, test, texts, watchMemory, words, type Api } from './page'

const film = (v: Locator) => v.evaluate((v: HTMLVideoElement) => ({ paused: v.paused, muted: v.muted, loop: v.loop, at: v.currentTime }))
async function playing(v: Locator) {
  const { at } = await film(v)
  await expect.poll(async () => (await film(v)).at).toBeGreaterThan(at + 0.2)
}
const poster = (v: Locator) => expect.poll(() => v.evaluate(async (v: HTMLVideoElement) => {
  const i = new Image()
  i.src = v.poster
  await i.decode()
  return i.naturalWidth
})).toBe(360)
const box = (l: Locator) => l.evaluate(e => {
  const { left, top, right, bottom, width, height } = e.getBoundingClientRect()
  return { left, top, right, bottom, width, height }
})

test('AC48_推荐是全部帖子_关注只有已关注的_都按时间_翻到底不重复', async ({ page, app, api }) => {
  const a = kol('山野厨房'), b = kol('猫片研究所')
  api.posts = Array.from({ length: 45 }, (_, i) => words(i % 2 ? b : a, `第 ${45 - i} 条`))
  api.followed = [b]
  const toTheEnd = () => expect(async () => {
    await app.locator('.posts:not(.off)').evaluate(e => e.scrollTo(0, e.scrollHeight))
    await expect(app.locator('.posts:not(.off)')).toContainText('没有更多了', { timeout: 200 })
  }).toPass()
  await open(page)
  await toTheEnd()
  await expect(texts(app)).toHaveText(api.posts.map(p => p.text))

  await app.getByRole('tab', { name: '关注' }).click()
  await toTheEnd()
  await expect(texts(app)).toHaveText(api.posts.filter(p => p.kol === b).map(p => p.text))
})

test('AC48_发布时间在名字下面_今天昨天和更早', async ({ page, app, api }) => {
  await page.clock.setFixedTime('2026-03-10T00:30:00+08:00')
  const a = kol('山野厨房')
  api.posts = [
    ['2026-03-10T00:05:59+08:00', '今天 00:05'], ['2026-03-09T23:59:00+08:00', '昨天 23:59'], ['2026-03-09T00:00:00+08:00', '昨天 00:00'],
    ['2026-03-08T23:59:59+08:00', '2026/03/08 23:59'], ['2025-09-10T14:30:00+08:00', '2025/09/10 14:30'],
  ].map(([published_at, text]) => words(a, text, { published_at }))
  await open(page)
  await expect(posts(app).locator('time')).toHaveText(api.posts.map(p => p.text))
  const [name, time] = [await box(posts(app).first().locator('.name')), await box(posts(app).first().locator('time'))]
  expect(time.left).toBe(name.left)
  expect(time.top).toBeGreaterThanOrEqual(name.bottom)
})

test('AC48_AC49_AC57_头像是圆的_没有头像的显示名字第一个字', async ({ page, app, api }) => {
  const a = kol('山野厨房', { avatar_url: picture('avatar', 64, 64) }), b = kol('猫片研究所')
  api.posts = [words(a, '饺子'), words(b, '橘猫')]
  api.followed = [a]
  await open(page)
  await expect(posts(app).nth(1).locator('.avatar')).toHaveText('猫')
  const face = async (l: Locator, size: number) => {
    await expect.poll(() => l.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(64)
    expect(await l.evaluate(e => [e.clientWidth, e.clientHeight, getComputedStyle(e).borderRadius])).toEqual([size, size, '50%'])
  }
  await face(posts(app).first().locator('.avatar'), 40)
  await face(app.locator('.following .avatar').first(), 56)
  await posts(app).first().locator('.face').click()
  await face(app.locator('.profile .avatar'), 72)
})

test('AC48_刚关注的人_切到关注就能看到_取关后就没有', async ({ page, app, api }) => {
  const a = kol('山野厨房'), b = kol('猫片研究所')
  api.posts = [words(a, '饺子'), words(b, '橘猫')]
  await open(page)
  await app.getByRole('tab', { name: '关注' }).click()
  await expect(app.locator('.blank')).toContainText('这里还没有帖子')
  await app.getByRole('button', { name: '去推荐' }).click()
  await posts(app).nth(1).getByRole('button', { name: '关注' }).click()
  await app.getByRole('tab', { name: '关注' }).click()
  await expect(texts(app)).toHaveText(['橘猫'])

  await posts(app).getByRole('button', { name: '已关注' }).click()
  await app.getByRole('tab', { name: '推荐' }).click()
  await app.getByRole('tab', { name: '关注' }).click()
  await expect(app.locator('.blank')).toBeVisible()
})

test('AC49_顶部横排已关注的人_后关注的在前_点击进主页', async ({ page, app, api }) => {
  const [a, b, c] = ['山野厨房', '猫片研究所', '老周纪录片'].map(name => kol(name))
  api.posts = [a, b, c].map(k => words(k, `${k.name}的帖子`))
  await open(page)
  const row = app.locator('.posts:not(.off) .following')
  const button = (n: number) => posts(app).nth(n).locator('.follow')
  await expect(button(0)).toHaveText('关注')
  await expect(row).toHaveCount(0)
  await button(0).click()
  await expect(button(0)).toHaveText('已关注')
  await button(2).click()
  await button(1).click()
  await expect(row.getByRole('button')).toHaveText(['猫片研究所', '老周纪录片', '山野厨房'].map(name => new RegExp(name)))
  const [first, second] = [await box(row.getByRole('button').nth(0)), await box(row.getByRole('button').nth(1))]
  expect(second.top).toBe(first.top)
  expect(second.left).toBeGreaterThanOrEqual(first.right)
  await button(2).click()
  await expect(row.getByRole('button')).toHaveText([/猫片研究所/, /山野厨房/])

  await row.getByRole('button', { name: '山野厨房' }).click()
  await expect(app.locator('.profile h1')).toHaveText('山野厨房')
})

test('AC108_有新视频的人排在最前带红点_点开红点消失_重新加载名单才重排', async ({ page, app, api }) => {
  const [a, b, c, d] = ['山野厨房', '猫片研究所', '老周纪录片', '胶片日记'].map(name => kol(name))
  api.posts = [a, b, c, d].map(k => words(k, `${k.name}的帖子`))
  api.followed = [a, b, c, d]
  api.fresh = new Set([b, d])
  await open(page)
  const row = app.locator('.posts:not(.off) .following')
  const dots = () => row.getByRole('button').evaluateAll(all => all.map(b => b.querySelector('span:last-child')!.textContent + (b.querySelector('.dot') ? '*' : '')).join())
  await expect.poll(dots).toBe('猫片研究所*,胶片日记*,山野厨房,老周纪录片')
  await row.getByRole('button', { name: '胶片日记' }).click()
  await expect(app.locator('.profile h1')).toHaveText('胶片日记')
  await expect(app.locator('.profile .follow')).toHaveText('已关注')
  await settled(page)
  await app.getByRole('button', { name: '返回' }).click()
  await expect.poll(dots).toBe('猫片研究所*,胶片日记,山野厨房,老周纪录片')
  // From one of the posts it is the same.
  await settled(page)
  await posts(app).filter({ hasText: '猫片研究所的帖子' }).locator('.face').click()
  await settled(page)
  await app.getByRole('button', { name: '返回' }).click()
  await expect.poll(dots).toBe('猫片研究所,胶片日记,山野厨房,老周纪录片')
  await settled(page)
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect.poll(dots).toBe('山野厨房,猫片研究所,老周纪录片,胶片日记')

  // A list that was asked for before the page was opened does not bring the dot back, nor one that the screen never had.
  for (const dot of [true, false]) {
    api.fresh = new Set(dot ? [c] : [])
    await app.getByRole('tab', { name: '推荐' }).click()
    await expect.poll(dots).toBe(dot ? '老周纪录片*,山野厨房,猫片研究所,胶片日记' : '山野厨房,猫片研究所,老周纪录片,胶片日记')
    api.fresh.add(c)
    const [held, release] = gate()
    let asked = false
    api.hold = call => (call === 'GET /follows' ? ((asked = true), held) : undefined)
    await app.getByRole('tab', { name: '推荐' }).click()
    await expect.poll(() => asked).toBe(true)
    await row.getByRole('button', { name: '老周纪录片' }).click()
    await settled(page)
    release()
    await app.getByRole('button', { name: '返回' }).click()
    await settled(page)
    await expect.poll(dots).toBe(dot ? '老周纪录片,山野厨房,猫片研究所,胶片日记' : '山野厨房,猫片研究所,老周纪录片,胶片日记')
    await settled(page)
  }
})

const top = (l: Locator) => l.evaluate(e => e.scrollTop)
// Two people with enough posts to scroll, the first of whom this user follows.
function twoAuthors(api: Api) {
  const a = kol('山野厨房'), b = kol('猫片研究所')
  api.posts = Array.from({ length: 24 }, (_, i) => words(i % 2 ? b : a, `第 ${24 - i} 条`))
  api.followed = [a]
  return [a, b]
}

test('AC130_离开满30分钟回来_推荐重新加载回到顶部_不满的和一直在看的不动', async ({ page, app, api }) => {
  const [a] = twoAuthors(api)
  await page.clock.install()
  await open(page)
  await expect(app.locator('.posts .following button')).toHaveCount(1)
  const list = app.locator('.posts')
  await list.evaluate(e => e.scrollTo(0, 900))
  api.posts.unshift(words(a, '新的'))
  api.fresh.add(a)
  api.calls = []
  await away(page, 29)
  await stay(page, 50)
  await away(page, 29)
  expect(api.calls).toEqual([])
  expect(await top(list)).toBe(900)

  await away(page, 30)
  await expect(texts(app).first()).toHaveText('新的')
  expect(await top(list)).toBe(0)
  await expect(app.locator('.following .dot')).toHaveCount(1)
  expect(api.calls.sort()).toEqual(['GET /feed', 'GET /follows'])

  // Once for each return.
  await stay(page, 50)
  expect(api.calls).toHaveLength(2)
  // The answer takes its time, and the user scrolls on.
  api.posts.unshift(words(a, '更新的'))
  const [late, answer] = gate()
  api.hold = call => (call === 'GET /feed' ? late : undefined)
  await frozen(page, 30)
  await expect.poll(() => api.calls.length).toBe(4)
  await list.evaluate(e => e.scrollTo(0, 900))
  answer()
  await expect(texts(app).first()).toHaveText('更新的')
  expect(await top(list)).toBe(0)
})

test('AC130_没在看的那个tab_切过去时才重新加载_只一次', async ({ page, app, api }) => {
  const [a, b] = twoAuthors(api)
  await page.clock.install()
  await open(page)
  await app.getByRole('tab', { name: '关注' }).click()
  await expect(posts(app)).toHaveCount(12)
  await app.locator('.posts:not(.off)').evaluate(e => e.scrollTo(0, 900))
  await app.getByRole('tab', { name: '推荐' }).click()
  api.posts.unshift(words(a, '新的'))
  api.calls = []
  await away(page, 30)
  await expect(texts(app).first()).toHaveText('新的')
  expect(api.calls.sort()).toEqual(['GET /feed', 'GET /follows'])
  const toFollowed = async (first: string) => {
    api.calls = []
    await app.getByRole('tab', { name: '关注' }).click()
    await expect(texts(app).first()).toHaveText(first)
    expect(await top(app.locator('.posts:not(.off)'))).toBe(0)
    await app.getByRole('tab', { name: '推荐' }).click()
    await app.getByRole('tab', { name: '关注' }).click()
    await page.waitForTimeout(300)
    expect(api.calls.filter(c => c.startsWith('GET /feed'))).toEqual(['GET /feed?following=1'])
  }
  await toFollowed('新的')

  // A second reason to reload it, and still it is asked for once.
  await app.getByRole('tab', { name: '推荐' }).click()
  api.posts.unshift(words(b, '他的新帖'))
  await away(page, 30)
  await expect(texts(app).first()).toHaveText('他的新帖')
  await posts(app).first().locator('.follow').click()
  await toFollowed('他的新帖')
})

test('AC130_回来时停在KOL主页_主页先重新加载_退回去时才轮到推荐', async ({ page, app, api }) => {
  const [a, b] = twoAuthors(api)
  await page.clock.install()
  await open(page)
  await app.locator('.following button').click()
  const own = app.locator('.sub .posts'), feed = app.locator('.feed .posts')
  await expect(own.locator('.post')).toHaveCount(12)
  await own.evaluate(e => e.scrollTo(0, 600))
  await feed.evaluate(e => e.scrollTo(0, 900))
  api.posts.unshift(words(b, '他的新帖'), words(a, '主页的新帖'))
  a.bio = '改过的简介'
  api.fresh = new Set([a])
  api.calls = []
  await away(page, 30)
  await expect(own.locator('.words').nth(1)).toHaveText('主页的新帖')
  expect(await top(own)).toBe(0)
  await expect(own.locator('.profile')).toContainText('改过的简介')
  expect(api.calls.sort()).toEqual([`GET /feed?kol_id=${a.id}`, `GET /kols/${a.id}`])
  await back(page)
  await expect(texts(app).first()).toHaveText('他的新帖')
  expect(await top(feed)).toBe(0)
  await expect(app.locator('.following button')).toHaveCount(1)
  // Its page has shown what is new.
  await expect(app.locator('.following .dot')).toHaveCount(0)
})

test('AC130_回来时开着大图和短片_都不动_关掉后下面的列表重新加载', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  const pictures = images(a, '图片', [900, 1600], [900, 1600]), film0 = clip(a, '短片')
  api.posts = [...Array.from({ length: 12 }, (_, i) => words(a, `第 ${i} 条`)), pictures, film0]
  await page.clock.install()
  await open(page)
  const list = app.locator('.feed .posts')
  for (const [n, close] of (['key', 'button'] as const).entries()) {
    await app.locator('.strip img').first().click()
    await expect(app.locator('.pswp--open')).toBeVisible()
    api.calls = []
    await away(page, 30)
    await page.waitForTimeout(300)
    expect(api.calls).toEqual([])
    await expect(app.locator('.pswp--open')).toBeVisible()
    api.posts.unshift(words(a, `新的 ${n}`))
    await settled(page)
    await (close === 'key' ? back(page) : app.getByRole('button', { name: '关闭' }).click())
    await expect(texts(app).first()).toHaveText(`新的 ${n}`)
    await expect(app.locator('.pswp')).toHaveCount(0)
    expect(await top(list)).toBe(0)
  }

  await app.locator('.clip').click()
  await playing(app.locator('.viewer video'))
  api.posts.unshift(words(a, '最新的'))
  api.calls = []
  await away(page, 30)
  await playing(app.locator('.viewer video'))
  expect(api.calls).toEqual([])
  await settled(page)
  await back(page)
  await expect(texts(app).first()).toHaveText('最新的')
  expect(await top(list)).toBe(0)
})

test('AC130_回来时没有网_旧列表还在并提示_下一次回来再试', async ({ page, app, api }) => {
  const [a] = twoAuthors(api)
  await page.clock.install()
  await open(page)
  await expect(posts(app)).toHaveCount(20)
  await app.locator('.posts').evaluate(e => e.scrollTo(0, 900))
  api.posts.unshift(words(a, '新的'))
  api.fail = () => 'offline'
  await away(page, 30)
  await expect(app.locator('.notice')).toHaveText('刷新失败，请重试')
  await expect(texts(app).first()).toHaveText('第 24 条')
  // Where it can be pulled.
  expect(await top(app.locator('.posts'))).toBe(0)
  api.fail = () => undefined
  await away(page, 30)
  await expect(texts(app).first()).toHaveText('新的')
})

test('AC50_图片横排等高_保持比例_加载之前就占好位置', async ({ page, app, api }) => {
  const [loaded, load] = gate()
  api.hold = call => (call.endsWith('.bin') ? loaded : undefined)
  const sizes: [number, number][] = [[1600, 900], [900, 1600], [1000, 1000]]
  api.posts = [images(kol('山野厨房'), '三张图', ...sizes), images(kol('猫片研究所'), '一张宽图', [2048, 600]), images(kol('老周纪录片'), '长截图', [200, 4000], [900, 900])]
  await open(page)
  const strip = posts(app).first().locator('.strip img')
  await expect(strip).toHaveCount(3)
  const boxes = async () => [await box(strip.nth(0)), await box(strip.nth(1)), await box(strip.nth(2)), await box(posts(app).nth(1))]
  const before = await boxes()
  sizes.forEach(([w, h], i) => {
    expect(before[i].height).toBe(before[0].height)
    expect(before[i].top).toBe(before[0].top)
    expect(before[i].width / before[i].height).toBeCloseTo(w / h, 1)
  })
  load()
  await expect.poll(() => strip.first().evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(1280)
  expect(await boxes()).toEqual(before)

  // Alone, it is made lower until all of it shows.
  const wide = await box(posts(app).nth(1).locator('.strip img'))
  expect(wide.right).toBeLessThanOrEqual(390)
  expect(wide.width / wide.height).toBeCloseTo(2048 / 600, 1)
  // Wide enough for a finger, and still as high as the others.
  const long = await box(posts(app).nth(2).locator('.strip img').first())
  expect([long.width, long.height]).toEqual([44, before[0].height])
  await expect(posts(app).nth(2).locator('.strip img').first()).toHaveCSS('object-position', '50% 0%') // cut at its lower end
})

test('AC50_点图片全屏浏览_左右滑_返回键关闭', async ({ page, app, api }) => {
  api.posts = [images(kol('山野厨房'), '三张图', [1600, 900], [900, 1600], [1000, 1000])]
  await open(page)
  await posts(app).locator('.strip img').nth(1).click()
  await expect(app.locator('.pswp__counter')).toHaveText('2 / 3')
  const viewer = await box(app.locator('.pswp'))
  expect([viewer.width, viewer.height]).toEqual([390, 844])
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'cover', on: true })
  // Again and again: while it is still opening it takes no swipe.
  await expect(async () => {
    await page.mouse.move(300, 400)
    await page.mouse.down()
    await page.mouse.move(60, 400, { steps: 5 })
    await page.mouse.up()
    await expect(app.locator('.pswp__counter')).toHaveText('3 / 3', { timeout: 500 })
  }).toPass()
  await back(page)
  await expect(app.locator('.pswp')).toHaveCount(0)
  expect((await heard(page)).at(-1)).toEqual({ type: 'cover', on: false })
})

test('AC67_列表只下载小图_全屏先显示小图_再原位换成大图', async ({ page, app, api }) => {
  const [loaded, load] = gate()
  api.hold = call => (call.includes('-large/') ? loaded : undefined)
  const sizes: [number, number][] = [[900, 1600], [2048, 1152], ...Array(7).fill([1500, 2000])]
  api.posts = [images(kol('山野厨房'), '九张图', ...sizes)]
  await open(page)
  const strip = posts(app).locator('.strip img')
  await expect.poll(() => strip.first().evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(405)
  expect(api.files.filter(f => !f.includes('-small/'))).toEqual([])

  // The picture in front: its width in pixels, and where it is on the screen.
  const front = () => app.locator('.pswp').evaluate(e => {
    const under = e.ownerDocument.elementsFromPoint(195, 380).filter(e => e.matches('img.pswp__img')) as HTMLImageElement[]
    const img = under[0]
    const { left, top, right, bottom } = img?.getBoundingClientRect() ?? {}
    return { width: img?.naturalWidth, box: [left, top, right, bottom].map(n => Math.round(n!)) }
  })
  await strip.first().click()
  await expect(app.locator('.pswp--open')).toBeVisible()
  await expect.poll(async () => (await front()).width).toBe(405)
  await page.waitForTimeout(500) // the end of the opening
  const small = await front()
  // Every other slide too, also the ones the feed has not come to yet.
  for (const width of [1280, ...Array(7).fill(540)]) {
    await app.locator('.pswp').press('ArrowRight')
    await expect.poll(async () => (await front()).width).toBe(width)
  }
  await expect(app.locator('.pswp__counter')).toHaveText('9 / 9')
  await app.locator('.pswp').press('ArrowRight') // around to the first
  await expect.poll(front).toEqual(small)
  load()
  await expect.poll(front).toEqual({ width: 900, box: small.box })
})

test('AC68_头像帖子图片视频封面图_解密后显示_密钥不发给static', async ({ page, app, api }) => {
  const a = kol('山野厨房', { avatar_url: picture('avatar', 64, 64) })
  api.posts = [images(a, '图', [900, 1600]), clip(a, '视频')]
  await open(page)
  await expect.poll(() => posts(app).first().locator('img').evaluateAll(l => l.map(i => (i as HTMLImageElement).naturalWidth))).toEqual([64, 405])
  await poster(posts(app).nth(1).locator('video'))
  await posts(app).first().locator('.strip img').click()
  await expect.poll(() => app.locator('.pswp__img').evaluateAll(l => l.some(i => (i as HTMLImageElement).naturalWidth === 900))).toBe(true)
  expect(api.files.filter(f => !/^\/[\w-]+\/(\d+x\d+\.bin|video\.mp4)$/.test(f))).toEqual([])
})

test('Rule_图片离屏幕一屏以内才下载_滑远了从内存里放掉_滑回来再显示', async ({ page, app, api }) => {
  const unused = await watchMemory(page, app)
  api.posts = Array.from({ length: 20 }, (_, i) => images(kol(`作者${i}`), `图${i}`, [900, 1600], [900, 1600], [900, 1600], [900, 1600], [900, 1600], [900, 1600]))
  // The very first one does not arrive the first time.
  await page.route(api.posts[0].image_small_urls[0].split('#')[0], r => r.abort(), { times: 1 })
  await open(page)
  const shown = () => app.locator('.strip').evaluateAll(l => l.map(s => [...s.children].filter(i => (i as HTMLImageElement).naturalWidth === 405).length))
  const goTo = (post: number) => posts(app).nth(post).evaluate(e => e.scrollIntoView())
  await expect.poll(async () => (await shown())[0]).toBeGreaterThan(1)
  await page.waitForTimeout(500)
  const first = await shown()
  first[0]++ // the one that failed
  expect(first[0]).toBeLessThan(6) // the end of the row is more than a screen away
  expect(first.filter(Boolean).length).toBeLessThan(6)
  await goTo(19)
  await expect.poll(async () => (await shown())[19]).toBeGreaterThan(2)
  expect((await shown())[0]).toBe(0)
  await goTo(0)
  await expect.poll(shown).toEqual(first)

  // The same list again: nothing is downloaded a second time.
  let asked = api.files.length
  const feeds = () => api.calls.filter(c => c.startsWith('GET /feed')).length, before = feeds()
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect.poll(feeds).toBe(before + 1)
  await page.waitForTimeout(300)
  expect(api.files.length).toBe(asked)

  // There and back while the pictures there are being decrypted.
  asked = api.files.length
  await goTo(19)
  await expect.poll(() => api.files.length).toBeGreaterThan(asked + 2)
  await goTo(0)
  await page.waitForTimeout(600)
  await expect.poll(shown).toEqual(first)
  expect(await unused()).toBe(0)
})

test('Rule_图片换了地址_晚到的旧图不会盖住新图_页面关掉后从内存里放掉', async ({ page, app, api }) => {
  const unused = await watchMemory(page, app)
  const a = kol('山野厨房', { avatar_url: picture('old', 64, 64) })
  api.posts = [words(a, '饺子')]
  await open(page)
  const width = (l: Locator) => l.evaluate((i: HTMLImageElement) => i.naturalWidth)
  await expect.poll(() => width(posts(app).locator('.avatar'))).toBe(64)

  // The page of the KOL opens with the face of the post; the server knows a newer one.
  const [oldLoaded, loadOld] = gate(), [answered, answer] = gate()
  api.hold = call => (call.startsWith('/old/') ? oldLoaded : call.startsWith('GET ') ? answered : undefined)
  a.avatar_url = picture('new', 48, 48)
  const asked = api.files.length
  await posts(app).locator('.face').click()
  await expect.poll(() => api.files.slice(asked)).toEqual(['/old/64x64.bin'])
  answer()
  const face = app.locator('.profile .avatar')
  await expect.poll(() => width(face)).toBe(48)
  loadOld()
  await page.waitForTimeout(500)
  expect(await width(face)).toBe(48)
  expect(await unused()).toBe(0)

  await back(page)
  await expect(face).toHaveCount(0)
  expect(await unused()).toBe(0)
})

test('Rule_全屏看图_关掉后从内存里放掉_大图下载失败就留着小图', async ({ page, app, api }) => {
  const unused = await watchMemory(page, app)
  api.posts = [images(kol('山野厨房'), '三张图', [900, 1600], [900, 1600], [900, 1600])]
  await open(page)
  const front = app.locator('.pswp__item[aria-hidden=false] .pswp__img:not(.pswp__img--placeholder)')
  const width = () => front.evaluate((i: HTMLImageElement) => i.naturalWidth)
  for (const smallIsLate of [false, false, true]) {
    const [loaded, load] = gate()
    api.hold = call => (smallIsLate && call.includes('-small/') ? loaded : undefined)
    await posts(app).locator('.strip img').first().click()
    await expect.poll(width).toBe(900)
    load()
    await page.waitForTimeout(500)
    expect(await width()).toBe(900)
    expect(await unused()).toBe(0)
    await back(page)
    await expect(app.locator('.pswp')).toHaveCount(0)
  }
  // Closed before anything arrives.
  const [loaded, load] = gate()
  api.hold = () => loaded
  await posts(app).locator('.strip img').first().click()
  await expect(app.locator('.pswp--open')).toBeVisible()
  await settled(page)
  await back(page)
  await expect(app.locator('.pswp')).toHaveCount(0)
  load()
  await page.waitForTimeout(500)
  expect(await unused()).toBe(0)

  await page.route('**/*-large/*', r => r.abort())
  await posts(app).locator('.strip img').first().click()
  await expect.poll(width).toBe(405)
  await page.waitForTimeout(500)
  expect(await width()).toBe(405)
  await expect(app.locator('.pswp__error-msg')).toHaveCount(0)
  await back(page)
  await expect(app.locator('.pswp')).toHaveCount(0)

  await page.route('**/*-small/*', r => r.abort())
  await posts(app).locator('.strip img').first().click()
  await expect(app.locator('.pswp__error-msg').first()).toHaveText('图片加载失败')
})

test('AC50_视频滑到后静音循环播放_一次只播一个_之前不下载', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '文字\n'.repeat(5)), images(a, '图', [900, 1600]), images(a, '图', [900, 1600]), clip(a, '视频一'), clip(a, '视频二')]
  await open(page)
  const [one, two] = [posts(app).nth(3).locator('video'), posts(app).nth(4).locator('video')]
  await expect(posts(app)).toHaveCount(5)
  const b = await box(one)
  expect(b.width / b.height).toBeCloseTo(360 / 640, 1)
  await poster(one)
  await page.waitForTimeout(500)
  expect(api.files.filter(f => f.endsWith('.mp4'))).toEqual([])

  await one.evaluate(v => v.scrollIntoView({ block: 'center' }))
  await playing(one)
  expect(await film(one)).toMatchObject({ paused: false, muted: true, loop: true })
  expect((await film(two)).paused).toBe(true)
  await two.evaluate(v => v.scrollIntoView({ block: 'center' }))
  await playing(two)
  expect((await film(one)).paused).toBe(true)
})

test('AC50_点视频全屏播放_有声音_从刚才的位置继续', async ({ page, app, api }) => {
  api.posts = [clip(kol('山野厨房'), '视频')]
  await open(page)
  const inFeed = posts(app).locator('video'), full = app.locator('.viewer video')
  await playing(inFeed)
  await inFeed.evaluate((v: HTMLVideoElement) => (v.currentTime = 12))
  await posts(app).getByRole('button', { name: '播放视频' }).click()
  await playing(full)
  expect(await film(full)).toMatchObject({ muted: false, loop: true })
  expect((await film(full)).at).toBeGreaterThanOrEqual(12)
  expect((await film(inFeed)).paused).toBe(true)
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'cover', on: true })

  // The picture pauses it and starts it again.
  await settled(page)
  await app.locator('.viewer').click()
  await expect.poll(async () => (await film(full)).paused).toBe(true)
  await app.locator('.viewer').click()
  await playing(full)
  await back(page)
  await expect(app.locator('.viewer')).toHaveCount(0)
  await playing(inFeed)
})

// A WebView before 128 reports a poster that the page may not load as an error event of the <video> itself.
test('AC50_全屏视频的封面图没加载出来_不算播放失败', async ({ page, app, api }) => {
  api.posts = [clip(kol('山野厨房'), '视频')]
  await open(page)
  await posts(app).getByRole('button', { name: '播放视频' }).click()
  const full = app.locator('.viewer video')
  await playing(full)
  await full.dispatchEvent('error')
  await playing(full)
  await expect(app.getByText('播放失败')).toHaveCount(0)
})

test('AC56_全屏视频里获取资源_浮窗打开时暂停_关掉后接着播', async ({ page, app, api }) => {
  api.posts = [clip(kol('山野厨房'), '视频')]
  await open(page)
  await posts(app).getByRole('button', { name: '播放视频' }).click()
  const full = app.locator('.viewer video')
  await settled(page)
  await playing(full)
  await app.locator('.viewer').getByRole('button', { name: '获取资源' }).click()
  await expect.poll(async () => (await film(full)).paused).toBe(true)
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'save', folder_id: api.posts[0].id })
  await tell(page, { type: 'resume' })
  await playing(full)

  // The user had stopped it before the sheet: then it stays so.
  await app.locator('.viewer').click()
  await app.locator('.viewer').getByRole('button', { name: '获取资源' }).click()
  await tell(page, { type: 'resume' })
  await page.waitForTimeout(500)
  expect((await film(full)).paused).toBe(true)
})

test('AC56_主页的大图里获取资源_立即查看之后全都关掉', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [images(a, '两张图', [1600, 900], [900, 1600]), words(kol('猫片研究所'), '橘猫')]
  await open(page)
  await posts(app).getByRole('button', { name: a.name }).first().click()
  await settled(page)
  await app.locator('.sub .strip img').first().click()
  await settled(page)
  await app.locator('.pswp').getByRole('button', { name: '获取资源' }).click()
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'save', folder_id: api.posts[0].id })
  await expect(app.locator('.pswp')).toBeVisible()

  await tell(page, { type: 'home' })
  await expect(app.locator('.pswp')).toHaveCount(0)
  await expect(app.locator('.sub')).toHaveCount(0)
  await expect(texts(app)).toHaveText(['两张图', '橘猫'])
  expect((await heard(page)).at(-1)).toEqual({ type: 'cover', on: false })
})

test('AC57_主页_名字和粉丝数在头像右边_关注按钮在简介下面_置顶的在前', async ({ page, app, api }) => {
  const a = kol('山野厨房', { bio: '每周更新一道家常菜', fans: 12345 }), b = kol('猫片研究所')
  api.posts = [words(b, '橘猫'), words(a, '新帖'), words(a, '旧帖'), words(a, '置顶的旧帖', { pinned: true })]
  await open(page)
  // In the feed a pinned post is one of all, in its place in time.
  await expect(texts(app)).toHaveText(['橘猫', '新帖', '旧帖', '置顶的旧帖'])
  await expect(posts(app).locator('.pinned')).toHaveCount(0)

  const small = await box(posts(app).nth(1).locator('.follow'))
  await posts(app).nth(1).getByRole('button', { name: a.name }).first().click()
  const page2 = app.locator('.sub')
  await expect(page2.locator('.words').first()).toHaveText('每周更新一道家常菜')
  await expect(page2.locator('.post .words')).toHaveText(['置顶的旧帖', '新帖', '旧帖'])
  await expect(page2.locator('.post .pinned')).toHaveText(['置顶'])
  await expect(page2.locator('.post').first().locator('.pinned')).toBeVisible()
  const [face, name, fans, bio, follow] = await Promise.all(['.avatar', 'h1', '.fans', '.words', '.follow'].map(s => box(page2.locator(`.profile ${s}`))))
  expect(name.left).toBeGreaterThan(face.right)
  expect(fans.left).toBe(name.left)
  expect(fans.top).toBeGreaterThanOrEqual(name.bottom)
  expect(fans.bottom).toBeLessThanOrEqual(face.bottom + 1)
  expect(bio.top).toBeGreaterThanOrEqual(face.bottom)
  expect(follow.top).toBeGreaterThanOrEqual(bio.bottom)
  expect(follow.height).toBeGreaterThan(small.height)
  expect(follow.width).toBeGreaterThan(small.width)
  await expect(page2.locator('.post .follow')).toHaveCount(0)

  await settled(page)
  await page2.getByRole('button', { name: '返回' }).click()
  await expect(app.locator('.sub')).toHaveCount(0)
})

test('AC127_标签_认识的才显示_主页上和置顶同时在_全屏里没有', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [
    { ...images(a, '图片', [600, 400], [400, 600]), badge: 'top', pinned: true }, { ...clip(a, '视频'), badge: 'hang' },
    words(a, '没有标签'), words(a, '不认识的', { badge: 'new' }), words(a, '也不认识', { badge: 'constructor' }),
  ]
  const badges = () => posts(app).evaluateAll(all => all.map(p => p.querySelector('.badge')?.textContent))
  await open(page)
  await expect(posts(app)).toHaveCount(5)
  expect(await badges()).toEqual(['顶级', '夯爆了', undefined, undefined, undefined])
  const [badge, get] = [await box(posts(app).first().locator('.badge')), await box(posts(app).first().getByRole('button', { name: '获取资源' }))]
  expect(badge.bottom).toBeLessThanOrEqual(get.top)

  await posts(app).nth(1).getByRole('button', { name: '播放视频' }).click()
  await expect(app.locator('.viewer video')).toBeVisible()
  await expect(app.locator('.viewer')).not.toContainText('夯爆了')
  await settled(page)
  await back(page)
  await expect(app.locator('.viewer')).toHaveCount(0)
  await settled(page)
  await posts(app).first().locator('.strip img').first().click()
  await expect(app.locator('.pswp__counter')).toHaveText('1 / 2')
  await expect(app.locator('.pswp')).not.toContainText('顶级')
  await settled(page)
  await back(page)
  await expect(app.locator('.pswp')).toHaveCount(0)

  await settled(page)
  await posts(app).first().locator('.name').click()
  const own = app.locator('.sub .post')
  await expect(own).toHaveCount(5)
  await expect(own.first().locator('.pinned')).toHaveText('置顶')
  await expect(own.locator('.badge')).toHaveText(['顶级', '夯爆了'])
})

const paid = { kind: 'paid', price: 50 } as const, plain = { kind: 'plain', media: null, count: 0 } as const

test('AC132_AC136_按钮和它上面一行_三种帖子_还没有的和已经在网盘里的', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [
    words(a, '资源帖'), words(a, '付费视频', paid), words(a, '付费图片', { ...paid, media: 'picture', count: 30 }),
    words(a, '保存过', { owned: true }), words(a, '买过', { ...paid, owned: true }), words(a, '普通帖', plain),
  ]
  await open(page)
  await expect(posts(app).locator('.offer')).toHaveText(['12 个视频', '12 个视频 售价 ¥50', '30 张图片 售价 ¥50', '12 个视频 已保存', '12 个视频 已购买'])
  const button = posts(app).locator('.get')
  await expect(button).toHaveText(['获取资源', '购买资源', '购买资源', '查看资源', '查看资源', '进入主页'])
  const said = async () => (await heard(page)).at(-1)
  for (const [i, message] of [
    { type: 'save', folder_id: api.posts[0].id }, { type: 'buy', folder_id: api.posts[1].id }, { type: 'buy', folder_id: api.posts[2].id },
    { type: 'view', folder_id: api.posts[3].id }, { type: 'view', folder_id: api.posts[4].id, kol_id: a.id },
  ].entries()) {
    await button.nth(i).click()
    await expect.poll(said).toEqual(message)
  }
  await button.nth(5).click()
  await expect(app.locator('.sub h1')).toHaveText('山野厨房')
  // There a plain post leads nowhere.
  const own = app.locator('.sub .post')
  await expect(own).toHaveCount(6)
  await expect(own.last()).toContainText('普通帖')
  await expect(own.last().locator('.get')).toHaveCount(0)
})

test('AC132_大图和全屏视频里是同一个按钮_买到之后当场就变', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [{ ...images(a, '付费帖', [600, 400]), ...paid }, { ...clip(a, '资源帖') }, { ...images(a, '普通帖', [600, 400]), ...plain }]
  await open(page)
  await posts(app).first().locator('.strip img').click()
  const get = app.locator('.pswp__button--get')
  await expect(get).toHaveText('购买资源')
  const loaded = api.calls.length
  await tell(page, { type: 'owned', folder_id: api.posts[0].id, on: true })
  await expect(get).toHaveText('查看资源')
  await settled(page)
  await back(page)
  await expect(app.locator('.pswp')).toHaveCount(0)
  await expect(posts(app).first().locator('.offer')).toHaveText('12 个视频 已购买')

  await tell(page, { type: 'owned', folder_id: api.posts[1].id, on: true })
  await settled(page)
  await posts(app).nth(1).getByRole('button', { name: '播放视频' }).click()
  await expect(app.locator('.viewer .get-over')).toHaveText('查看资源')
  await tell(page, { type: 'owned', folder_id: api.posts[1].id, on: false }) // deleted from 网盘
  await expect(app.locator('.viewer .get-over')).toHaveText('获取资源')
  expect(api.calls).toHaveLength(loaded)
  await settled(page)
  await back(page)
  await expect(app.locator('.viewer')).toHaveCount(0)

  await settled(page)
  await posts(app).nth(2).locator('.strip img').click()
  await expect(get).toHaveText('进入主页')
  await settled(page)
  await get.click()
  await expect(app.locator('.sub h1')).toHaveText('山野厨房')
  await settled(page)
  await app.locator('.sub .post').nth(2).locator('.strip img').click()
  await expect(app.locator('.pswp__counter, .pswp__button--close').first()).toBeAttached()
  await expect(get).toHaveCount(0)
})

test('AC143_主页分栏_有哪种显示哪栏_付费精品照KOL排的顺序_不写置顶', async ({ page, app, api }) => {
  const a = kol('山野厨房'), b = kol('猫片研究所'), c = kol('老周纪录片')
  api.posts = [
    words(a, '普通帖', plain), words(a, '付费一', paid), words(a, '付费二', { ...paid, pinned: true }), words(a, '资源一'), words(a, '资源二', { pinned: true }),
    words(b, '只有付费', paid), words(c, '资源帖'), words(c, '老周的普通帖', plain),
  ]
  api.shelf = [api.posts[1], api.posts[2]]
  await open(page)
  await posts(app).first().locator('.name').click()
  const sub = app.locator('.sub'), tab = (name: string) => sub.getByRole('tab', { name })
  const shown = () => sub.locator('.post').evaluateAll(all => all.map(p => p.querySelector('.words')!.textContent!.trim() + (p.querySelector('.pinned') ? '*' : '')))
  await expect(sub.getByRole('tab')).toHaveText(['全部', '免费资源', '付费精品'])
  await expect(tab('全部')).toHaveAttribute('aria-selected', 'true')
  await expect.poll(shown).toEqual(['付费二*', '资源二*', '普通帖', '付费一', '资源一'])
  await settled(page)
  await tab('免费资源').click()
  await expect.poll(shown).toEqual(['资源二*', '资源一'])
  await tab('付费精品').click()
  await expect.poll(shown).toEqual(['付费一', '付费二'])

  for (const [k, tabs] of [[b, []], [c, ['全部', '免费资源']]] as const) {
    await back(page)
    await expect(sub).toHaveCount(0)
    await settled(page)
    await posts(app).filter({ hasText: k.name }).first().locator('.name').click()
    await expect(sub.locator('.profile .follow')).toBeVisible()
    await expect(sub.getByRole('tab')).toHaveText(tabs)
  }
})

test('AC143_滑到很下面时换分栏_从第一条看起_分栏还在', async ({ page, app, api }) => {
  const a = kol('山野厨房', { bio: '一行简介' })
  api.shelf = Array.from({ length: 30 }, (_, i) => words(a, `付费 ${i + 1}`, paid))
  api.posts = [...Array.from({ length: 30 }, (_, i) => words(a, `资源 ${i + 1}`)), ...api.shelf]
  await open(page)
  await posts(app).first().locator('.name').click()
  const list = app.locator('.sub .posts')
  await expect(app.locator('.sub .post')).toHaveCount(20)
  await list.evaluate(e => e.scrollTo(0, 2000))
  await settled(page)
  await app.getByRole('tab', { name: '付费精品' }).click()
  await expect(app.locator('.sub .post').first()).toContainText('付费 1')
  await expect(app.locator('.sub .post').first()).toBeInViewport({ ratio: 1 })
  await expect(app.getByRole('tab', { name: '付费精品' })).toBeInViewport({ ratio: 1 })
})

test('AC138_外壳请它打开一个KOL的主页_关掉时告诉外壳', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(kol('猫片研究所'), '橘猫'), words(a, '饺子', paid)]
  await open(page)
  await expect(texts(app)).toHaveText(['橘猫', '饺子'])
  await tell(page, { type: 'kol', id: a.id, name: a.name, avatar_url: null })
  await expect(app.locator('.sub h1')).toHaveText('山野厨房')
  await expect(app.locator('.sub .post')).toHaveCount(1)
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'cover', on: true })
  await settled(page)
  await app.getByRole('button', { name: '返回' }).click()
  await expect(app.locator('.sub')).toHaveCount(0)
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'cover', on: false })
})

test('AC57_粉丝数满一万写成万_只舍不入', async ({ page, app, api }) => {
  const shown: [number, string][] = [[0, '0'], [9999, '9999'], [10000, '1万'], [19999, '1.9万'], [239999, '23万']]
  api.posts = shown.map(([fans, text]) => words(kol('山野厨房', { fans }), text))
  await open(page)
  for (const [i, [, text]] of shown.entries()) {
    await posts(app).nth(i).locator('.name').click()
    await expect(app.locator('.sub .fans')).toHaveText(`${text} 粉丝`)
    await back(page)
    await expect(app.locator('.sub')).toHaveCount(0)
    await settled(page)
  }
})

test('AC57_关注后粉丝数加一_取关减一', async ({ page, app, api }) => {
  const a = kol('山野厨房', { fans: 7 })
  api.posts = [words(a, '新帖')]
  await open(page)
  await posts(app).getByRole('button', { name: a.name }).first().click()
  const fans = app.locator('.sub .fans'), follow = app.locator('.profile .follow')
  await expect(fans).toHaveText('7 粉丝')
  await settled(page)
  await follow.click()
  await expect(fans).toHaveText('8 粉丝')
  await expect(follow).toHaveText('已关注')
  await follow.click()
  await expect(fans).toHaveText('7 粉丝')
})
