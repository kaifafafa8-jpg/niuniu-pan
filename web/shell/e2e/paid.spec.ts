import type { Page } from '@playwright/test'
import { away } from '../../e2e-away'
import { picture as stand } from '../../e2e-picture'
import { comeBack, expect, folder, gate, heard, kol, newVideo, openDiscover, openDrive, paid, picture, playing, say, sortBy, tab, test, video, type Folder } from './shell'

const sheet = (page: Page) => page.locator('.sheet')
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const names = (page: Page) => page.locator('.sub .albums .name')
const kols = (page: Page) => page.locator('.pane:not(.off) .rows .name')
const parts = (page: Page) => page.locator('.pane:not(.off)').getByRole('tab')
const kept = (page: Page) => page.evaluate(() => JSON.parse(localStorage.getItem('order') ?? 'null'))
const posts = (calls: string[]) => calls.filter(c => c === 'POST /orders').length
const menu = async (page: Page, list: string, name: string, item: string) => {
  await page.locator(`${list} li`).filter({ hasText: name }).getByRole('button', { name: '更多' }).click()
  await page.locator('.menu').getByText(item, { exact: true }).click()
}

const chef = kol('山野厨房', { bio: '一个人做饭\n也要好好吃', fans: 12_800 }), cat = kol('橘猫日记'), coach = kol('阿杰健身')

// 购买资源 under a post.
async function openBuy(page: Page, f: Folder) {
  await openDiscover(page)
  await say(page, { type: 'buy', folder_id: f.id })
  await expect(sheet(page).getByRole('heading')).toHaveText('请选择支付方式')
}
// 确认支付 ignores a tap in its first 0.4 seconds.
async function confirm(page: Page) {
  await page.waitForTimeout(450)
  await button(page, '确认支付').click()
}
async function pay(page: Page) {
  await confirm(page)
  await expect(sheet(page)).toContainText('等待支付结果')
}
// The list of KOLs in 已购买, and the folders of one of them.
async function openBought(page: Page, name?: string) {
  await openDrive(page)
  await parts(page).getByText('已购买').click()
  if (name) await kols(page).getByText(name, { exact: true }).click()
}

test('AC133_购买资源_直接选支付方式_写着资源KOL和价格_付的就是它', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = [f] // and the user is a member: that does not help here
  await openBuy(page, f)
  await expect(page.locator('.bill')).toContainText('家常菜 100 道山野厨房')
  await expect(page.locator('.bill b')).toHaveText('¥50')
  await expect(button(page, '返回')).toHaveCount(0) // there are no plans before it
  await page.getByRole('radio', { name: '支付宝' }).click()
  const left = page.waitForRequest('https://pay.test/**')
  await pay(page)
  await left
  await expect(sheet(page)).toContainText('到账后自动放进网盘')
  expect(api.orders).toMatchObject([{ folder_id: f.id, price: 50, method: 'alipay' }])
  expect(api.orders[0]).not.toHaveProperty('from')
  expect(api.orders[0]).not.toHaveProperty('months')
})

test('AC133_价格刚变过_先显示新价格_再点一次才下单', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  const clock = (second: number) => page.clock.setFixedTime(Date.UTC(2026, 11, 31, 0, 0, second))
  api.published = [f]
  await clock(0)
  await openBuy(page, f)
  await expect(page.locator('.bill b')).toHaveText('¥50')
  f.price = 80
  await clock(1)
  await button(page, '确认支付').click()
  await expect(page.getByRole('alert')).toHaveText('价格刚有变化，请看过再付')
  await expect(page.locator('.bill b')).toHaveText('¥80')
  expect(api.orders).toEqual([])
  expect(await kept(page)).toBe(null)
  await button(page, '确认支付').click() // the second half of a double tap: too soon to have read it
  await clock(2)
  await button(page, '确认支付').click()
  await expect(sheet(page)).toContainText('等待支付结果')
  expect(api.orders).toMatchObject([{ price: 80 }])
  expect(posts(api.calls)).toBe(2)
})

