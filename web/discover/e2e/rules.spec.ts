import { APP, back, clip, expect, gate, heard, images, kol, mine, open, posts, settled, tell, test, texts, words } from './page'

test('Rule_KOL写的文字不会变成网页代码', async ({ page, app, api }) => {
  const evil = '<img src=x onerror="document.title=\'hacked\'">'
  const a = kol(evil, { bio: evil })
  api.posts = [words(a, evil)]
  api.followed = [a]
  await open(page)
  await expect(texts(app)).toHaveText(evil)
  await expect(app.locator('.following button')).toContainText(evil)
  await posts(app).locator('.name').click()
  await expect(app.locator('.profile h1')).toHaveText(evil)
  await expect(app.locator('.profile .words')).toHaveText(evil)
  await expect(app.locator('img')).toHaveCount(0)
})

test('Rule_没有凭证也能看推荐_只认外壳发来的凭证', async ({ page, app, api }) => {
  api.posts = [words(kol('山野厨房'), '饺子')]
  await page.goto('https://shell.test/#silent')
  await expect(texts(app)).toHaveText(['饺子'])
  // From the shell's window but another origin, then the other way round.
  const frame = page.frames().find(f => f.url().startsWith('https://discover.test/'))!
  await frame.evaluate(() => {
    const data = { type: 'auth', discover_token: '1.signature' }
    dispatchEvent(new MessageEvent('message', { data, origin: 'https://evil.test', source: parent }))
    dispatchEvent(new MessageEvent('message', { data, origin: 'https://shell.test', source: window }))
  })
  await page.waitForTimeout(300)
  await expect(posts(app).locator('.follow')).toHaveCount(0)
  expect(api.calls).toEqual(['GET /feed'])

  await tell(page, { type: 'auth', discover_token: '1.signature' })
  await expect(posts(app).locator('.follow')).toHaveText('关注')
  expect(await frame.evaluate(() => localStorage.length)).toBe(0)
})

test('Rule_收到凭证之前取的列表_收到以后重新取一次_保存过的才写着查看资源', async ({ page, app, api }) => {
  api.posts = [words(kol('山野厨房'), '饺子', { owned: true })]
  await page.goto('https://shell.test/#silent')
  await expect(posts(app).locator('.get')).toHaveText('获取资源')
  await tell(page, { type: 'auth', discover_token: '1.signature' })
  await expect(posts(app).locator('.get')).toHaveText('查看资源')
  expect(api.calls.sort()).toEqual(['GET /feed', 'GET /feed', 'GET /follows'])
})

// The shell is whoever shows this page, and frame-ancestors has let in only our own domains.
test('Rule_ShellIsTheEmbedder_换一个外壳的域名不用重新构建', async ({ page, app, api }) => {
  api.posts = [words(kol('山野厨房'), '饺子')]
  for (const shell of ['https://shell.test/', 'https://shell-b.test/']) {
    await page.goto(shell)
    await expect(posts(app).locator('.follow')).toHaveText('关注')
    await posts(app).getByRole('button', { name: '获取资源' }).click()
    await expect.poll(() => heard(page)).toEqual([{ type: 'ready' }, { type: 'save', folder_id: api.posts[0].id }])
  }
})

test('Rule_ShellIsTheEmbedder_没有被嵌在别的页面里时_不收也不发', async ({ page, api }) => {
  api.posts = [words(kol('山野厨房'), '饺子')]
  await page.addInitScript(() => {
    const heard = ((window as any).heard = [] as object[])
    addEventListener('message', e => heard.push(e.data))
  })
  await page.goto(APP)
  await expect(page.locator('.post .words')).toHaveText('饺子')
  await page.getByRole('button', { name: '获取资源' }).click()
  await page.waitForTimeout(300)
  expect(await heard(page)).toEqual([])
  await page.evaluate(() => window.postMessage({ type: 'auth', discover_token: '1.signature' }, location.origin))
  await expect.poll(() => heard(page)).toHaveLength(1)
  await page.waitForTimeout(300)
  await expect(page.locator('.follow')).toHaveCount(0)
})

