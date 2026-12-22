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
  await expect(page.getByText('网络异常')).toBeVisible()
  api.fail = () => undefined
  await page.getByRole('button', { name: '重试' }).click()
  await expect(page.locator('.tabbar')).toBeVisible()
  expect(api.usersCreated).toBe(1)
})

// With credentials on the device nothing may create a new user: it would silently drop the membership.
const refusals: [string, ReturnType<Api['fail']>, string, string | null][] = [
  ['断网', 'offline', '网络异常', '重试'],
  ['服务器出错', [500, 'INTERNAL'], '网络异常', '重试'],
  ['限流', [429, 'RATE_LIMITED'], '操作太频繁，请稍后再试', '重试'],
  ['在其他设备登录', [401, 'UNAUTHENTICATED'], '账号已在其他设备登录', '重新登录'],
  ['封禁', [403, 'USER_BANNED'], '账号不可用，请联系管理员', null],
]
for (const [name, failure, text, action] of refusals) {
  test(`Rule_有凭证时绝不新建用户_${name}`, async ({ page, api }) => {
    await page.goto('/')
    await expect(page.locator('.tabbar')).toBeVisible()
    api.fail = call => (call === 'GET /me' ? failure : undefined)
    await page.reload()
    await expect(page.locator('.screen')).toContainText(text)
    await expect(page.locator('.tabbar')).toHaveCount(0)
    if (action) {
      api.fail = () => undefined
      await page.getByRole('button', { name: action }).click()
      await expect(page.locator('.tabbar')).toBeVisible()
    } else {
      await expect(page.getByRole('button')).toHaveCount(0)
    }
    expect(await page.evaluate(stored, 'recovery_code')).toBe(api.recovery)
    expect(api.usersCreated).toBe(1)
  })
}

test('Rule_恢复码被重置后没有出口也不新建用户', async ({ page, api }) => {
  await page.goto('/')
  await expect(page.locator('.tabbar')).toBeVisible()
  api.session = api.recovery = 'replaced by an admin'
  await page.reload()
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect(page.getByText('登录已失效，请联系管理员')).toBeVisible()
  await expect(page.getByRole('button')).toHaveCount(0)
  expect(api.usersCreated).toBe(1)
})

test('Rule_使用中被踢下线_重新登录后回到网盘', async ({ page, api }) => {
  api.folders = [folder('古装剧')]
  await openDrive(page)
  await expect(page.locator('.rows li')).toHaveCount(1)
  api.session = 'taken by another device'
  await tab(page, '我的')
  await tab(page, '网盘')
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect(page.locator('.rows li')).toHaveCount(1)
})

test('Rule_重新登录后_迟到的401不再把人踢出去', async ({ page, api }) => {
  await openDrive(page)
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  const [late, release] = gate()
  api.hold = call => (call === 'GET /saves' ? late : undefined)
  api.session = 'taken by another device'
  await tab(page, '我的')
  await tab(page, '网盘') // this 401 is still on its way
  api.hold = () => undefined
  await tab(page, '我的')
  await tab(page, '网盘')
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect(page.getByText('网盘还是空的')).toBeVisible()
  const answered = page.waitForResponse(r => r.status() === 401)
  release()
  await answered
  await tab(page, '我的')
  await expect(page.getByRole('heading', { name: '我的' })).toBeVisible()
  await expect(page.locator('.screen')).toHaveCount(0)
})

test('Rule_地址里不是数字的编号不会变成请求', async ({ page, api }) => {
  await page.goto('/#/folders/..%2F..%2Fx%3Fa')
  await expect(page.locator('.tabbar')).toBeVisible()
  await expect(page).toHaveURL(/#\/$/)
  expect(api.calls).toEqual(['POST /users'])
})

test('Rule_KOL写的文字不会变成网页代码', async ({ page, api }) => {
  const evil = '<img src=x onerror="document.title=\'hacked\'">'
  api.folders = [folder(evil, video(evil))]
  await openDrive(page)
  await page.locator('.rows .name').getByText(evil).click()
  await expect(page.locator('.sub h1')).toHaveText(evil)
  await expect(page.locator('.cards .title')).toHaveText(evil)
  await expect(page.locator('.layer img')).toHaveCount(0)
})