test('AC133_点确认时看到的是旧价格_不按新价格下单', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = [f]
  await openBuy(page, f)
  await pay(page)
  // That order is over, and the page has not heard of it yet, nor of the new price.
  const [price, showPrice] = gate(), [closed, tellClosed] = gate()
  api.hold = call => (call.startsWith('GET /folders/') ? price : call.startsWith('GET /orders/') ? closed : undefined)
  api.orders[0].status = 'closed'
  f.price = 80
  await button(page, '重新支付').click()
  await confirm(page)
  await expect(button(page, '正在下单…')).toBeVisible()
  showPrice()
  await expect(page.locator('.bill b')).toHaveText('¥80')
  tellClosed()
  await expect(page.getByRole('alert')).toHaveText('价格刚有变化，请看过再付')
  expect(api.orders).toHaveLength(1)
})

test('AC133_没付又来付_还是那一单那个价格', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = [f]
  await openBuy(page, f)
  await pay(page)
  f.price = 80
  await button(page, '重新支付').click()
  await expect(page.locator('.bill b')).toHaveText('¥50')
  await pay(page)
  await button(page, '关闭').click()
  await say(page, { type: 'buy', folder_id: f.id })
  await expect(page.locator('.bill b')).toHaveText('¥50')
  await pay(page)
  expect(posts(api.calls)).toBe(3)
  expect(api.orders).toMatchObject([{ price: 50 }])
  expect((await kept(page)).all).toHaveLength(1)

  // Its half hour is over: a new one, at the price of now.
  api.orders[0].status = 'closed'
  await comeBack(page)
  await expect(page.locator('.notice')).toHaveText('订单已超时，没有收到付款')
  await expect(sheet(page)).toHaveCount(0)
  await say(page, { type: 'buy', folder_id: f.id })
  await expect(page.locator('.bill b')).toHaveText('¥80')
  await pay(page)
  expect(api.orders).toMatchObject([{ status: 'closed' }, { price: 80, status: 'pending' }])
})

test('AC133_文件夹是空的_已下架的_说明原因_不能付', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道')
  api.published = [f]
  await openBuy(page, f)
  await expect(page.locator('.bill')).toContainText('里面暂时没有内容，不能购买')
  await expect(button(page, '确认支付')).toBeDisabled()
  f.videos.push(video('红烧肉.mp4'))
  await button(page, '重试').click()
  await expect(page.locator('.bill b')).toHaveText('¥50')

  // Emptied, then taken down, while the sheet is open.
  f.videos = []
  await confirm(page)
  await expect(page.locator('.bill')).toContainText('里面暂时没有内容，不能购买')
  f.videos.push(video('红烧肉.mp4'))
  await button(page, '重试').click()
  await expect(page.locator('.bill b')).toHaveText('¥50')
  api.published = []
  await confirm(page)
  await expect(page.locator('.bill')).toHaveText('内容已下架，无法购买')
  await expect(button(page, '确认支付')).toBeDisabled()
  await expect(page.getByRole('alert')).toHaveCount(0)
  await button(page, '关闭').click()
  await say(page, { type: 'buy', folder_id: f.id })
  await expect(page.locator('.bill')).toHaveText('内容已下架，无法购买')
  expect(api.orders).toEqual([])
})

test('AC133_已经买过的_直接带他去看', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = api.bought = [f]
  await openDiscover(page)
  await say(page, { type: 'buy', folder_id: f.id })
  await expect(page.locator('.notice')).toHaveText('这个资源你已经买过了')
  await expect(page).toHaveURL(new RegExp(`#/bought/${chef.id}$`))
  await expect(page.locator('.albums .marked .name')).toHaveText('家常菜 100 道')
  await expect(sheet(page)).toHaveCount(0)
  expect(await heard(page)).toContainEqual({ type: 'owned', folder_id: f.id, on: true }) // 发现 did not know

  // Bought on another phone while the sheet was open here.
  api.bought = []
  await openBuy(page, f)
  api.bought = [f]
  await confirm(page)
  await expect(page).toHaveURL(new RegExp(`#/bought/${chef.id}$`))
  await expect(page.locator('.albums .marked .name')).toHaveText('家常菜 100 道')
  expect(api.orders).toEqual([])
})

test('AC66_买资源时支付没接上_提示并留在原处', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = [f]
  await openBuy(page, f)
  api.fail = call => (call === 'POST /orders' ? [404, 'NOT_FOUND'] : undefined)
  await confirm(page)
  await expect(page.getByRole('alert')).toHaveText('支付还没有开放，请联系管理员开通')
  await expect(page.locator('.bill b')).toHaveText('¥50')
  expect(await kept(page)).toBe(null)
})

