import { back, clip, expect, gate, heard, images, kol, open, posts, settled, tell, test, texts, words } from './page'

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

test('Rule_连点关注_等上一个请求回来才发下一个', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子')]
  const [answered, answer] = gate()
  await open(page)
  const button = posts(app).locator('.follow')
  await expect(button).toHaveText('关注')
  api.hold = call => (call.endsWith('/follow') ? answered : undefined)
  await button.click()
  await expect(button).toHaveText('已关注')
  await button.click()
  await expect(button).toHaveText('已关注')
  answer()
  await expect(async () => {
    await button.click()
    await expect(button).toHaveText('关注', { timeout: 100 })
  }).toPass()
  await expect.poll(() => api.calls.filter(c => c.includes('/follow') && !c.startsWith('GET'))).toEqual([`PUT /kols/${a.id}/follow`, `DELETE /kols/${a.id}/follow`])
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

test('Rule_顶部下拉刷新_横着滑图片不算', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子')]
  await open(page)
  await expect(texts(app)).toHaveText(['饺子'])
  api.posts = [words(a, '包子'), ...api.posts]
  const drag = async (...path: [number, number][]) => {
    const list = app.locator('.posts')
    for (const [i, [clientX, clientY]] of path.entries()) await list.dispatchEvent(i ? 'touchmove' : 'touchstart', { touches: [{ identifier: 0, clientX, clientY }], cancelable: true })
    await list.dispatchEvent('touchend')
  }
  await drag([200, 100], [180, 105], [40, 400])
  await drag([200, 100], [200, 120], [200, 180]) // not far enough
  expect(api.calls.filter(c => c === 'GET /feed')).toHaveLength(1)
  await drag([200, 100], [200, 120], [200, 400])
  await expect(texts(app)).toHaveText(['包子', '饺子'])
})

test('Rule_长文字先折叠_点展开看全部', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, Array.from({ length: 30 }, (_, i) => `第 ${i} 行`).join('\n')), words(a, '短的')]
  await open(page)
  const long = texts(app).first()
  await expect(posts(app).getByRole('button', { name: '展开' })).toHaveCount(1)
  const height = () => long.evaluate(e => e.clientHeight)
  const folded = await height()
  await posts(app).getByRole('button', { name: '展开' }).click()
  await expect(posts(app).getByRole('button', { name: '展开' })).toHaveCount(0)
  expect(await height()).toBeGreaterThan(folded * 4)
})

test('Rule_列表里点获得资源_告诉外壳是哪个文件夹', async ({ page, app, api }) => {
  const a = kol('山野厨房')
  api.posts = [words(a, '饺子'), clip(a, '包子')]
  await open(page)
  await posts(app).nth(1).getByRole('button', { name: '获得资源' }).click()
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'save', folder_id: api.posts[1].folder.id })
})