// What other browsers say, or this one under another referrer policy. The property itself cannot be changed, so the page
// is made to read another one.
for (const [name, origins] of [['没有这个属性', undefined], ['是空的', []], ['是null', ['null']]] as const) {
  test(`Rule_ShellIsTheEmbedder_不知道是谁嵌的_照常显示_不收也不发_${name}`, async ({ page, app, api }) => {
    api.posts = [words(kol('山野厨房'), '饺子')]
    await page.addInitScript(given => void ((location as any).given = given), origins)
    await page.route(`${APP}/assets/*.js`, async r => {
      const body = await (await r.fetch({ url: r.request().url().replace(APP, 'http://localhost:4174') })).text()
      expect(body).toContain('location.ancestorOrigins')
      return r.fulfill({ contentType: 'text/javascript', body: body.replaceAll('location.ancestorOrigins', 'location.given') })
    })
    await page.goto('https://shell.test/') // not open: it never learns who the user is
    await expect(texts(app)).toHaveText(['饺子'])
    await tell(page, { type: 'auth', discover_token: '1.signature' })
    const frame = page.frames().find(f => f.url().startsWith(APP))!
    await frame.evaluate(() => void dispatchEvent(new MessageEvent('message', { data: { type: 'auth', discover_token: '1.signature' }, origin: 'null', source: parent })))
    await page.waitForTimeout(300)
    await expect(posts(app).locator('.follow')).toHaveCount(0)
    expect(await heard(page)).toEqual([])
  })
}

test('Rule_关注失败_按钮和名单都改回去并提示', async ({ page, app, api }) => {
  const [a, b, c] = ['山野厨房', '猫片研究所', '老周纪录片'].map(name => kol(name))
  api.posts = [a, b, c].map(k => words(k, k.name))
  api.followed = [c, b]
  await open(page)
  api.fail = call => (call.endsWith('/follow') ? 'offline' : undefined)
  const button = (n: number) => posts(app).nth(n).locator('.follow')
  const row = app.locator('.following button')
  await button(0).click()
  await expect(app.locator('.notice')).toHaveText('关注失败，请重试')
  await expect(button(0)).toHaveText('关注')
  await button(1).click()
  await expect(app.locator('.notice')).toHaveText('取消关注失败，请重试')
  await expect(button(1)).toHaveText('已关注')
  await expect(row).toHaveText([/老周纪录片/, /猫片研究所/])
})

test('Rule_连点关注_等上一个请求回来才发下一个_最后一次点的算数', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子')]
  const sent = () => api.calls.filter(c => c.endsWith('/follow'))
  const put = `PUT /kols/${a.id}/follow`, del = `DELETE /kols/${a.id}/follow`
  await open(page)
  const button = posts(app).locator('.follow')
  await expect(button).toHaveText('关注')
  let [answered, answer] = gate()
  api.hold = call => (call.endsWith('/follow') ? answered : undefined)
  await button.click()
  await expect(button).toHaveText('已关注')
  await button.click()
  await expect(button).toHaveText('关注')
  await page.waitForTimeout(200)
  expect(sent()).toEqual([put])
  answer()
  await expect.poll(sent).toEqual([put, del])
  await page.waitForTimeout(200)
  expect(sent()).toHaveLength(2)
  await expect(button).toHaveText('关注')

  // The first one fails after it was taken back: all is as the user wants it, and there is nothing to say.
  ;[answered, answer] = gate()
  api.fail = call => (call.endsWith('/follow') ? 500 : undefined)
  await button.click()
  await button.click()
  answer()
  await page.waitForTimeout(200)
  expect(sent()).toEqual([put, del, put])
  await expect(button).toHaveText('关注')
  await expect(app.locator('.notice')).toHaveCount(0)
})

