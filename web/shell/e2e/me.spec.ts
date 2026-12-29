import type { Page } from '@playwright/test'
import { away } from '../../e2e-away'
import { expect, folder, gate, heard, openDiscover, openDrive, say, tab, test, video, type Api } from './shell'

const sheet = (page: Page) => page.locator('.sheet')
const close = (page: Page) => page.getByRole('button', { name: '关闭' }).click()
const local = (page: Page, key: string) => page.evaluate(k => localStorage.getItem(k), key)

// 我的, with the account information that comes up by itself the first time put away.
async function openMe(page: Page) {
  await page.goto('/')
  await tab(page, '我的')
  await page.getByRole('button', { name: '我知道了' }).click()
  await expect(sheet(page)).toHaveCount(0)
}
// To the field for the recovery code, past the reminder.
async function openSwitch(page: Page) {
  await openMe(page)
  await page.getByRole('button', { name: '切换账号' }).click()
  await page.getByRole('button', { name: '已保存，继续' }).click()
}
async function enter(page: Page, code: string) {
  await page.getByLabel('恢复码', { exact: true }).fill(code)
  await page.getByRole('button', { name: '切换', exact: true }).click()
}
// The device is still in the account it was in, and nobody was thrown out.
async function unchanged(page: Page, api: Api) {
  expect(await local(page, 'recovery_code')).toBe(api.recovery)
  expect(await local(page, 'session_token')).toBe(api.session)
  expect(api.user.id).toBe('1')
  await expect(page.locator('.screen')).toHaveCount(0)
}

test('AC58_我的显示名字和会员状态', async ({ page, api }) => {
  await openMe(page)
  await expect(page.locator('.who')).toContainText('星星牛牛')
  await expect(page.locator('.who')).toContainText('大会员剩余 30 天')
  await expect(page.getByRole('button', { name: '续费大会员' })).toBeVisible()

  // Ran out meanwhile: the next look at 我的 asks the server.
  api.member = false
  await tab(page, '网盘')
  await tab(page, '我的')
  await expect(page.locator('.who')).toContainText('你还不是网盘大会员')
  await expect(page.getByRole('button', { name: '开通大会员' })).toBeVisible()
})

test('AC130_离开满30分钟回来时停在我的_会员状态重新取一次', async ({ page, api }) => {
  await page.clock.install()
  await openMe(page)
  api.member = false
  api.calls = []
  await away(page, 29)
  await page.waitForTimeout(300)
  expect(api.calls).toEqual([])
  await away(page, 30)
  await expect(page.locator('.who')).toContainText('你还不是网盘大会员')
  expect(api.calls).toEqual(['GET /me'])
  await expect(sheet(page)).toHaveCount(0)
})

