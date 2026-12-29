import type { Page } from '@playwright/test'
import { away, stay } from '../../e2e-away'
import { picture } from '../../e2e-picture'
import { expect, folder, gate, newVideo, openDrive, openFolder, openPlayer, openSheet, playing, sortBy, tab, test, time, video, type Api } from './shell'

test('AC28_新用户看到空白页_去发现切到发现', async ({ page, api: _ }) => {
  await openDrive(page)
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  await expect(page.getByText('在「发现」里看到喜欢的内容，点保存，它就会出现在这里')).toBeVisible()
  await page.getByRole('button', { name: '去发现' }).click()
  await expect(page.locator('.tabbar .on')).toHaveText('发现')
  await expect(page.frameLocator('iframe').getByRole('heading', { name: '发现' })).toBeVisible()
})

test('AC29_每行有图标名字和视频数_数量和点进去一致', async ({ page, api }) => {
  // More than the 100 of one page: the list has to be read to its end.
  const many = folder('健身入门', ...Array.from({ length: 120 }, (_, i) => video(`第${i + 1}天.mp4`)))
  api.folders = [many, folder('还没上传')]
  await openDrive(page)
  const row = page.locator('.rows li').first()
  await expect(row.locator('.icon')).toBeVisible()
  await expect(row.locator('.name')).toHaveText('健身入门')
  await expect(row).toContainText('120 个视频')
  await expect(page.locator('.rows li').nth(1)).toContainText('0 个视频')
  await row.click()
  await expect(page.locator('.sub .toolbar')).toContainText('120 个视频')
  await expect(page.locator('.cards li')).toHaveCount(120)
})

test('AC30_文件夹四种排序_重启后保留', async ({ page, api }) => {
  // By name: digits, Latin, Chinese by pinyin (a, di, zhang), and 第2 before 第10.
  const saved = ['第10季', '张三讲历史', 'Excel 技巧', '第2季', '100 部电影', '阿杰健身']
  api.folders = saved.map(name => folder(name))
  const names = page.locator('.rows .name')
  await openDrive(page)
  await expect(page.getByRole('button', { name: '排序：最近保存' })).toBeVisible()
  await expect(names).toHaveText(saved)

  const byName = ['100 部电影', 'Excel 技巧', '阿杰健身', '第2季', '第10季', '张三讲历史']
  await sortBy(page, '.pane:not(.off)', '最早保存')
  await expect(names).toHaveText([...saved].reverse())
  await sortBy(page, '.pane:not(.off)', '名字顺序')
  await expect(names).toHaveText(byName)
  await sortBy(page, '.pane:not(.off)', '名字倒序')
  await expect(names).toHaveText([...byName].reverse())

  await page.reload()
  await tab(page, '网盘')
  await expect(names).toHaveText([...byName].reverse())
})

test('AC31_删除一个文件夹_取消则不变', async ({ page, api }) => {
  api.folders = ['古装剧', '健身入门', 'Excel 技巧'].map(name => folder(name))
  const [, target] = api.folders
  const names = page.locator('.rows .name')
  const ask = async () => {
    await page.locator('.rows li').nth(1).getByRole('button', { name: '更多' }).click()
    await page.locator('.menu').getByText('删除').click()
    await expect(page.getByRole('dialog')).toContainText('删除「健身入门」？')
  }
  const inDialog = (name: string) => page.getByRole('dialog').getByRole('button', { name }).click()
  await openDrive(page)

  await ask()
  await inDialog('取消')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(names).toHaveCount(3)

  await ask()
  api.fail = call => (call.startsWith('DELETE') ? [500, 'INTERNAL'] : undefined)
  await inDialog('删除')
  await expect(page.getByRole('dialog')).toContainText('删除失败，请重试')
  await expect(names).toHaveCount(3)

  api.fail = () => undefined
  await inDialog('删除')
  await expect(names).toHaveText(['古装剧', 'Excel 技巧'])
  await expect(page.locator('.toolbar').first()).toContainText('2 个文件夹')
  expect(api.calls.filter(c => c.startsWith('DELETE'))).toEqual(Array(2).fill(`DELETE /saves/${target.id}`))
  await expect(page.locator('input[type=checkbox]')).toHaveCount(0)
})