test('AC134_买到之后_显示凭证_查看资源到他的文件夹列表_高亮不打开', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.bought = [paid(chef, 'A', video('1.mp4')), { ...paid(chef, 'B', video('2.mp4')), pinned: true }]
  api.published = [f]
  await openBought(page, '山野厨房')
  await sortBy(page, '.sub', '名字倒序')
  await openBuy(page, f)
  await pay(page)
  api.pay()
  await comeBack(page)
  await expect(sheet(page).getByRole('heading')).toHaveText('支付成功')
  for (const text of ['山野厨房，家常菜 100 道', api.recovery, 'help@example.com', '资源购买永久有效，请截图保存用户凭证。换手机或重装 App 后，用恢复码或这张二维码找回账号和已购资源。'])
    await expect(sheet(page)).toContainText(text)
  await expect(sheet(page).getByRole('img', { name: '恢复码的二维码' })).toBeVisible()
  await button(page, '查看资源').click()

  await expect(page).toHaveURL(new RegExp(`#/bought/${chef.id}$`))
  await expect(page.locator('.sub').getByRole('button', { name: '排序：最近购买' })).toBeVisible()
  await expect(names(page)).toHaveText(['B', '家常菜 100 道', 'A'])
  await expect(page.locator('.albums .marked .name')).toHaveText('家常菜 100 道')
  await expect(page.locator('.sub .fresh')).toHaveCount(0)
  expect(await heard(page)).toEqual([expect.objectContaining({ type: 'auth' }), { type: 'owned', folder_id: f.id, on: true }, { type: 'home' }])
  expect(await kept(page)).toBe(null)
  // Step by step back: his folders, the KOLs, never the sheet.
  await page.goBack()
  await expect(kols(page)).toHaveText(['山野厨房'])
  await expect(sheet(page)).toHaveCount(0)
})

test('AC134_付款结果出来时开着别的文件夹_查看资源也到得了_返回键不会回到那里', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = [f]
  api.bought = [paid(cat, '橘猫写真', picture(800, 600))]
  await openBuy(page, f)
  await pay(page)
  await button(page, '关闭').click()
  await tab(page, '网盘')
  await parts(page).getByText('已购买').click()
  await kols(page).click()
  await names(page).click()
  await expect(page.locator('.stream img')).toHaveCount(1)
  api.pay()
  await comeBack(page)
  await button(page, '查看资源').click()
  await expect(page).toHaveURL(new RegExp(`#/bought/${chef.id}$`))
  await expect(page.locator('.sub .marked .name')).toHaveText('家常菜 100 道')
  await page.goBack()
  await expect(kols(page)).toHaveText(['山野厨房', '橘猫日记'])
  expect(await page.evaluate(() => history.state.back)).toBe(null)
})

test('AC134_会员和资源两笔都在等_各有各的结果_会员的还能回到那个视频', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4')), late = paid(chef, '下饭菜', video('回锅肉.mp4'))
  api.member = false
  api.published = [f, late]
  api.folders = [folder('古装剧', video('第1集.mp4'))]
  await openDrive(page)
  await page.locator('.pane .albums .name').click()
  await page.locator('.cards').getByText('第1集.mp4').click()
  await button(page, '继续').click()
  await pay(page)
  await button(page, '关闭').click()
  await page.goBack()
  await tab(page, '发现')
  for (const one of [f, late]) {
    await say(page, { type: 'buy', folder_id: one.id })
    await pay(page)
    await button(page, '关闭').click()
  }
  expect((await kept(page)).all).toHaveLength(3)

  const me = () => api.calls.filter(c => c === 'GET /me').length
  const before = me()
  api.pay(api.orders[1])
  api.orders[2].status = 'refund'
  await comeBack(page)
  await expect(sheet(page)).toContainText('支付成功山野厨房，家常菜 100 道')
  expect(api.member).toBe(false)
  await button(page, '关闭').click()
  await comeBack(page)
  await expect(sheet(page)).toContainText('没有把「下饭菜」放进网盘')
  await button(page, '我知道了').click()
  await expect(sheet(page)).toHaveCount(0)
  api.pay(api.orders[0])
  await comeBack(page)
  await expect(sheet(page)).toContainText('支付成功大会员剩余 30 天')
  expect(me()).toBeGreaterThan(before)
  await button(page, '我知道了').click()
  await playing(page)
  expect(await kept(page)).toBe(null)
})

