import type { Page } from '@playwright/test'
import { comeBack, expect, folder, openFolder, openPlayer, playing, tab, test, video, type Api } from './shell'

const sheet = (page: Page) => page.locator('.sheet')
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const asked = (api: Api) => api.calls.filter(c => c.startsWith('GET /orders/')).length
const kept = (page: Page) => page.evaluate(() => JSON.parse(localStorage.getItem('order') ?? 'null'))

// 我的, for a user who is no member, with the account information that comes up by itself put away.
async function openMe(page: Page, api: Api) {
  api.member = false
  await page.goto('/')
  await tab(page, '我的')
  await button(page, '我知道了').click()
  await expect(sheet(page)).toHaveCount(0)
}
// From the plans to the waiting. 确认支付 ignores a tap in its first 0.4 seconds.
async function pay(page: Page) {
  await button(page, '继续').click()
  await page.waitForTimeout(450)
  const away = page.waitForResponse('https://pay.test/**')
  await button(page, '确认支付').click()
  await away
  await expect(sheet(page)).toContainText('等待支付结果')
}
async function buy(page: Page, api: Api) {
  await openMe(page, api)
  await button(page, '开通大会员').click()
  await pay(page)
}

test('AC60_购买分两步_选套餐和选支付方式', async ({ page, api }) => {
  await openMe(page, api)
  await button(page, '开通大会员').click()
  await expect(sheet(page).getByRole('heading')).toHaveText('开通大会员')
  await expect(sheet(page)).toContainText('完整观看保存到网盘里的所有视频个人私密网盘 | 播放流畅高清 | 保存数量不限')
  const plans = page.getByRole('radiogroup', { name: '时长' }).getByRole('radio')
  await expect(plans).toHaveText([/6 个月.*¥300.*¥50\/月/, /3 个月.*¥200.*约¥67\/月/, /1 个月.*¥100.*¥100\/月/])
  await expect(plans.nth(0)).toBeChecked()
  await plans.nth(1).click()
  await button(page, '继续').click()

  await expect(sheet(page).getByRole('heading')).toHaveText('请选择支付方式')
  await expect(sheet(page)).toContainText('3 个月（90 天）')
  await expect(sheet(page)).toContainText('¥200')
  const methods = page.getByRole('radiogroup', { name: '支付方式' }).getByRole('radio')
  await expect(methods).toHaveText(['微信支付', '支付宝'])
  await methods.nth(1).click()
  // Back to the plans, and the choice is still there.
  await button(page, '返回').click()
  await expect(plans.nth(1)).toBeChecked()
  const left = page.waitForRequest('https://pay.test/**')
  await pay(page)
  await left
  expect(api.orders).toMatchObject([{ months: 3, method: 'alipay', from: null }])
})

test('AC60_从视频进来_付完回到那个视频', async ({ page, api }) => {
  api.member = false
  api.folders = [folder('古装剧', video('第1集.mp4'), video('第2集.mp4'))]
  await openFolder(page, '古装剧')
  await page.locator('.cards').getByText('第2集.mp4').click()
  await pay(page)
  expect(api.orders).toMatchObject([{ months: 6, from: api.folders[0].id }]) // the post that the money is put down to
  api.pay()
  await comeBack(page)
  await expect(sheet(page)).toContainText('支付成功')
  await expect(sheet(page)).toContainText('大会员剩余 30 天')
  await expect(sheet(page)).toContainText(api.recovery)
  await expect(sheet(page)).toContainText('help@example.com') // AC75
  await button(page, '我知道了').click()
  await playing(page)
  await expect(page.locator('.player-title')).toHaveText('第2集.mp4')
  await page.locator('.player .back').click()
  await expect(page.locator('.sub h1')).toHaveText('古装剧')
  expect(await kept(page)).toBe(null)
})

for (const stopped of [false, true])
  test(`AC60_看到一半到期_点下一集买完_返回仍是文件夹${stopped ? '_付款时App被关掉' : ''}`, async ({ page, api }) => {
    api.folders = [folder('古装剧', video('第1集.mp4'), video('第2集.mp4'))]
    await openPlayer(page, api.folders[0])
    api.member = false
    await page.locator('.player').getByText('第2集.mp4').click()
    await pay(page)
    if (stopped) {
      await page.reload()
      // The first film is refused now too, and its page gives its place to the folder, under the sheet.
      await expect(page).toHaveURL(/\/folders\/\d+\?/)
    }
    api.pay()
    await comeBack(page)
    await button(page, '我知道了').click()
    await expect(page).toHaveURL(new RegExp(`/videos/${api.folders[0].videos[1].id}$`))
    await playing(page)
    await page.locator('.player .back').click()
    await expect(page).toHaveURL(new RegExp(`/folders/${api.folders[0].id}$`))
    await page.goBack()
    await expect(page.locator('.albums')).toBeVisible()
    await expect(page.locator('.sub')).toHaveCount(0)
  })

