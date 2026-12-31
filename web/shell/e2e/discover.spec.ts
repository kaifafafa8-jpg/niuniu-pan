import type { Locator, Page } from '@playwright/test'
import { expect, folder, gate, heard, newVideo, openDiscover, openDrive, openPlayer, openSheet, say, sortBy, tab, test, video } from './shell'

const go = (page: Page) => page.locator('.sheet .go')
const names = (page: Page) => page.locator('.albums .name')
const onTab = (page: Page) => page.locator('.tabbar .on')
const ground = (row: Locator) => row.evaluate(e => getComputedStyle(e).backgroundColor)
// The red dot is drawn before the text, so no text shows if it is there.
const dot = (l: Locator) => l.evaluate(e => getComputedStyle(e, '::before')).then(({ content, width, height, backgroundColor }) => [content, width, height, backgroundColor])
const RED = ['""', '7px', '7px', 'rgb(181, 51, 51)']
const saves = (calls: string[]) => calls.filter(c => c === 'POST /saves')
const menu = async (page: Page, name: string, item: string) => {
  await page.locator('.albums li').filter({ hasText: name }).getByRole('button', { name: '更多' }).click()
  await page.locator('.menu').getByText(item, { exact: true }).click()
}

test('AC24_保存中_保存成功_立即查看_到网盘_发现页不重新加载', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  await openSheet(page, f)
  await go(page).click()
  await expect(go(page)).toHaveText('保存中')
  await expect(go(page)).toHaveText('保存成功')
  await expect(onTab(page)).toHaveText('发现')
  await go(page).getByText('立即查看').click()
  await expect(onTab(page)).toHaveText('网盘')
  await expect(names(page)).toHaveText(['家常菜合集'])
  await expect(page.locator('.sheet')).toHaveCount(0)

  // A page loaded anew would have heard auth once more, and nothing before it.
  await tab(page, '发现')
  expect((await heard(page)).map(m => m.type)).toEqual(['auth', 'owned', 'home'])
})

test('AC25_只理会发现页自己发来的消息', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  await openDiscover(page)
  const save = { type: 'save', folder_id: f.id }
  // From the right window but another origin, as after the page in it was led away; then the other way round.
  await page.evaluate(data => dispatchEvent(new MessageEvent('message', { data, origin: 'https://evil.test', source: document.querySelector('iframe')!.contentWindow })), save)
  await page.evaluate(() => document.body.append(Object.assign(document.createElement('iframe'), { src: 'https://discover.test/', name: 'other' })))
  await expect.poll(() => page.frame('other')?.locator('h1').count()).toBe(1)
  await page.frame('other')!.evaluate(m => parent.postMessage(m, '*'), save)
  const types = ['save', 'buy', 'view']
  for (const type of types)
    for (const folder_id of ['', 'abc', `${f.id}/../../videos/1`, null]) await say(page, { type, folder_id })
  await expect(page.locator('.tabbar .on')).toHaveText('发现')
  // A page the user is not looking at opens nothing.
  await tab(page, '我的')
  await page.getByRole('button', { name: '我知道了' }).click()
  for (const type of types) await say(page, { type, folder_id: f.id })
  await expect(page.locator('.tabbar .on')).toHaveText('我的')
  await tab(page, '发现')
  await expect(page.locator('.sheet')).toHaveCount(0)
  expect(api.calls.filter(c => c.includes('/folders/'))).toEqual([])
  expect(await page.frame('other')!.evaluate(() => (window as any).heard)).toEqual([])

  await say(page, save)
  await expect(page.locator('.sheet h2')).toBeVisible()
})

test('Rule_发现页只有两项权限_浮窗开着时不再开第二个', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4')), other = folder('猫片', video('橘猫.mp4'))
  api.published = [f, other]
  await openSheet(page, f)
  // Without allow-top-navigation a script slipped into a post cannot lead the shell to a look-alike.
  await expect(page.locator('iframe')).toHaveAttribute('sandbox', 'allow-scripts allow-same-origin')
  await say(page, { type: 'save', folder_id: other.id })
  await page.waitForTimeout(300)
  expect(api.calls.filter(c => c.includes('/folders/'))).toEqual([`GET /folders/${f.id}`])
})