test('AC133_等着的这一单超时_别的单还在等_也告诉用户', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4')), other = paid(cat, '橘猫写真', picture(800, 600))
  api.published = [f, other]
  await openBuy(page, other)
  await pay(page)
  await button(page, '关闭').click()
  await say(page, { type: 'buy', folder_id: f.id })
  await pay(page)
  api.orders[1].status = 'closed'
  await comeBack(page)
  await expect(page.locator('.notice')).toHaveText('订单已超时，没有收到付款')
  await expect(sheet(page)).toHaveCount(0)
  expect(await kept(page)).toMatchObject({ all: [{ id: api.orders[0].id }], left: true })
})

test('AC62_买资源时App被关掉_钱到了照样告诉用户_关掉弹窗也已经在网盘里', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = [f]
  await openBuy(page, f)
  await pay(page)
  await page.goto('about:blank')
  api.pay()
  await page.goto('/')
  await expect(sheet(page)).toContainText('山野厨房，家常菜 100 道')
  await button(page, '关闭').click()
  await expect(page.locator('.tabbar .on')).toHaveText('发现')
  await tab(page, '网盘')
  await expect(parts(page)).toHaveText(['已保存', '已购买'])
})

test('AC63_买资源_钱到时已下架_说明会退款_不在网盘里', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = [f]
  await openBuy(page, f)
  await pay(page)
  api.orders[0].status = 'refund'
  await comeBack(page)
  await expect(sheet(page).getByRole('heading')).toHaveText('这笔钱会退给你')
  await expect(sheet(page)).toContainText('没有把「家常菜 100 道」放进网盘')
  await expect(sheet(page)).toContainText('联系管理员退款，报上用户 ID 1')
  await button(page, '我知道了').click()
  await expect(sheet(page)).toHaveCount(0)
  expect(await kept(page)).toBe(null)
  expect((await heard(page)).map(m => m.type)).not.toContain('owned')
})

test('AC63_买资源_金额不符_不放进网盘_让用户找管理员', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.published = [f]
  await openBuy(page, f)
  await pay(page)
  api.orders[0].status = 'mismatch'
  await comeBack(page)
  await expect(sheet(page).getByRole('heading')).toHaveText('没有买到')
  await expect(sheet(page)).toContainText('「家常菜 100 道」没有放进网盘。请不要再次付款，联系管理员处理，报上用户 ID 1')
})

test('AC136_查看资源_保存的和买过的_各到各的列表里高亮', async ({ page, api }) => {
  const saved = folder('家常菜合集', video('红烧肉.mp4')), bought = paid(cat, '橘猫写真', picture(800, 600))
  api.folders = [folder('B'), saved]
  api.bought = [paid(cat, 'A', video('1.mp4')), bought]
  await openDiscover(page)
  await say(page, { type: 'view', folder_id: bought.id, kol_id: cat.id })
  await expect(page).toHaveURL(new RegExp(`#/bought/${cat.id}$`))
  await expect(page.locator('.sub .marked .name')).toHaveText('橘猫写真')
  await page.goBack()
  await tab(page, '发现')
  // 网盘 stands at 已购买 now, and the saved folder is in the other part.
  await say(page, { type: 'view', folder_id: saved.id })
  await expect(page.locator('.tabbar .on')).toHaveText('网盘')
  await expect(parts(page).and(page.locator('[aria-selected=true]'))).toHaveText('已保存')
  await expect(page.locator('.pane .marked .name')).toHaveText('家常菜合集')
  expect((await heard(page)).map(m => m.type)).toEqual(['auth', 'home', 'home'])
})