test('Rule_看到一半到期_付款时App被关掉_不付了_返回到列表', async ({ page, api }) => {
  api.folders = [folder('古装剧', video('第1集.mp4'), video('第2集.mp4'))]
  await openPlayer(page, api.folders[0])
  api.member = false
  await page.locator('.player').getByText('第2集.mp4').click()
  await pay(page)
  await page.reload()
  await expect(page).toHaveURL(/\/folders\/\d+\?/)
  await button(page, '关闭').click()
  await expect(sheet(page)).toHaveCount(0)
  await expect(page).toHaveURL(new RegExp(`/folders/${api.folders[0].id}$`))
  await page.goBack()
  await expect(page.locator('.albums')).toBeVisible()
  await expect(sheet(page)).toHaveCount(0)
})

test('AC61_续费时说明剩余的天数会保留', async ({ page, api }) => {
  await openMe(page, api)
  api.member = true // since the page behind was drawn
  await button(page, '开通大会员').click()
  await expect(sheet(page).getByRole('heading')).toHaveText('续费大会员')
  await expect(sheet(page)).toContainText('剩余的 30 天会保留，新买的天数接在后面')
})

test('AC62_只有服务器说付了才算付了', async ({ page, api }) => {
  await buy(page, api)
  await button(page, '刷新支付结果').click()
  await expect(sheet(page).getByRole('status')).toHaveText('还没有收到付款')
  api.fail = call => (call.startsWith('GET /orders/') ? 'offline' : undefined)
  await button(page, '刷新支付结果').click()
  await expect(sheet(page).getByRole('status')).toHaveText('网络异常，请重试')
  await expect(sheet(page)).toContainText('等待支付结果')
  api.fail = () => undefined
  api.pay()
  // Nobody taps: the page asks by itself.
  await expect(sheet(page)).toContainText('支付成功')
  await button(page, '我知道了').click()
  await expect(page.locator('.who')).toContainText('大会员剩余 30 天')
})

test('AC62_关掉等待的弹窗_到账后自动弹出结果', async ({ page, api }) => {
  await buy(page, api)
  await button(page, '关闭').click()
  await expect(sheet(page)).toHaveCount(0)
  await comeBack(page)
  await expect(sheet(page)).toHaveCount(0)
  api.pay()
  await comeBack(page)
  await expect(sheet(page)).toContainText('支付成功')
})

test('AC62_到账时正在看视频_不打断_退出后再弹出', async ({ page, api }) => {
  api.folders = [folder('古装剧', video('第1集.mp4'))]
  await openPlayer(page, api.folders[0])
  await page.goto('/#/?sheet=buy')
  await pay(page)
  await button(page, '关闭').click()
  await tab(page, '网盘')
  await page.locator('.albums').getByText('古装剧').click()
  await page.locator('.cards').getByText('第1集.mp4').click()
  await playing(page)
  api.pay()
  await comeBack(page)
  await playing(page)
  await expect(sheet(page)).toHaveCount(0)
  // Stopped in the middle of the film, the app still knows what it has to tell.
  await page.reload()
  await expect(page.locator('video')).toBeVisible()
  await comeBack(page)
  expect((await kept(page)).all).toHaveLength(1)
  await expect(sheet(page)).toHaveCount(0)
  await page.locator('.player .back').click()
  await expect(sheet(page)).toContainText('支付成功')
})

test('AC62_付款途中App被关掉_重开后接着等', async ({ page, api }) => {
  await buy(page, api)
  await page.goto('/')
  await page.reload()
  await expect(sheet(page)).toContainText('等待支付结果')
  // Closed by the user, it does not come up again at the next start, but its answer does.
  await button(page, '关闭').click()
  await page.reload()
  await expect(page.locator('.tabbar')).toBeVisible()
  await comeBack(page)
  await expect(sheet(page)).toHaveCount(0)
  api.pay()
  await comeBack(page)
  await expect(sheet(page)).toContainText('支付成功')
})

test('AC62_付款途中被踢下线_重新登录后接着等', async ({ page, api }) => {
  await buy(page, api)
  api.session = 'taken by another device'
  await comeBack(page)
  await button(page, '重新登录').click()
  await expect(sheet(page)).toContainText('等待支付结果')
})

test('AC63_超时没有付_提示并收起', async ({ page, api }) => {
  await buy(page, api)
  api.orders[0].status = 'closed'
  await comeBack(page)
  await expect(page.locator('.notice')).toHaveText('订单已超时，没有收到付款')
  await expect(sheet(page)).toHaveCount(0)
  expect(await kept(page)).toBe(null)
})

test('AC63_金额不符_不开通_让用户找管理员', async ({ page, api }) => {
  await buy(page, api)
  api.orders[0].status = 'mismatch'
  await comeBack(page)
  await expect(sheet(page)).toContainText('没有开通')
  await expect(sheet(page)).toContainText('请不要再次付款')
  await expect(sheet(page)).toContainText('用户 ID 1')
  await button(page, '我知道了').click()
  await expect(page.locator('.who')).toContainText('你还不是网盘大会员')
})