test('AC3_账号信息是用户ID和本地存的恢复码_可以复制', async ({ page, api, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await openMe(page)
  await page.getByRole('button', { name: '查看账号信息' }).click()
  await expect(sheet(page).locator('.value')).toContainText(['1', api.recovery])
  await expect(sheet(page).getByRole('img', { name: '恢复码的二维码' })).toBeVisible()
  await sheet(page).getByRole('button', { name: '复制' }).nth(1).click()
  await expect(sheet(page).getByRole('button', { name: '已复制' })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(api.recovery)
  // The phone's back key closes the sheet and nothing else.
  await page.goBack()
  await expect(sheet(page)).toHaveCount(0)
  await expect(page.getByRole('heading', { name: '我的' })).toBeVisible()
})

// The system WebView of an Android phone, from our floor of 90 up to 117.
test('AC3_浏览器不给用新的复制方法_照样可以复制', async ({ page, api, context }) => {
  await context.grantPermissions(['clipboard-read'])
  await page.addInitScript(() => {
    Clipboard.prototype.writeText = () => Promise.reject(new DOMException('Write permission denied.', 'NotAllowedError'))
  })
  await openMe(page)
  await page.getByRole('button', { name: '查看账号信息' }).click()
  await sheet(page).getByRole('button', { name: '复制' }).nth(1).click()
  await expect(sheet(page).getByRole('button', { name: '已复制' })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(api.recovery)
})

test('AC59_每次启动后第一次进我的_弹出一次账号信息', async ({ page, api }) => {
  const visit = async () => {
    await tab(page, '网盘')
    await tab(page, '我的')
  }
  for (const start of [() => page.goto('/'), () => page.reload()]) {
    await start()
    await visit()
    await expect(sheet(page)).toContainText('账号信息')
    await page.getByRole('button', { name: '我知道了' }).click()
    await visit()
    await expect(sheet(page)).toHaveCount(0)
  }
  expect(api.usersCreated).toBe(1)
})

test('AC4_切换账号_先提醒保存_成功后整个外壳换成新账号', async ({ page, api }) => {
  api.folders = [folder('古装剧', video('第1集.mp4'))]
  await openDiscover(page)
  await tab(page, '我的')
  await page.getByRole('button', { name: '我知道了' }).click()
  await page.getByRole('button', { name: '切换账号' }).click()
  await expect(sheet(page)).toContainText('先保存当前账号')
  await expect(sheet(page)).toContainText(api.recovery)
  expect(api.calls).not.toContain('POST /sessions')
  await page.getByRole('button', { name: '已保存，继续' }).click()

  await enter(page, 'h6zv oqj8 m3sa 7yeg') // small letters, blanks, an O for the 0
  await expect(page.getByRole('status')).toHaveText('已切换到「月亮牛牛」，用户 ID 32')
  await expect(sheet(page)).toHaveCount(0)
  await expect(page.locator('.who')).toContainText('月亮牛牛')
  expect(await local(page, 'recovery_code')).toBe('H6ZV0QJ8M3SA7YEG')
  expect(await local(page, 'session_token')).toBe(api.session)
  await tab(page, '网盘')
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  await tab(page, '发现')
  await expect.poll(() => heard(page)).toEqual([{ type: 'auth', discover_token: '32.signature' }])
  expect(api.usersCreated).toBe(1)
})

test('AC4_用截图里的二维码切换', async ({ page, api }) => {
  await openMe(page)
  await page.getByRole('button', { name: '查看账号信息' }).click()
  await page.waitForTimeout(300) // the sheet slides in
  const screenshot = { name: '截屏.png', mimeType: 'image/png', buffer: await page.screenshot() }
  await close(page)
  const first = api.recovery
  await page.getByRole('button', { name: '切换账号' }).click()
  await page.getByRole('button', { name: '已保存，继续' }).click()
  const pick = page.locator('input[type=file]')

  await pick.setInputFiles({ name: '风景.svg', mimeType: 'image/svg+xml', buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="99" height="99"/>') })
  await expect(page.getByRole('alert')).toHaveText('没有在图片里找到恢复码的二维码，请换一张或手动输入')
  await enter(page, api.other.recovery)
  await expect(page.locator('.who')).toContainText('月亮牛牛')

  await page.getByRole('button', { name: '切换账号' }).click()
  await page.getByRole('button', { name: '已保存，继续' }).click()
  await pick.setInputFiles(screenshot)
  await expect(page.locator('.who')).toContainText('星星牛牛')
  expect(await local(page, 'recovery_code')).toBe(first.replaceAll('-', ''))
})

test('AC4_切换失败时本地不变_也不会被踢出去', async ({ page, api }) => {
  await openSwitch(page)
  const refused = async (text: string) => {
    await expect(page.getByRole('alert')).toHaveText(text)
    await unchanged(page, api)
  }
  await enter(page, '7K3Q')
  await refused('恢复码不正确，请检查后重试')
  expect(api.calls).not.toContain('POST /sessions')
  await enter(page, '0000-0000-0000-0000')
  await refused('恢复码不正确，请检查后重试')
  api.other.banned = true
  await enter(page, api.other.recovery)
  await refused('这个账号不可用，无法切换')
  api.fail = call => (call === 'POST /sessions' ? 'offline' : undefined)
  await enter(page, api.other.recovery)
  await refused('网络异常，请重试')
  api.fail = call => (call === 'POST /sessions' ? [429, 'RATE_LIMITED'] : undefined)
  await enter(page, api.other.recovery)
  await refused('操作太频繁，请稍后再试')
})

test('Rule_切换途中关掉弹窗_账号不变', async ({ page, api }) => {
  await openSwitch(page)
  const before = [await local(page, 'recovery_code'), await local(page, 'session_token')]
  const [answer, release] = gate()
  api.hold = call => (call === 'POST /sessions' ? answer : undefined)
  await enter(page, api.other.recovery)
  await expect(page.getByRole('button', { name: '切换中…' })).toBeVisible()
  await close(page)
  const answered = page.waitForResponse('**/api/v1/sessions')
  release()
  await answered
  await page.evaluate(() => new Promise(requestAnimationFrame))
  expect([await local(page, 'recovery_code'), await local(page, 'session_token')]).toEqual(before)
  await expect(page.locator('.who')).toContainText('星星牛牛')
})

test('Rule_迟到的旧账号信息_不覆盖新账号', async ({ page, api }) => {
  await openSwitch(page)
  await close(page)
  const [answer, release] = gate()
  api.hold = call => (call === 'GET /me' ? answer : undefined)
  await tab(page, '网盘')
  await tab(page, '我的') // asks for the old account
  await page.getByRole('button', { name: '切换账号' }).click()
  await page.getByRole('button', { name: '已保存，继续' }).click()
  await enter(page, api.other.recovery)
  await expect(page.locator('.who')).toContainText('月亮牛牛')
  const answered = page.waitForResponse('**/api/v1/me')
  release()
  await answered
  await page.evaluate(() => new Promise(requestAnimationFrame))
  await expect(page.locator('.who')).toContainText('月亮牛牛')
})

test('Rule_恢复码被重置后_用新的恢复码进入', async ({ page, api }) => {
  await openDrive(page)
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  api.session = 'gone'
  api.recovery = 'AAAA-BBBB-CCCC-DDDD'
  await page.reload()
  await page.getByRole('button', { name: '重新登录' }).click()
  await page.getByRole('button', { name: '切换账号' }).click()
  // The old code is worth nothing: no reminder to keep it.
  await enter(page, 'AAAA-BBBB-CCCC-DDDD')
  await expect(page.locator('.tabbar')).toBeVisible()
  expect(await local(page, 'recovery_code')).toBe('AAAABBBBCCCCDDDD')
  expect(api.usersCreated).toBe(1)
})

test('Rule_弹窗打开时_发现页不能打开保存浮窗', async ({ page, api }) => {
  const f = folder('古装剧', video('第1集.mp4'))
  api.published = [f]
  await openDiscover(page)
  await page.goto('/#/?sheet=buy')
  await expect(sheet(page)).toBeVisible()
  await say(page, { type: 'save', folder_id: f.id })
  await say(page, { type: 'cover', on: true }) // answered at once, so the message before has been read
  await expect(page.locator('.tabbar')).toHaveCSS('display', 'none')
  expect(api.calls).not.toContain(`GET /folders/${f.id}`)
})
