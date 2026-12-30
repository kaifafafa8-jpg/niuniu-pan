import type { Page } from '@playwright/test'
import { expect, folder, gate, openDrive, tab, test, video, type Api } from './shell'

const stored = (key: string) => localStorage.getItem(key)

test('AC2_重启后仍是同一个用户', async ({ page, context, api }) => {
  await page.goto('/')
  await expect(page.locator('.tabbar')).toBeVisible()
  const code = await page.evaluate(stored, 'recovery_code')
  expect(code).toBe(api.recovery)

  await page.close()
  const again = await context.newPage()
  await again.goto('/')
  await expect(again.locator('.tabbar')).toBeVisible()
  expect(await again.evaluate(stored, 'recovery_code')).toBe(code)
  expect(api.usersCreated).toBe(1)
})

test('Rule_首次打开失败可以重试', async ({ page, api }) => {
  api.fail = () => 'offline'
  await page.goto('/')
  await expect(page.getByText('连接失败')).toBeVisible()
  api.fail = () => undefined
  await page.getByRole('button', { name: '重试' }).click()
  await expect(page.locator('.tabbar')).toBeVisible()
  expect(api.usersCreated).toBe(1)
})

test('Rule_启动请求的应答断在半路_算没有应答', async ({ page, api }) => {
  await page.goto('/')
  await expect(page.locator('.tabbar')).toBeVisible()
  await page.route('**/api/v1/me', r => r.fulfill({ contentType: 'application/json', body: '{"id": "1", "is_mem' }))
  await page.reload()
  await expect(page.getByText('网络异常')).toBeVisible()
  expect(api.usersCreated).toBe(1)
})

// With credentials on the device nothing may create a new user: it would silently drop the membership.
const refusals: [string, ReturnType<Api['fail']>, string, string][] = [
  ['请求没到', 'offline', '网络异常', '重试'],
  ['服务器出错', [500, 'INTERNAL'], '网络异常', '重试'],
  ['限流', [429, 'RATE_LIMITED'], '操作太频繁，请稍后再试', '重试'],
  ['在其他设备登录', [401, 'UNAUTHENTICATED'], '账号已在其他设备登录', '重新登录'],
  ['封禁', [403, 'USER_BANNED'], '账号不可用，请联系管理员', '切换账号'],
]
for (const [name, failure, text, action] of refusals) {
  test(`Rule_有凭证时绝不新建用户_${name}`, async ({ page, api }) => {
    await page.goto('/')
    await expect(page.locator('.tabbar')).toBeVisible()
    api.fail = call => (call === 'GET /me' ? failure : undefined)
    await page.reload()
    await expect(page.locator('.screen')).toContainText(text)
    await expect(page.locator('.tabbar')).toHaveCount(0)
    await expect(page.getByRole('button')).toHaveText([action])
    api.fail = () => undefined
    const place = () => page.evaluate(() => history.state.position)
    const before = await place()
    const at = (await page.getByRole('button').boundingBox())!
    await page.getByRole('button').click()
    await expect(page.locator(action === '切换账号' ? '.sheet' : '.tabbar')).toBeVisible()
    if (action === '切换账号') {
      await page.mouse.click(at.x + at.width / 2, at.y + at.height / 2) // a double tap opens it once
      await page.goBack() // the phone's back key closes the sheet, not the app
      await expect(page.locator('.sheet')).toHaveCount(0)
      await expect(page.locator('.screen')).toContainText(text)
      expect(await place()).toBe(before)
    }
    expect(await page.evaluate(stored, 'recovery_code')).toBe(api.recovery)
    expect(api.usersCreated).toBe(1)
  })
}

test('Rule_网络异常时只能重试_切换账号的弹窗等进去了再出现', async ({ page, api }) => {
  await page.goto('/')
  await expect(page.locator('.tabbar')).toBeVisible()
  api.fail = call => (call === 'GET /me' ? 'offline' : undefined)
  await page.goto('/#/?sheet=switch')
  await page.reload()
  await expect(page.locator('.screen')).toContainText('网络异常')
  await expect(page.getByRole('button')).toHaveText(['重试'])
  api.fail = () => undefined
  await page.getByRole('button').click()
  await expect(page.locator('.sheet')).toBeVisible()
})