test('Rule_浮窗滑出来的时候_点击不会关掉它_也不会落到下面的发现页', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  await openDiscover(page)
  // Asked at the first moment the sheet is there: the second half of a double tap comes that early.
  const hit = page.evaluate(() => new Promise<string>(done => {
    const look = () => (document.querySelector('.sheet-enter-active') ? done(document.elementFromPoint(200, 100)!.className) : requestAnimationFrame(look))
    look()
  }))
  await say(page, { type: 'save', folder_id: f.id })
  expect(await hit).toContain('discover') // its section, not the iframe in it
})

test('Rule_发现页不在眼前就移出屏幕_里面的视频才会停', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.folders = [f]
  const edge = () => page.locator('iframe').evaluate(e => e.getBoundingClientRect().right)
  await openDiscover(page)
  expect(await edge()).toBe(390)
  await tab(page, '网盘')
  expect(await edge()).toBeLessThanOrEqual(0)
  await tab(page, '发现')
  expect(await edge()).toBe(390)
})

test('Rule_每次启动只加载一次发现页_先答到它的地址也一样', async ({ page, api }) => {
  await openDiscover(page)
  api.hold = call => (call === 'GET /me' ? page.waitForTimeout(300) : undefined)
  let loads = 0
  page.on('request', r => { if (r.url().startsWith(api.find)) loads++ })
  await page.reload()
  await expect(page.frameLocator('iframe').locator('h1')).toBeVisible()
  expect(loads).toBe(1)
})

test('Rule_在文件夹里重新载入_返回到网盘', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.folders = [f]
  await openDiscover(page)
  await tab(page, '网盘')
  await names(page).click()
  await page.reload()
  await expect(page.locator('.cards li')).toHaveCount(1)
  // 发现 is not below the folder: a video there would play on, out of sight.
  expect(await page.locator('iframe').evaluate(e => e.getBoundingClientRect().right)).toBeLessThanOrEqual(0)
  await page.goBack()
  await expect(names(page)).toHaveText(['家常菜合集'])
  await expect(page.locator('.tabbar .on')).toHaveText('网盘')
})

test('AC51_浮窗写明谁分享了几个视频_视频横排_点了才保存', async ({ page, api }) => {
  const f = folder('家常菜合集', ...Array.from({ length: 23 }, (_, i) => video(`第${i + 1}集.mp4`)))
  api.published = [f]
  await openSheet(page, f)
  await expect(page.locator('.sheet h2')).toHaveText('山野厨房 给你分享了 23 个视频')
  await expect(page.locator('.sheet')).toContainText('保存后，即可观看')
  await expect(page.locator('.shelf .title')).toHaveCount(20)
  await expect(page.locator('.shelf .rest')).toHaveText('还有 3 个')
  // Measured at one moment: the sheet may still be sliding in.
  const [first, second] = await page.locator('.shelf li').evaluateAll(all => all.map(e => e.getBoundingClientRect()).map(({ top, left, right }) => ({ top, left, right })))
  expect(second.top).toBe(first.top)
  expect(second.left).toBeGreaterThan(first.right)

  await expect(go(page)).toHaveText('立即保存')
  await page.getByRole('button', { name: '关闭' }).click()
  await expect(page.locator('.sheet')).toHaveCount(0)
  expect(saves(api.calls)).toEqual([])
})

test('AC51_加载失败可以重试', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  api.fail = call => (call.includes('/folders/') ? 'offline' : undefined)
  await openDiscover(page)
  await say(page, { type: 'save', folder_id: f.id })
  await expect(page.locator('.sheet')).toContainText('加载失败')
  await expect(go(page)).toBeDisabled()
  api.fail = () => undefined
  await page.locator('.sheet').getByText('重试').click()
  await expect(page.locator('.sheet h2')).toContainText('1 个视频')
})