test('AC63_重新支付_两单都付了_都会告诉用户', async ({ page, api }) => {
  await buy(page, api)
  await button(page, '重新支付').click()
  await page.waitForTimeout(450)
  await button(page, '确认支付').click()
  await expect(sheet(page)).toContainText('等待支付结果')
  expect(api.orders).toHaveLength(2)
  for (const order of api.orders) {
    api.pay(order)
    await comeBack(page)
    await expect(sheet(page)).toContainText('支付成功')
    await button(page, '我知道了').click()
    await expect(sheet(page)).toHaveCount(0)
  }
  expect(await kept(page)).toBe(null)
})

test('AC63_两单同时到账_也告诉用户两次', async ({ page, api }) => {
  await buy(page, api)
  await button(page, '重新支付').click()
  await page.waitForTimeout(450)
  await button(page, '确认支付').click()
  await expect(sheet(page)).toContainText('等待支付结果')
  api.orders.forEach(o => api.pay(o))
  await comeBack(page)
  await expect(sheet(page)).toContainText('支付成功')
  expect((await kept(page)).all).toHaveLength(1)
  await button(page, '我知道了').click()
  await expect.poll(() => kept(page)).toBe(null)
  await expect(sheet(page)).toContainText('支付成功')
  await button(page, '我知道了').click()
  await expect(sheet(page)).toHaveCount(0)
  await comeBack(page)
  await expect(sheet(page)).toHaveCount(0)
})

test('AC63_从视频进来付了两单_只回那个视频一次', async ({ page, api }) => {
  api.member = false
  api.folders = [folder('古装剧', video('第1集.mp4'))]
  await openFolder(page, '古装剧')
  await page.locator('.cards').getByText('第1集.mp4').click()
  await pay(page)
  await button(page, '重新支付').click()
  await page.waitForTimeout(450)
  await button(page, '确认支付').click()
  await expect(sheet(page)).toContainText('等待支付结果')
  api.orders.forEach(o => api.pay(o))
  await comeBack(page)
  await button(page, '我知道了').click()
  await playing(page)
  await page.locator('.player .back').click()
  await expect(sheet(page)).toContainText('支付成功')
  await button(page, '我知道了').click()
  await expect(sheet(page)).toHaveCount(0)
  await expect(page).toHaveURL(new RegExp(`/folders/${api.folders[0].id}$`))
})

test('Rule_上一单刚到账_不会再下一单', async ({ page, api }) => {
  await buy(page, api)
  await button(page, '重新支付').click()
  api.pay()
  await page.waitForTimeout(450)
  await button(page, '确认支付').click()
  await expect(sheet(page)).toContainText('支付成功')
  expect(api.orders).toHaveLength(1)
})

test('Rule_连点继续_不会直接下单', async ({ page, api }) => {
  await openMe(page, api)
  await button(page, '开通大会员').click()
  await button(page, '继续').evaluate(async (b: HTMLElement) => {
    b.click()
    await new Promise(requestAnimationFrame)
    ;(document.querySelector('.sheet .go') as HTMLElement).click()
  })
  await expect(button(page, '确认支付')).toBeEnabled()
  expect(api.orders).toHaveLength(0)
})

test('AC66_支付没接上_提示并留在原处', async ({ page, api }) => {
  await openMe(page, api)
  api.fail = call => (call === 'POST /orders' ? [404, 'NOT_FOUND'] : undefined)
  await button(page, '开通大会员').click()
  await button(page, '继续').click()
  await page.waitForTimeout(450)
  await button(page, '确认支付').click()
  await expect(page.getByRole('alert')).toHaveText('支付还没有开放，请联系管理员开通')
  await expect(sheet(page).getByRole('heading')).toHaveText('请选择支付方式')
  expect(await kept(page)).toBe(null)
  await comeBack(page)
  await button(page, '关闭').click()
  await expect(button(page, '开通大会员')).toBeVisible()
  expect(asked(api)).toBe(0)
})

test('Rule_下单失败_留在原处可以再试', async ({ page, api }) => {
  await openMe(page, api)
  await button(page, '开通大会员').click()
  await button(page, '继续').click()
  await page.waitForTimeout(450)
  api.fail = call => (call === 'POST /orders' ? [500, 'INTERNAL'] : undefined)
  await button(page, '确认支付').click()
  await expect(page.getByRole('alert')).toHaveText('下单失败，请重试或换一种支付方式')
  api.fail = () => undefined
  await button(page, '确认支付').click()
  await expect(sheet(page)).toContainText('等待支付结果')
})

test('Rule_切换账号后_不再追问旧账号的订单', async ({ page, api }) => {
  await buy(page, api)
  await button(page, '关闭').click()
  await button(page, '切换账号').click()
  await button(page, '已保存，继续').click()
  await page.getByLabel('恢复码', { exact: true }).fill(api.other.recovery)
  await button(page, '切换').click()
  await expect(page.locator('.who')).toContainText('月亮牛牛')
  expect(await kept(page)).toBe(null)
  const before = asked(api)
  await comeBack(page)
  await tab(page, '网盘')
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  expect(asked(api)).toBe(before)
})