test('AC136_查看资源_上面有很多置顶的_也滚到那一个', async ({ page, api }) => {
  api.bought = Array.from({ length: 30 }, (_, i) => ({ ...paid(cat, `置顶 ${i}`), pinned: true }))
  await openDrive(page)
  await expect(parts(page)).toHaveCount(2)
  await tab(page, '发现')
  const f = paid(cat, '刚在别的手机上买的', video('1.mp4'))
  api.bought.unshift(f)
  await say(page, { type: 'view', folder_id: f.id, kol_id: cat.id })
  await expect(page.locator('.sub .marked .name')).toHaveText('刚在别的手机上买的')
  await expect(page.locator('.sub .marked')).toBeInViewport()
})

test('Rule_发现页发来的号码不对_或者弹窗开着_不理它', async ({ page, api }) => {
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4')), other = paid(cat, '橘猫写真', picture(800, 600))
  api.published = [f, other]
  await openDiscover(page)
  for (const more of [{ kol_id: 'x' }, { kol_id: Number(chef.id) }, { kol_id: '' }, { kol_id: null }, { folder_id: Number(f.id) }, { folder_id: [f.id] }])
    for (const type of ['view', ...('folder_id' in more ? ['buy', 'save'] : [])]) await say(page, { type, folder_id: f.id, ...more })
  await say(page, { type: 'buy', folder_id: f.id })
  await expect(page.locator('.bill')).toContainText('家常菜 100 道')
  for (const type of ['buy', 'view', 'save']) await say(page, { type, folder_id: other.id })
  await page.evaluate(() => new Promise(requestAnimationFrame))
  await expect(page).toHaveURL(new RegExp(`#/\\?sheet=buy&fid=${f.id}$`))
  await expect(page.locator('.tabbar .on')).toHaveText('发现')
  expect((await heard(page)).map(m => m.type)).toEqual(['auth'])
})

test('Rule_网盘加载失败_重试把两栏都读一遍', async ({ page, api }) => {
  api.folders = [folder('家常菜合集')]
  api.bought = [paid(chef, '家常菜 100 道')]
  api.fail = call => (/^GET .(saves|purchases)$/.test(call) ? [500, 'INTERNAL'] : undefined)
  await openDrive(page)
  await expect(button(page, '重试')).toBeVisible()
  api.fail = () => undefined
  await button(page, '重试').click()
  await expect(page.locator('.pane .albums .name')).toHaveText('家常菜合集')
  await expect(parts(page)).toHaveText(['已保存', '已购买'])
})

test('AC132_保存和删除_当场告诉发现页', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  await openDiscover(page)
  await say(page, { type: 'save', folder_id: f.id })
  await button(page, '立即保存').click()
  await button(page, '立即查看').click()
  await menu(page, '.pane .albums', '家常菜合集', '删除')
  await page.getByRole('dialog').getByRole('button', { name: '删除' }).click()
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  expect((await heard(page)).filter(m => m.type === 'owned')).toEqual([true, false].map(on => ({ type: 'owned', folder_id: f.id, on })))
})