test('Rule_内容已下架_浮窗里不能保存', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  await openDiscover(page)
  await say(page, { type: 'save', folder_id: f.id })
  await expect(page.locator('.sheet')).toContainText('内容已下架，无法保存')
  await expect(go(page)).toBeDisabled()
  await page.getByRole('button', { name: '关闭' }).click()

  // Taken down while the sheet was open.
  api.published = [f]
  await say(page, { type: 'save', folder_id: f.id })
  await expect(go(page)).toBeEnabled()
  api.published = []
  await go(page).click()
  await expect(page.locator('.sheet')).toContainText('内容已下架，无法保存')
  await expect(go(page)).toBeDisabled()
})

test('AC52_立即查看_排序变为最近保存_高亮_不打开文件夹', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.folders = [folder('B'), folder('A')]
  api.published = [f]
  await openDrive(page)
  await sortBy(page, '.pane:not(.off)', '名字顺序')
  await expect(names(page)).toHaveText(['A', 'B'])
  await tab(page, '发现')

  // The second round is a repeated save, of a folder that has moved down since.
  for (const others of [['B', 'A'], ['C', 'B', 'A']]) {
    if (others.length === 3) api.folders = [folder('C'), ...api.folders]
    await say(page, { type: 'save', folder_id: f.id })
    await go(page).click()
    await go(page).getByText('立即查看').click()
    await expect(page.getByRole('button', { name: '排序：最近保存' })).toBeVisible()
    await expect(names(page)).toHaveText(['家常菜合集', ...others])
    await expect(page.locator('.albums .marked .name')).toHaveText('家常菜合集')
    expect(await ground(page.locator('.albums li').first())).not.toBe(await ground(page.locator('.albums li').last()))
    await expect(page.locator('.notice')).toHaveCount(0)
    await expect(page).toHaveURL(/#\/$/)
    await tab(page, '发现')
  }
})

test('AC52_置顶的文件夹很多_刚保存的滚动到眼前', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.folders = Array.from({ length: 20 }, (_, i) => ({ ...folder(`置顶 ${i}`), pinned: true }))
  api.published = [f]
  await openSheet(page, f)
  await go(page).click()
  await go(page).getByText('立即查看').click()
  await expect(names(page).last()).toHaveText('家常菜合集')
  await expect(page.locator('.albums .marked')).toBeInViewport()
})

test('AC53_置顶在最前_有标识_列表不断开_四种排序都一样', async ({ page, api }) => {
  api.folders = ['d', 'b', 'c', 'a'].map(name => folder(name))
  await openDrive(page)
  await menu(page, 'a', '置顶')
  await expect(names(page)).toHaveText(['a', 'd', 'b', 'c'])
  await menu(page, 'b', '置顶')
  await expect(names(page)).toHaveText(['b', 'a', 'd', 'c'])

  const rows = page.locator('.albums li')
  await expect(rows.filter({ hasText: '置顶' }).locator('.name')).toHaveText(['b', 'a'])
  // One list, two in a row.
  const boxes = await rows.evaluateAll(all => all.map(e => e.getBoundingClientRect()).map(r => [r.top, r.left]))
  expect(boxes.map(b => [boxes.findIndex(o => o[0] === b[0]), boxes.findIndex(o => o[1] === b[1])])).toEqual([[0, 0], [0, 1], [2, 0], [2, 1]])

  for (const [order, expected] of [
    ['最早保存', ['a', 'b', 'c', 'd']], ['名字顺序', ['a', 'b', 'c', 'd']], ['名字倒序', ['b', 'a', 'd', 'c']], ['最近保存', ['b', 'a', 'd', 'c']],
  ] as const) {
    await sortBy(page, '.pane:not(.off)', order)
    await expect(names(page)).toHaveText(expected)
  }

  await menu(page, 'a', '取消置顶')
  await expect(names(page)).toHaveText(['b', 'd', 'c', 'a'])
  await page.reload()
  await tab(page, '网盘')
  await expect(names(page)).toHaveText(['b', 'd', 'c', 'a'])
})