test('Rule_有恢复码时绝不新建用户_即使登录凭证没了', async ({ page, api }) => {
  await page.goto('/')
  await expect(page.locator('.tabbar')).toBeVisible()
  await page.evaluate(() => localStorage.removeItem('session_token'))
  await page.reload()
  await expect(page.locator('.tabbar')).toBeVisible()
  expect(await page.evaluate(stored, 'recovery_code')).toBe(api.recovery)
  expect(api.usersCreated).toBe(1)
})

test('Rule_恢复码被重置后只能切换账号_不新建用户', async ({ page, api }) => {
  await page.goto('/')
  await expect(page.locator('.tabbar')).toBeVisible()
  api.session = api.recovery = 'replaced by an admin'
  await page.reload()
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect(page.getByText('登录已失效，请联系管理员')).toBeVisible()
  await expect(page.getByRole('button')).toHaveText(['切换账号'])
  expect(api.usersCreated).toBe(1)
})

test('Rule_使用中被踢下线_重新登录后回到网盘', async ({ page, api }) => {
  api.folders = [folder('古装剧')]
  await openDrive(page)
  await expect(page.locator('.albums li')).toHaveCount(1)
  api.session = 'taken by another device'
  await tab(page, '发现')
  await tab(page, '网盘')
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect(page.locator('.albums li')).toHaveCount(1)
})

// Kicked with two requests out, for the two parts of 网盘: one 401 shows the screen, the other is held until release.
async function kickedTwice(page: Page, api: Api) {
  await openDrive(page)
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  const [late, open] = gate()
  const asked = () => api.calls.filter(c => c === 'GET /saves').length
  api.hold = call => (call === 'GET /saves' && asked() === 2 ? late : undefined)
  api.session = 'taken by another device'
  await tab(page, '发现')
  await tab(page, '网盘')
  await expect(page.getByText('账号已在其他设备登录')).toBeVisible()
  return async () => {
    const answered = page.waitForResponse(r => r.status() === 401)
    open()
    await answered
  }
}

test('Rule_重新登录途中_迟到的401不打断', async ({ page, api }) => {
  const release = await kickedTwice(page, api)
  const [login, finish] = gate()
  api.hold = call => (call === 'POST /sessions' ? login : undefined)
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect(page.locator('.brand')).toBeVisible()
  await release()
  await page.evaluate(() => new Promise(requestAnimationFrame)) // a wrong screen would be drawn by now
  expect(await page.locator('.brand').count()).toBe(1)
  finish()
  await expect(page.getByText('网盘还是空的')).toBeVisible()
})

test('Rule_重新登录后_迟到的401不再把人踢出去', async ({ page, api }) => {
  const release = await kickedTwice(page, api)
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  await release()
  await tab(page, '我的')
  await expect(page.getByRole('heading', { name: '我的' })).toBeVisible()
  await expect(page.locator('.screen')).toHaveCount(0)
})

test('Rule_地址里不是数字的编号不会变成请求', async ({ page, api }) => {
  for (const path of ['folders/abc', 'bought/abc', 'bought/1/folders/abc', 'bought/1/pictures/abc', 'save/abc']) {
    await page.goto(`/#/${path}`)
    await expect(page.locator('.tabbar')).toBeVisible()
    await expect(page).toHaveURL(/#\/$/)
  }
  expect(api.calls.filter(c => c.includes('abc'))).toEqual([])
})

test('Rule_KOL写的文字不会变成网页代码', async ({ page, api }) => {
  const evil = '<img src=x onerror="document.title=\'hacked\'">'
  api.folders = [folder(evil, video(evil))]
  await openDrive(page)
  await page.locator('.albums .name').getByText(evil).click()
  await expect(page.locator('.sub h1')).toHaveText(evil)
  await expect(page.locator('.cards .title')).toHaveText(evil)
  await expect(page.locator('.layer img')).toHaveCount(0)
})