test('AC137_没买过看不到分栏_买过的先是KOL_有数量封面和有更新', async ({ page, api }) => {
  await openDrive(page)
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  await expect(parts(page)).toHaveCount(0)

  const covered = (name: string) => ({ ...paid(chef, name, video('1.mp4')), cover_url: stand(name, 300, 300) })
  api.bought = [covered('a'), paid(cat, '橘猫写真', picture(800, 600)), paid(chef, 'b', newVideo('2.mp4')), ...['c', 'd', 'e'].map(covered)]
  await openBought(page)
  await expect(kols(page)).toHaveText(['山野厨房', '橘猫日记'])
  const [first, second] = [page.locator('.rows li').nth(0), page.locator('.rows li').nth(1)]
  await expect(first).toContainText('已购买 5 个资源')
  await expect(first.locator('.fresh')).toHaveText('有更新')
  await expect(second).toContainText('已购买 1 个资源')
  await expect(second.locator('.fresh')).toHaveCount(0)
  // The latest four, in one row: a, b, c, d.
  await expect(first.locator('.front')).toHaveCount(4)
  await expect(first.locator('.front img')).toHaveCount(3)
  expect(new Set(await first.locator('.front').evaluateAll(all => all.map(e => e.getBoundingClientRect().top))).size).toBe(1)
  await expect.poll(() => first.locator('.front img').first().evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(300)
})

test('AC137_KOL按最近购买_最多购买_名字排_能置顶', async ({ page, api }) => {
  api.bought = [paid(cat, '1'), paid(chef, '2'), paid(chef, '3'), paid(coach, '4')]
  await openBought(page)
  await expect(button(page, '排序：最近购买')).toBeVisible()
  await expect(kols(page)).toHaveText(['橘猫日记', '山野厨房', '阿杰健身'])
  const pane = '.pane:not(.off)'
  for (const [order, expected] of [
    ['最多购买', ['山野厨房', '橘猫日记', '阿杰健身']], ['名字顺序', ['阿杰健身', '橘猫日记', '山野厨房']], ['名字倒序', ['山野厨房', '橘猫日记', '阿杰健身']],
  ] as const) {
    await sortBy(page, pane, order)
    await expect(kols(page)).toHaveText(expected)
  }
  await menu(page, '.rows', '阿杰健身', '置顶')
  await expect(kols(page)).toHaveText(['阿杰健身', '山野厨房', '橘猫日记'])
  await expect(page.locator('.rows .pin')).toHaveText('置顶')
  // The sort and the pin are there again the next time.
  await openBought(page)
  await expect(kols(page)).toHaveText(['阿杰健身', '山野厨房', '橘猫日记'])
  await menu(page, '.rows', '阿杰健身', '取消置顶')
  await expect(kols(page)).toHaveText(['山野厨房', '橘猫日记', '阿杰健身'])
  expect(api.calls.filter(c => c.includes('/pin'))).toEqual(['PUT', 'DELETE'].map(m => `${m} /purchases/kols/${coach.id}/pin`))
})

test('AC138_一个KOL的页面_资料和买过的文件夹_能排序置顶_不能删除', async ({ page, api }) => {
  api.bought = [paid(chef, 'b', video('1.mp4')), paid(cat, '别人的', video('2.mp4')), paid(chef, 'c', picture(800, 600), picture(800, 600)), paid(chef, 'a')]
  await openBought(page, '山野厨房')
  await expect(page.locator('.author .name')).toHaveText('山野厨房')
  await expect(page.locator('.author')).toContainText('1.2万 粉丝')
  await expect(page.locator('.author .bio')).toHaveText('一个人做饭\n也要好好吃')
  await expect(names(page)).toHaveText(['b', 'c', 'a'])
  await expect(page.locator('.sub .albums .muted')).toHaveText(['1 个视频', '2 张图片', '0 个视频'])
  await sortBy(page, '.sub', '名字顺序')
  await expect(names(page)).toHaveText(['a', 'b', 'c'])
  await sortBy(page, '.sub', '名字倒序')
  await expect(names(page)).toHaveText(['c', 'b', 'a'])

  await page.locator('.sub .albums li').nth(2).getByRole('button', { name: '更多' }).click()
  await expect(page.locator('.menu li')).toHaveText(['置顶'])
  await page.locator('.menu').getByText('置顶').click()
  await expect(names(page)).toHaveText(['a', 'c', 'b'])
  await expect(page.locator('.sub .pin')).toHaveText('置顶')
  expect(api.pins.size).toBe(0) // the folder, not its KOL
})

test('AC138_查看主页_在上面打开_关掉后回到这里', async ({ page, api }) => {
  api.bought = [paid(chef, '家常菜 100 道', video('1.mp4'))]
  await openBought(page, '山野厨房')
  await button(page, '查看主页').click()
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'kol', id: chef.id, name: '山野厨房', avatar_url: null })
  const inSight = () => page.locator('iframe').evaluate(e => document.elementFromPoint(200, 300) === e)
  expect(await inSight()).toBe(false) // not before it has turned to the KOL
  await say(page, { type: 'cover', on: true })
  await expect.poll(inSight).toBe(true)
  await say(page, { type: 'cover', on: false })
  await expect.poll(inSight).toBe(false)
  await expect(names(page)).toHaveText(['家常菜 100 道'])
  await expect(page).toHaveURL(new RegExp(`#/bought/${chef.id}$`))

  // 查看资源 under a post there leads back to the list, and the page closes.
  await button(page, '查看主页').click()
  await say(page, { type: 'cover', on: true })
  await expect.poll(inSight).toBe(true)
  await say(page, { type: 'view', folder_id: api.bought[0].id, kol_id: chef.id })
  await expect.poll(async () => (await heard(page)).at(-1)).toEqual({ type: 'home' })
  await say(page, { type: 'cover', on: false })
  await expect(page.locator('.sub .marked .name')).toHaveText('家常菜 100 道')
  await expect.poll(inSight).toBe(false)
})