test('Rule_关注的请求回来之后才加载关注列表', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子')]
  const [answered, answer] = gate()
  await open(page)
  api.hold = call => (call.endsWith('/follow') ? answered : undefined)
  await posts(app).locator('.follow').click()
  await app.getByRole('tab', { name: '关注' }).click()
  await page.waitForTimeout(200)
  expect(api.calls).not.toContain('GET /feed?following=1')
  answer()
  await expect(texts(app)).toHaveText(['饺子'])
})

test('Rule_名单回来得晚_不会盖掉刚点的关注', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子')]
  const [answered, answer] = gate()
  await open(page)
  const button = posts(app).locator('.follow')
  await expect(button).toHaveText('关注')
  api.hold = call => (call === 'GET /follows' ? answered : undefined)
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect.poll(() => api.calls.filter(c => c === 'GET /follows')).toHaveLength(2)
  await button.click()
  answer()
  await page.waitForTimeout(200)
  await expect(button).toHaveText('已关注')
})

test('Rule_名单没拿到时不显示关注按钮', async ({ page, app, api }) => {
  api.posts = [words(kol('山野厨房'), '饺子')]
  api.fail = call => (call === 'GET /follows' ? 500 : undefined)
  await open(page)
  await expect(texts(app)).toHaveText(['饺子'])
  await expect.poll(() => api.calls).toContain('GET /follows')
  await expect(posts(app).locator('.follow')).toHaveCount(0)
  // Tapping the tab once more loads both anew.
  api.fail = () => undefined
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect(posts(app).locator('.follow')).toHaveText('关注')
})

test('Rule_返回键逐个关掉大图和主页_列表停在原处', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [...Array.from({ length: 12 }, (_, i) => words(a, `第 ${i} 条`)), images(a, '一张图', [900, 1600])]
  await open(page)
  await posts(app).last().scrollIntoViewIfNeeded()
  const place = () => app.locator('.feed .posts:not(.off)').evaluate(e => e.scrollTop)
  const before = await place()
  expect(before).toBeGreaterThan(0)
  await posts(app).last().locator('.name').click()
  await settled(page)
  await app.locator('.sub .strip img').click()
  await expect(app.locator('.pswp')).toBeVisible()
  await back(page)
  await expect(app.locator('.pswp')).toHaveCount(0)
  await expect(app.locator('.sub')).toBeVisible()
  expect((await heard(page)).at(-1)).toEqual({ type: 'cover', on: true })
  await back(page)
  await expect(app.locator('.sub')).toHaveCount(0)
  expect(await place()).toBe(before)
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'cover', on: false })
})

// The phone in the back offices. Chrome holds a sandboxed frame back by itself, Firefox does not: so here without one.
test('Rule_直接打开主页时点返回_外面的页面不动', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子')]
  await open(page)
  await page.evaluate(([app, id]) => {
    location.hash = 'before'
    location.hash = 'office'
    const frame = document.createElement('iframe')
    frame.src = `${app}/#/kols/${id}`
    document.querySelector('iframe')!.replaceWith(frame)
  }, [APP, a.id])
  await expect(app.locator('.sub .words')).toHaveText('饺子')
  await settled(page)
  await app.getByRole('button', { name: '返回' }).click()
  await settled(page)
  expect(new URL(page.url()).hash).toBe('#office')
  await expect(app.locator('.sub .words')).toHaveText('饺子')
})

test('Rule_连点两下返回_第二下不会落到下面的推荐上', async ({ page, app, api }) => {
  api.posts = [words(kol('山野厨房'), '饺子')]
  await open(page)
  await posts(app).locator('.name').click()
  await settled(page)
  const loads = () => api.calls.filter(c => c === 'GET /feed').length
  const before = loads()
  await app.locator('.back').evaluate(async (b: HTMLElement) => {
    const at = b.getBoundingClientRect()
    b.click()
    while (document.querySelector('.sub')) await new Promise(requestAnimationFrame)
    ;(document.elementFromPoint(at.left + 30, at.top + 30) as HTMLElement).click()
  })
  await settled(page)
  expect(loads()).toBe(before)
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect.poll(loads).toBe(before + 1)
})