test('AC32_文件列表显示封面或占位卡片_时长_文件名', async ({ page, api }) => {
  api.folders = [folder('古装剧',
    video('第1集.mp4', { duration_sec: 2791, cover_url: picture('cover', 960, 540) }),
    video('第2集.mp4', { duration_sec: 3725 }))]
  await openFolder(page, '古装剧')
  const [one, two] = [page.locator('.cards li').nth(0), page.locator('.cards li').nth(1)]
  await expect(one.locator('.title')).toHaveText('第1集.mp4')
  await expect(one.locator('.time')).toHaveText('46:31')
  await expect.poll(() => one.locator('img').evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(960)
  await expect(two.locator('.title')).toHaveText('第2集.mp4')
  await expect(two.locator('.time')).toHaveText('1:02:05')
  await expect(two.locator('img')).toHaveCount(0)
  await expect(two.locator('.cover')).toBeVisible()
})

test('AC68_视频封面_解密后显示_密钥不发给static', async ({ page, api }) => {
  const asked: string[] = []
  page.on('request', r => r.url().startsWith('https://static.test') && asked.push(r.url()))
  api.folders = [folder('古装剧', video('第1集.mp4', { cover_url: picture('cover', 960, 540) }))]
  await openFolder(page, '古装剧')
  await expect.poll(() => page.locator('.cards img').evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(960)
  expect(asked).toEqual(['https://static.test/cover/960x540.bin'])
})

test('AC33_文件三种排序_对所有文件夹生效_重启后保留', async ({ page, api }) => {
  const order = ['预告片.mp4', '第10集.mp4', '第2集.mp4']
  api.folders = [folder('古装剧', ...order.map(t => video(t))), folder('健身', video('第3天.mp4'), video('第20天.mp4'))]
  const titles = page.locator('.cards .title')
  await openFolder(page, '古装剧')
  await expect(page.locator('.sub').getByRole('button', { name: '排序：默认顺序' })).toBeVisible()
  await expect(titles).toHaveText(order)
  await sortBy(page, '.sub', '名字顺序')
  await expect(titles).toHaveText(['第2集.mp4', '第10集.mp4', '预告片.mp4'])
  await sortBy(page, '.sub', '名字倒序')
  await expect(titles).toHaveText(['预告片.mp4', '第10集.mp4', '第2集.mp4'])

  await openFolder(page, '健身') // opens the app anew
  await expect(titles).toHaveText(['第20天.mp4', '第3天.mp4'])
})

test('AC35_文件夹已不在网盘里_提示并刷新列表', async ({ page, api }) => {
  api.folders = [folder('古装剧', video('第1集.mp4')), folder('健身')]
  await openDrive(page)
  await expect(page.locator('.rows li')).toHaveCount(2)
  api.folders.shift()
  await page.locator('.rows').getByText('古装剧').click()
  await expect(page.getByRole('status')).toHaveText('该文件夹已不在你的网盘里')
  await expect(page.locator('.rows .name')).toHaveText(['健身'])
  await expect(page.locator('.sub')).toHaveCount(0)
})

test('AC35_视频已经不在了_提示并刷新列表', async ({ page, api }) => {
  api.folders = [folder('古装剧', video('第1集.mp4'), video('第2集.mp4'))]
  await openFolder(page, '古装剧')
  await expect(page.locator('.cards li')).toHaveCount(2)
  api.folders[0].videos.shift()
  await page.locator('.cards').getByText('第1集.mp4').click()
  await expect(page.getByRole('status')).toHaveText('视频已下架')
  await expect(page.locator('.cards .title')).toHaveText(['第2集.mp4'])
  await expect(page.locator('.player')).toHaveCount(0)
})

test('Rule_回到列表时重新取', async ({ page, api }) => {
  api.folders = [folder('古装剧', video('第1集.mp4'))]
  await openFolder(page, '古装剧')
  await page.locator('.cards').getByText('第1集.mp4').click()
  await expect(page.locator('.player')).toBeVisible()
  api.folders[0].videos.push(video('第2集.mp4'))
  api.folders[0].name = '古装剧（全）'
  await page.goBack()
  await expect(page.locator('.cards .title')).toHaveText(['第1集.mp4', '第2集.mp4'])
  await page.goBack()
  await expect(page.locator('.rows .name')).toHaveText(['古装剧（全）'])
})

const saves = (api: Api) => api.calls.filter(c => c !== 'GET /me')
const top = (page: Page, list: string) => page.locator(list).evaluate(e => e.scrollTop)
const scroll = (page: Page, list: string, to: number) => page.locator(list).evaluate((e, to) => e.scrollTo(0, to), to)

test('AC130_离开满30分钟回来_文件夹列表重新加载回到顶部_不满的不动', async ({ page, api }) => {
  api.folders = Array.from({ length: 30 }, (_, i) => folder(`文件夹 ${i}`))
  await page.clock.install()
  await openDrive(page)
  await expect(page.locator('.rows li')).toHaveCount(30)
  await scroll(page, '.pane:not(.off)', 600)
  api.folders[0].videos.push(newVideo('新的.mp4'))
  api.calls = []
  await away(page, 29)
  await stay(page, 50)
  expect(saves(api)).toEqual([])
  expect(await top(page, '.pane:not(.off)')).toBe(600)
  await away(page, 30)
  await expect(page.locator('.fresh')).toHaveCount(1)
  expect(await top(page, '.pane:not(.off)')).toBe(0)
  expect(saves(api)).toEqual(['GET /saves'])
})

test('AC130_回来时在别的tab_切到网盘时回到顶部_之后照旧停在原处', async ({ page, api }) => {
  api.folders = Array.from({ length: 30 }, (_, i) => folder(`文件夹 ${i}`))
  await page.clock.install()
  await openDrive(page)
  await expect(page.locator('.rows li')).toHaveCount(30)
  await scroll(page, '.pane:not(.off)', 600)
  await tab(page, '发现')
  api.calls = []
  await away(page, 30)
  await page.waitForTimeout(300)
  expect(saves(api)).toEqual([])
  await tab(page, '网盘')
  expect(await top(page, '.pane:not(.off)')).toBe(0)
  await scroll(page, '.pane:not(.off)', 600)
  await tab(page, '发现')
  await tab(page, '网盘')
  expect(await top(page, '.pane:not(.off)')).toBe(600)
})

test('AC130_回来时停在文件夹里_视频列表重新加载_位置不动_退出来的列表在顶部', async ({ page, api }) => {
  const opened = folder('古装剧', ...Array.from({ length: 20 }, (_, i) => video(`第${i + 1}集.mp4`)))
  api.folders = [...Array.from({ length: 30 }, (_, i) => folder(`文件夹 ${i}`)), opened]
  await page.clock.install()
  await openFolder(page, '古装剧')
  await expect(page.locator('.cards li')).toHaveCount(20)
  await scroll(page, '.sub', 900)
  opened.videos.push(newVideo('第21集.mp4'))
  await away(page, 30)
  await expect(page.locator('.cards li')).toHaveCount(21)
  await expect(page.locator('.cards .new')).toHaveText(['第21集.mp4'])
  expect(await top(page, '.sub')).toBe(900)
  await page.goBack()
  await expect(page.locator('.sub')).toHaveCount(0)
  expect(await top(page, '.pane:not(.off)')).toBe(0)
})

test('AC130_回来时停在播放页_视频不断_什么都不问', async ({ page, api }) => {
  const f = folder('古装剧', video('第1集.mp4'), video('第2集.mp4'))
  api.folders = [f]
  await page.clock.install()
  await openPlayer(page, f)
  const at = await time(page)
  api.calls = []
  await away(page, 30)
  await playing(page)
  expect(await time(page)).toBeGreaterThan(at)
  expect(saves(api)).toEqual([])
  f.videos.push(newVideo('第3集.mp4'))
  await page.goBack()
  await expect(page.locator('.cards li')).toHaveCount(3)
})

test('AC130_回来时开着保存弹窗_停在原来那一步', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  await page.clock.install()
  await openSheet(page, f)
  await page.getByRole('button', { name: '立即保存' }).click()
  await page.clock.runFor(1600)
  await expect(page.getByRole('button', { name: '立即查看' })).toBeVisible()
  api.calls = []
  await away(page, 30)
  await page.waitForTimeout(300)
  expect(saves(api)).toEqual([])
  await page.getByRole('button', { name: '立即查看' }).click()
  await expect(page.locator('.marked')).toContainText('家常菜合集')
})

test('Rule_先发后到的旧列表不覆盖新列表', async ({ page, api }) => {
  api.folders = [folder('旧名字')]
  await openDrive(page)
  await expect(page.locator('.rows li')).toHaveCount(1)
  const [late, release] = gate()
  api.hold = () => late
  await tab(page, '发现')
  await tab(page, '网盘')
  await expect.poll(() => api.calls.filter(c => c === 'GET /saves').length).toBe(2)
  api.hold = () => undefined
  api.folders[0].name = '新名字'
  await tab(page, '发现')
  await tab(page, '网盘')
  await expect(page.locator('.rows .name')).toHaveText(['新名字'])
  const answered = page.waitForResponse(/\/saves\?/)
  release()
  await answered
  await tab(page, '发现') // two frames later the late answer would have been drawn
  await expect(page.locator('.rows .name')).toHaveText(['新名字'])
})

test('Rule_离开的文件夹_迟到的应答不影响现在的页面', async ({ page, api }) => {
  api.folders = [folder('被删的'), folder('古装剧', video('第1集.mp4'))]
  await openDrive(page)
  const [gone] = api.folders
  const [late, release] = gate()
  api.hold = call => (call.includes(gone.id) ? late : undefined)
  await expect(page.locator('.rows li')).toHaveCount(2)
  api.folders.shift()
  await page.locator('.rows').getByText('被删的').click()
  await expect(page.locator('.sub')).toBeVisible()
  await page.goBack()
  await page.locator('.rows').getByText('古装剧').click()
  await expect(page.locator('.cards li')).toHaveCount(1)
  const answered = page.waitForResponse(r => r.url().includes(gone.id))
  release()
  await answered
  await page.locator('.cards').getByText('第1集.mp4').click()
  await expect(page.locator('.player')).toBeVisible()
  // One look: a retrying check would wait until a wrong notice has left by itself.
  expect(await page.getByRole('status').count()).toBe(0)
})

test('Rule_等播放应答时_连点只问一次_离开后不被拉回', async ({ page, api }) => {
  api.folders = [folder('古装剧', video('第1集.mp4'))]
  await openFolder(page, '古装剧')
  const plays = () => api.calls.filter(c => c.endsWith('/play')).length
  const [late, release] = gate()
  api.hold = call => (call.endsWith('/play') ? late : undefined)
  await page.locator('.cards li').click()
  await page.locator('.cards li').click()
  await expect(page.locator('.cards .spin')).toBeVisible()
  expect(plays()).toBe(1)
  // Back in the same folder the address is the same as before, but it is another visit.
  await page.goBack()
  await page.locator('.rows li').click()
  await expect(page.locator('.cards li')).toHaveCount(1)
  const answered = page.waitForResponse(/\/play$/)
  release()
  await answered
  await page.locator('.sub').getByRole('button', { name: /^排序/ }).click()
  await expect(page.locator('.menu')).toBeVisible()
  await expect(page.locator('.player')).toHaveCount(0)
})