test('AC135_买过的人不是会员也能看_KOL以后加的也能看', async ({ page, api }) => {
  api.member = false
  const f = paid(chef, '家常菜 100 道', video('红烧肉.mp4'))
  api.bought = [f]
  api.folders = [folder('免费的', video('试看.mp4'))]
  f.videos.push(newVideo('东坡肉.mp4'))
  await openBought(page)
  await expect(page.locator('.rows .fresh')).toHaveText('有更新')
  await kols(page).click()
  await expect(page.locator('.sub .albums .muted')).toHaveText('2 个视频有更新')
  await names(page).click()
  await expect(page.locator('.cards .new')).toHaveText('东坡肉.mp4')
  await page.locator('.cards').getByText('东坡肉.mp4').click()
  await playing(page)
  await expect(page).toHaveURL(new RegExp(`#/bought/${chef.id}/folders/${f.id}/videos/${f.videos[1].id}$`))
  await page.reload()
  await expect(page.locator('.player-title')).toHaveText('东坡肉.mp4')
  await page.locator('.player .back').click()
  await expect(page.locator('.cards .new')).toHaveText('东坡肉.mp4')
  await page.goBack()
  await expect(page.locator('.sub .albums .muted')).toHaveText('2 个视频')
  await page.goBack()
  await expect(page.locator('.rows .fresh')).toHaveCount(0)
  await parts(page).getByText('已保存').click()
  await page.locator('.pane .albums .name').click()
  await page.locator('.cards').getByText('试看.mp4').click()
  await expect(sheet(page).getByRole('heading')).toHaveText('开通大会员')
})

test('AC139_图片文件夹_一样宽_一张接一张_图片没到位置也不跳', async ({ page, api }) => {
  const f = paid(cat, '橘猫写真', picture(1200, 800), picture(2048, 6000), picture(300, 300))
  api.bought = [f]
  await page.route('https://static.test/**', r => r.abort()) // first without any of them
  await openBought(page, '橘猫日记')
  await names(page).click()
  const pictures = page.locator('.stream img')
  await expect(pictures).toHaveCount(3)
  await expect(page.locator('.subhead').last()).toHaveText('橘猫写真3 张')
  const boxes = () => pictures.evaluateAll(all => all.map(e => e.getBoundingClientRect()).map(({ top, width, height }) => [top, width, height].map(Math.round)))
  const before = await boxes()
  expect(before.map(([, width, height]) => [width, height])).toEqual([[390, 260], [390, 1143], [390, 390]])
  for (const i of [1, 2]) expect(before[i][0] - before[i - 1][0] - before[i - 1][2]).toBe(4)
  await page.unroute('https://static.test/**')
  await page.reload()
  await expect.poll(() => pictures.evaluateAll(all => all.map(i => (i as HTMLImageElement).naturalWidth))).toEqual([1200, 2048, 300])
  expect(await boxes()).toEqual(before)
  await page.goBack()
  await expect(names(page)).toHaveText(['橘猫写真'])
})

test('AC140_买过的被下架_留在原处_点它说明怎么退款_恢复后照旧能看', async ({ page, api }) => {
  const f = { ...paid(chef, '家常菜 100 道', newVideo('红烧肉.mp4')), cover_url: stand('own', 300, 300) }
  api.bought = [f, paid(chef, 'A', video('1.mp4'))]
  f.down = true
  await openBought(page)
  await expect(page.locator('.rows .fresh')).toHaveCount(0)
  await expect(page.locator('.goods .front').first()).toHaveText('已下架')
  await kols(page).click()
  await expect(names(page)).toHaveText(['家常菜 100 道（已下架）', 'A'])
  const first = page.locator('.sub .albums li').first()
  await expect(first.locator('.front')).toHaveText('已下架')
  await expect(first.locator('img')).toHaveCount(0)
  await expect(first.locator('.muted')).toHaveText('')
  await first.click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('「家常菜 100 道」已下架')
  await expect(dialog).toContainText('请联系管理员退款，报上用户 ID：1')
  await expect(dialog).toContainText('help@example.com')
  await button(page, '我知道了').click()
  await expect(dialog).toHaveCount(0)
  expect(api.calls).not.toContain(`GET /purchases/${f.id}/videos`)

  f.down = false
  await page.goBack()
  await kols(page).click()
  await expect(names(page)).toHaveText(['家常菜 100 道', 'A'])
  await expect(first.locator('.muted')).toHaveText('1 个视频有更新')
  // Taken down again after the list was read.
  f.down = true
  await first.click()
  await expect(page.locator('.notice')).toHaveText('该资源已下架')
  await expect(names(page)).toHaveText(['家常菜 100 道（已下架）', 'A'])
})