test('Rule_置顶失败有提示_列表不变', async ({ page, api }) => {
  api.folders = [folder('a'), folder('b')]
  api.fail = call => (call.endsWith('/pin') ? 'offline' : undefined)
  await openDrive(page)
  await menu(page, 'b', '置顶')
  await expect(page.locator('.notice')).toHaveText('操作失败，请重试')
  await expect(names(page)).toHaveText(['a', 'b'])
})

test('AC54_有更新的文件夹有提示_打开之后消失', async ({ page, api }) => {
  api.folders = [folder('健身入门', video('第1天.mp4'), newVideo('第2天.mp4')), folder('没有新的', video('旧.mp4'))]
  await openDrive(page)
  const rows = page.locator('.albums .muted')
  await expect(rows).toHaveText(['2 个视频有更新', '1 个视频'])
  expect(await dot(page.locator('.fresh'))).toEqual(RED)
  await names(page).first().click()
  await expect(page.locator('.cards li')).toHaveCount(2)
  await page.goBack()
  await expect(rows).toHaveText(['2 个视频', '1 个视频'])
  await page.reload()
  await tab(page, '网盘')
  await expect(rows).toHaveText(['2 个视频', '1 个视频'])
})

test('AC54_列表还在刷新时打开另一个_回来也不再提示', async ({ page, api }) => {
  api.folders = [folder('甲', newVideo('1.mp4')), folder('乙', newVideo('2.mp4'))]
  await openDrive(page)
  await names(page).first().click()
  await expect(page.locator('.cards li')).toHaveCount(1)
  // Asked before 乙 is opened, answered after; and the next answer takes its time too.
  const [first, answerFirst] = gate(), [second, answerSecond] = gate()
  let waits = [first, second]
  api.hold = call => (call === 'GET /saves' ? waits.shift() : undefined)
  await page.goBack()
  await names(page).last().click()
  await expect(page.locator('.cards .new')).toHaveText('2.mp4')
  answerFirst()
  await page.waitForTimeout(200)
  await page.goBack()
  await expect(page.locator('.albums .muted')).toHaveText(['1 个视频', '1 个视频'])
  answerSecond()
})

test('AC55_新视频有红点_播放页也有_回来还在_下次打开就没有', async ({ page, api }) => {
  const f = folder('健身入门', video('第1天.mp4'), newVideo('第2天.mp4'), newVideo('第3天.mp4'))
  api.folders = [f]
  await openPlayer(page, f)
  await expect(page.locator('.queue .new')).toHaveText(['第2天.mp4', '第3天.mp4'])
  expect(await dot(page.locator('.queue .new').first())).toEqual(RED)
  await page.reload()
  await expect(page.locator('.queue .new')).toHaveText(['第2天.mp4', '第3天.mp4'])
  await page.goBack()
  await expect(page.locator('.cards .new')).toHaveText(['第2天.mp4', '第3天.mp4'])
  expect(await dot(page.locator('.cards .new').first())).toEqual(RED)
  await page.reload()
  await expect(page.locator('.cards .new')).toHaveText(['第2天.mp4', '第3天.mp4'])
  await page.goBack()
  await tab(page, '网盘')
  await names(page).click()
  await expect(page.locator('.cards li')).toHaveCount(3)
  await expect(page.locator('.cards .new')).toHaveCount(0)
})

test('AC55_保存时还没有视频_之后的第一个视频是新的', async ({ page, api }) => {
  const f = folder('家常菜合集')
  api.published = [f]
  await openSheet(page, f)
  await go(page).click()
  await go(page).getByText('立即查看').click()
  await expect(page.locator('.albums .muted')).toHaveText('0 个视频')
  f.videos.push(newVideo('红烧肉.mp4'))
  await tab(page, '发现')
  await tab(page, '网盘')
  await expect(page.locator('.albums .muted')).toHaveText('1 个视频有更新')
  await names(page).click()
  await expect(page.locator('.cards .new')).toHaveText('红烧肉.mp4')
})