test('Rule_10秒没有回应算失败_可以重试', async ({ page, app, api }) => {
  api.posts = [words(kol('山野厨房'), '饺子')]
  api.hold = call => (call === 'GET /feed' ? new Promise(() => {}) : undefined)
  await page.clock.install()
  await open(page)
  await expect.poll(() => api.calls).toContain('GET /feed')
  await page.clock.fastForward(5000)
  await settled(page)
  await expect(app.locator('.load-error')).toHaveCount(0)
  await page.clock.fastForward(5000)
  await expect(app.locator('.load-error')).toContainText('加载失败')
  api.hold = () => undefined
  await app.getByRole('button', { name: '重试' }).click()
  await expect(texts(app)).toHaveText(['饺子'])
})

test('Rule_加载失败可以重试_刷新失败保留旧列表', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子')]
  api.fail = call => (call === 'GET /feed' ? 'offline' : undefined)
  await open(page)
  await expect(app.locator('.load-error')).toContainText('加载失败')
  api.fail = () => undefined
  await app.getByRole('button', { name: '重试' }).click()
  await expect(texts(app)).toHaveText(['饺子'])

  api.posts = [words(a, '包子'), ...api.posts]
  api.fail = call => (call === 'GET /feed' ? 'offline' : undefined)
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect(app.locator('.notice')).toHaveText('刷新失败，请重试')
  await expect(texts(app)).toHaveText(['饺子'])
  api.fail = () => undefined
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect(texts(app)).toHaveText(['包子', '饺子'])
})

test('Rule_KOL主页的帖子晚到_正在看的简介不动', async ({ page, app, api }) => {
  const a = kol('山野厨房', { bio: Array.from({ length: 45 }, (_, i) => `第 ${i} 行`).join('\n') })
  api.posts = [words(a, '饺子')]
  await Promise.all([page.waitForResponse(r => mine(r.request())), open(page)])
  const [late, answer] = gate()
  api.hold = call => (call === 'GET /feed' ? late : undefined)
  await posts(app).locator('.name').click()
  const own = app.locator('.sub .posts')
  await settled(page)
  await own.getByRole('button', { name: '展开' }).click()
  await own.evaluate(e => e.scrollTo(0, 300))
  await expect(own.locator('.post')).toHaveCount(0)
  answer()
  await expect(own.locator('.post')).toHaveCount(1)
  expect(await own.evaluate(e => e.scrollTop)).toBe(300)
})

test('Rule_刷新时滑到底_刷新的结果不会丢', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = Array.from({ length: 40 }, (_, i) => words(a, `第 ${i} 条`))
  await open(page)
  await expect(posts(app)).toHaveCount(20)
  api.posts = [words(a, '新的'), ...api.posts]
  const [answered, answer] = gate()
  api.hold = call => (call === 'GET /feed' ? answered : undefined)
  await app.getByRole('tab', { name: '推荐' }).click()
  await app.locator('.posts').evaluate(e => e.scrollTo(0, e.scrollHeight))
  await page.waitForTimeout(300)
  answer()
  await expect(texts(app).first()).toHaveText('新的')
})