test('AC140_名字很长_也看得到已下架', async ({ page, api }) => {
  api.bought = ['长'.repeat(64), 'W'.repeat(64)].map(name => ({ ...paid(chef, name), down: true }))
  await openBought(page, '山野厨房')
  for (const name of await names(page).all()) {
    await expect(name).toHaveText(/（已下架）$/)
    expect(await name.evaluate(e => [e.scrollHeight - e.clientHeight, e.scrollWidth - e.clientWidth])).toEqual([0, 0])
  }
})

test('AC142_两栏的文件夹都显示封面_一排两个_没有封面是默认图', async ({ page, api }) => {
  const own = (f: Folder) => ({ ...f, cover_url: stand(f.id, 640, 480) })
  api.folders = [own(folder('a')), folder('b'), own(folder('c'))]
  api.bought = [own(paid(chef, 'a')), paid(chef, 'b'), own(paid(chef, 'c'))]
  await openDrive(page)
  const look = async (list: string) => {
    const covers = page.locator(`${list} .front`)
    await expect(covers.locator('img')).toHaveCount(2)
    await expect(covers.nth(1).locator('svg')).toBeVisible()
    await expect.poll(() => covers.first().locator('img').evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(640)
    const [a, b, c] = await covers.evaluateAll(all => all.map(e => e.getBoundingClientRect()).map(({ top, left, width, height }) => ({ top, left, width, height })))
    expect([b.top, c.left, b.width, a.height]).toEqual([a.top, a.left, a.width, a.width])
    expect(c.top).toBeGreaterThan(a.top)
  }
  await look('.pane .albums')
  await openBought(page, '山野厨房')
  await look('.sub .albums')
})

test('AC130_离开满30分钟回来_已购买的列表重新加载回到顶部', async ({ page, api }) => {
  api.bought = Array.from({ length: 30 }, (_, i) => paid(chef, `资源 ${i}`))
  await page.clock.install()
  await openBought(page, '山野厨房')
  await expect(names(page)).toHaveCount(30)
  await page.locator('.sub').evaluate(e => e.scrollTo(0, 600))
  api.bought.unshift(paid(chef, '刚在别的手机上买的'))
  await away(page, 30)
  await expect(names(page).first()).toHaveText('刚在别的手机上买的')
  expect(await page.locator('.sub').evaluate(e => e.scrollTop)).toBe(0)
})

for (const [kind, file] of [['视频', video('1.mp4')], ['图片', picture(800, 600)]] as const)
  test(`Rule_离开了买来的${kind}文件夹_迟到的下架不把人拉回来`, async ({ page, api }) => {
    const f = paid(chef, '家常菜 100 道', file)
    api.bought = [f]
    await openBought(page, '山野厨房')
    await expect(names(page)).toHaveCount(1)
    const [late, release] = gate()
    api.hold = call => (call === `GET /purchases/${f.id}/videos` ? late : undefined)
    f.down = true
    await names(page).click()
    await expect(page.locator('.subhead h1').getByText('家常菜 100 道')).toBeVisible()
    await page.goBack()
    await page.goBack()
    await expect(page.locator('.sub')).toHaveCount(0)
    const answered = page.waitForResponse(r => r.url().includes(`/purchases/${f.id}/videos`))
    release()
    await answered
    await page.evaluate(() => new Promise(requestAnimationFrame))
    expect(await page.locator('.notice').count()).toBe(0)
    await expect(page).toHaveURL(/#\/$/)
  })