test('AC55_列表还没刷新就再点进去_也没有红点', async ({ page, api }) => {
  api.folders = [folder('健身入门', newVideo('第1天.mp4'))]
  await openDrive(page)
  await names(page).click()
  await expect(page.locator('.cards .new')).toHaveCount(1)
  api.fail = call => (call === 'GET /saves' ? 'offline' : undefined)
  await page.goBack()
  await expect(page.locator('.albums .fresh')).toHaveCount(0)
  await names(page).click()
  await expect(page.locator('.cards li')).toHaveCount(1)
  await expect(page.locator('.cards .new')).toHaveCount(0)
})

test('AC56_关掉浮窗_告诉发现页接着播_返回键也能关', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  await openSheet(page, f)
  await page.goBack()
  await expect(page.locator('.sheet')).toHaveCount(0)
  await expect(onTab(page)).toHaveText('发现')
  await expect.poll(async () => (await heard(page)).map(m => m.type)).toEqual(['auth', 'resume'])
})

test('AC56_大图和视频打开时收起底部的tab_到了网盘照样有', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  await openDiscover(page)
  await say(page, { type: 'cover', on: true })
  await expect(page.locator('.tabbar')).toBeHidden()
  await say(page, { type: 'save', folder_id: f.id })
  await go(page).click()
  await go(page).getByText('立即查看').click()
  await expect(onTab(page)).toHaveText('网盘')
  await expect(page.locator('.tabbar')).toBeVisible()
  // The real page closes the picture then, and says so.
  await tab(page, '发现')
  await expect(page.locator('.tabbar')).toBeHidden()
  await say(page, { type: 'cover', on: false })
  await expect(page.locator('.tabbar')).toBeVisible()
})

test('Rule_保存途中关掉浮窗_保存照常完成_人不被带走', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  const [answered, answer] = gate()
  api.hold = call => (call === 'POST /saves' ? answered : undefined)
  await openSheet(page, f)
  await go(page).click()
  await expect(go(page)).toHaveText('保存中')
  await go(page).click() // a second tap is not a second save
  await page.getByRole('button', { name: '关闭' }).click()
  answer()
  await expect(page.locator('.sheet')).toHaveCount(0)
  // Longer than the two steps the sheet would still have shown.
  await page.waitForTimeout(2000)
  await expect(onTab(page)).toHaveText('发现')
  expect(saves(api.calls)).toHaveLength(1)
  await tab(page, '网盘')
  await expect(names(page)).toHaveText(['家常菜合集'])
  await expect(page.locator('.marked')).toHaveCount(0)
})

test('Rule_保存失败可以再点一次', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  api.fail = call => (call === 'POST /saves' ? 'offline' : undefined)
  await openSheet(page, f)
  await go(page).click()
  await expect(page.locator('.sheet .err')).toHaveText('保存失败，请重试')
  api.fail = () => undefined
  await go(page).click()
  await expect(go(page)).toHaveText('立即查看')
  await expect(page.locator('.sheet .err')).toHaveCount(0)
})

test('Rule_发现页10秒没有回应_显示加载失败_可以重试', async ({ page, context, api: _ }) => {
  let silent = true
  await context.route('https://discover.test/', r => (silent ? r.fulfill({ contentType: 'text/html', body: '' }) : r.fallback()))
  await page.clock.install()
  await page.goto('/')
  await expect(page.locator('.discover')).toContainText('加载中…')
  await page.clock.fastForward(5000)
  await page.waitForTimeout(300)
  await expect(page.locator('.discover')).toContainText('加载中…')
  await page.clock.fastForward(5000)
  await expect(page.locator('.discover')).toContainText('加载失败')
  silent = false
  await page.locator('.discover').getByText('重试').click()
  await expect(page.frameLocator('iframe').getByRole('heading', { name: '发现' })).toBeVisible()
  await expect(page.locator('.discover p')).toHaveCount(0)
})