test('Rule_滑出屏幕的视频和关掉的全屏视频_不再下载', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [clip(a, '视频'), ...Array.from({ length: 12 }, (_, i) => words(a, `第 ${i} 条`))]
  await open(page)
  const v = posts(app).first().locator('video')
  const state = () => v.evaluate((v: HTMLVideoElement) => ({ src: v.getAttribute('src'), paused: v.paused, empty: v.networkState === v.NETWORK_EMPTY }))
  await expect.poll(async () => (await state()).paused).toBe(false)
  await app.locator('.posts').evaluate(e => e.scrollTo(0, 2000))
  await expect.poll(state).toEqual({ src: null, paused: true, empty: true })
  await app.locator('.posts').evaluate(e => e.scrollTo(0, 0))
  await expect.poll(async () => (await state()).paused).toBe(false)
  await expect(posts(app).locator('.disc')).toHaveCount(0)

  // Under the full screen the one in the list rests too, with its play mark.
  await posts(app).getByRole('button', { name: '播放视频' }).click()
  await expect.poll(state).toEqual({ src: null, paused: true, empty: true })
  await expect(posts(app).locator('.disc')).toHaveCount(1)
  const full = await app.locator('.viewer video').elementHandle()
  await back(page)
  await expect(app.locator('.viewer')).toHaveCount(0)
  expect(await full!.evaluate((v: HTMLVideoElement) => [v.networkState, v.paused])).toEqual([0, true])

  // The KOL's page covers the list too.
  await expect.poll(async () => (await state()).paused).toBe(false)
  await settled(page)
  await posts(app).first().locator('.name').click()
  await expect(app.locator('.sub')).toBeVisible()
  await expect.poll(() => app.locator('.feed video').evaluate(v => v.getAttribute('src'))).toBe(null)
})

test('Rule_两个视频都完整露出时播上面那个_刷新后也是', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  const film = (text: string) => ({ ...clip(a, text), media_sizes: [{ width: 640, height: 300 }] })
  api.posts = [film('一'), film('二')]
  const paused = () => posts(app).locator('video').evaluateAll(all => all.map(v => (v as HTMLVideoElement).paused))
  await open(page)
  await expect.poll(paused).toEqual([false, true])
  api.posts = [film('新的'), ...api.posts]
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect.poll(paused).toEqual([false, true, true])
})

test('Rule_顶部下拉刷新_横着滑图片不算', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子')]
  await open(page)
  await expect(texts(app)).toHaveText(['饺子'])
  api.posts = [words(a, '包子'), ...api.posts]
  const feeds = () => api.calls.filter(c => c === 'GET /feed').length, before = feeds()
  const drag = async (...path: [number, number][]) => {
    const list = app.locator('.posts')
    for (const [i, [clientX, clientY]] of path.entries()) await list.dispatchEvent(i ? 'touchmove' : 'touchstart', { touches: [{ identifier: 0, clientX, clientY }], cancelable: true })
    await list.dispatchEvent('touchend')
  }
  await drag([200, 100], [180, 105], [40, 400])
  await drag([200, 100], [200, 120], [200, 180]) // not far enough
  expect(feeds()).toBe(before)
  await drag([200, 100], [200, 120], [200, 400])
  await expect(texts(app)).toHaveText(['包子', '饺子'])

  // Further down the same movement only scrolls back up.
  api.posts = Array.from({ length: 15 }, (_, i) => words(a, `第 ${i} 条`))
  await app.getByRole('tab', { name: '推荐' }).click()
  await expect(posts(app)).toHaveCount(15)
  await app.locator('.posts').evaluate(e => e.scrollTo(0, 500))
  await drag([200, 100], [200, 120], [200, 400])
  await page.waitForTimeout(200)
  expect(feeds()).toBe(before + 2)
})

test('Rule_超过6行的文字先折叠_点展开看全部', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  const lines = (length: number) => words(a, Array.from({ length }, (_, i) => `第 ${i} 行`).join('\n'))
  api.posts = [lines(30), lines(6), lines(1)]
  await open(page)
  const long = texts(app).first()
  await expect(posts(app).getByRole('button', { name: '展开' })).toHaveCount(1)
  const height = () => long.evaluate(e => e.getBoundingClientRect().height)
  const line = await texts(app).last().evaluate(e => e.getBoundingClientRect().height)
  expect(await height()).toBeCloseTo(line * 6, 0)
  await posts(app).getByRole('button', { name: '展开' }).click()
  await expect(posts(app).getByRole('button', { name: '展开' })).toHaveCount(0)
  expect(await height()).toBeCloseTo(line * 30, 0)
})

test('Rule_列表里点获取资源_告诉外壳是哪个文件夹', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子'), clip(a, '包子')]
  await open(page)
  await posts(app).nth(1).getByRole('button', { name: '获取资源' }).click()
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'save', folder_id: api.posts[1].id })
})
