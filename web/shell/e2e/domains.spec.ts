import type { BrowserContext, Page } from '@playwright/test'
import { broken, BACKUPS, comeBack, expect, folder, gate, heard, NEW, OLD, say, tab, test, video, type Api } from './shell'
import { publicKey, signed, vector } from './list'

// 换域名. The page stands on OLD, the domain the icon opens, unless a test goes to NEW first.

const local = (page: Page, key: string) => page.evaluate(k => localStorage.getItem(k), key)
const running = (page: Page) => expect(page.locator('.tabbar')).toBeVisible()
const connecting = (page: Page) => page.getByText('连接中，请稍候...')
const lost = (page: Page) => page.getByRole('heading', { name: '连接失败' })
const again = (page: Page) => page.getByRole('button', { name: '重试' })
// What a domain keeps on this phone, also when no page of it is open.
async function kept(context: BrowserContext, origin: string) {
  const items = (await context.storageState()).origins.find(o => o.origin === origin)?.localStorage ?? []
  return Object.fromEntries(items.map(i => [i.name, i.value]))
}

// Where the page is at the moment there is something to see.
const watchAddress = (page: Page) => page.addInitScript(() => new MutationObserver((_, o) => {
  if (!document.querySelector('.brand')) return
  ;(window as any).drawnAt = location.href
  o.disconnect()
}).observe(document, { childList: true, subtree: true }))
const drawnAt = (page: Page) => page.evaluate(() => (window as any).drawnAt)

// From here on time passes only when the test says so, however slow the machine is.
async function stopClock(page: Page) {
  await page.clock.install()
  await page.clock.pauseAt(Date.now() + 1000)
}

// Opens an address that may differ from the one the page is at only behind the "#", which alone would not start the app
// again.
async function visit(page: Page, url: string) {
  await page.goto('about:blank')
  await page.goto(url)
}

function cutOff(api: Api, how: 'refused' | 'silent', ...urls: string[]) {
  for (const url of urls) api.blocked[new URL(url).origin] = how
}

// An account, and a NEW that this phone has never been to. Gives the recovery code as a jump brings it.
async function newcomer(page: Page, api: Api) {
  api.move(NEW)
  await page.goto(NEW)
  await running(page)
  await page.evaluate(() => localStorage.clear())
  return api.recovery.replaceAll('-', '')
}

// The app has been opened on OLD before, so the phone holds an account, a list and the key.
async function opened(page: Page) {
  await page.goto(OLD)
  await running(page)
  await expect.poll(() => local(page, 'domains')).not.toBeNull()
}
const jumped = async (page: Page) => {
  await page.waitForURL(`${NEW}/**`)
  await running(page)
}

for (const how of ['refused', 'silent', undefined] as const) {
  test(`AC69_换了drive之后_自己跳到新域名_还是原来的账号_旧域名${{ refused: '马上失败', silent: '没有应答' }[how!] ?? '还通'}`, async ({ page, api, context }) => {
    api.folders = [folder('家常菜合集', video('红烧肉.mp4'))]
    await opened(page)
    const code = api.recovery, entries = await page.evaluate(() => history.length)
    api.move(NEW)
    if (how) api.blocked[OLD] = how
    const places: string[] = []
    page.on('framenavigated', f => places.push(f.url()))
    await page.reload()
    await jumped(page)
    expect(places.find(p => p.startsWith(NEW))).toBe(`${NEW}/#rc=${code.replaceAll('-', '')}`)
    expect(await page.evaluate(() => history.length)).toBe(entries) // the back key does not lead to the old domain
    await tab(page, '网盘')
    await expect(page.locator('.albums .name')).toHaveText(['家常菜合集'])
    await tab(page, '我的')
    await expect(page.locator('.who')).toContainText('大会员剩余 30 天')
    expect(api.usersCreated).toBe(1)
    expect((await kept(context, NEW)).recovery_code).toBe(code.replaceAll('-', ''))
    // The dead login must not be found by a later way back (AC74).
    const old = await kept(context, OLD)
    expect([old.recovery_code, old.session_token]).toEqual([code, undefined])

    // Every start after that goes straight there: no backup is asked, and nobody logs in again.
    const backups = () => api.urls().filter(u => BACKUPS.includes(u)).length
    const [asked, logins] = [backups(), api.calls.filter(c => c === 'POST /sessions').length]
    api.asked = []
    await page.goto(OLD)
    await jumped(page)
    expect(api.urls()[0]).toBe(NEW)
    expect(backups()).toBe(0)
    expect(asked > 0).toBe(!!how)
    expect(api.calls.filter(c => c === 'POST /sessions')).toHaveLength(logins)
  })
}

test('AC69_已经开着的App_回到前台时跳过去', async ({ page, api }) => {
  await opened(page)
  await page.reload() // no longer the day the account was made
  await running(page)
  api.move(NEW)
  api.blocked[OLD] = 'refused'
  await comeBack(page)
  await jumped(page)
  expect(api.usersCreated).toBe(1)
})

// Every 重试 of a running app, on whatever page, finds the new domain.
const f = folder('家常菜合集', video('红烧肉.mp4'))
const retries: [string, (page: Page, api: Api) => Promise<void>][] = [
  ['文件夹列表', async (page, api) => {
    api.fail = () => [500, 'INTERNAL']
    await tab(page, '网盘')
  }],
  ['文件夹里', async (page, api) => {
    await tab(page, '网盘')
    api.fail = () => [500, 'INTERNAL']
    await page.locator('.albums .name').click()
  }],
  ['播放页', async page => {
    await tab(page, '网盘')
    await page.locator('.albums .name').click()
    await page.locator('.cards .title').click()
    await broken(page)
  }],
  ['保存浮窗', async (page, api) => {
    await expect.poll(() => heard(page).catch(() => [])).toHaveLength(1)
    api.fail = () => [500, 'INTERNAL']
    await say(page, { type: 'save', folder_id: f.id })
  }],
  ['发现', async (page, api) => {
    api.fail = call => (call === 'GET /domains' ? [502, ''] : undefined)
    await page.reload()
  }],
]
for (const [name, fail] of retries) {
  test(`AC69_已经开着的App_点重试时跳过去_${name}`, async ({ page, api }) => {
    api.folders = [f]
    await opened(page)
    await fail(page, api)
    await expect(again(page)).toBeVisible()
    api.fail = () => undefined
    api.move(NEW)
    api.blocked[OLD] = 'refused'
    await again(page).click()
    await jumped(page)
    expect(page.url()).toBe(`${NEW}/#/`)
  })
}

test('AC69_新域名的网页还没打开时_不冒出别的画面', async ({ page, api, context }) => {
  // Playwright looks at no page that is on its way to another one, so the page tells by itself what it shows.
  const seen: string[] = []
  await context.exposeBinding('tell', (_, text: string) => void seen.push(text))
  await page.addInitScript(() => new MutationObserver(() => (window as any).tell(document.body?.innerText ?? '')).observe(document, { childList: true, subtree: true }))
  await opened(page)
  await tab(page, '网盘')
  await expect(page.locator('.albums, .blank')).toBeVisible()
  const [late, open] = gate()
  let leaving = false
  api.hold = call => (call === 'GET /' ? (leaving = true, late) : undefined)
  api.move(NEW)
  await comeBack(page)
  await expect.poll(() => leaving).toBe(true)
  api.asked = api.calls = []
  await new Promise(r => setTimeout(r, 3500)) // the backups are asked after 3 s, the orders every 3 s
  expect(seen.at(-1)).toBe('牛牛网盘')
  expect([api.asked, api.calls]).toEqual([[], []])
  open()
  await jumped(page)
  expect(seen.filter(t => /账号|连接/.test(t))).toEqual([])
})

test('AC70_三秒没有应答才出现连接中', async ({ page, api }) => {
  await opened(page)
  api.blocked[OLD] = 'silent'
  await stopClock(page)
  await page.reload()
  await expect(page.locator('.brand')).toBeVisible()
  await page.clock.runFor(2000)
  await expect(connecting(page)).toHaveCount(0)
  await page.clock.runFor(1100)
  await expect(connecting(page)).toBeVisible()
  await expect(page.locator('.spin')).toBeVisible()
  await page.clock.runFor(5500)
  await expect(connecting(page)).toBeVisible()
  await page.clock.runFor(1500)
  await expect(lost(page)).toBeVisible({ timeout: 1000 })
})

test('AC70_三秒内有应答的不出现', async ({ page, api }) => {
  await opened(page)
  const [late, open] = gate()
  api.hold = () => late
  await stopClock(page)
  await page.reload()
  await expect(page.locator('.brand')).toBeVisible()
  await page.clock.runFor(2000)
  await expect(connecting(page)).toHaveCount(0)
  open()
  await running(page)
  await page.clock.runFor(9000)
  await expect(connecting(page)).toHaveCount(0)
  await expect(lost(page)).toHaveCount(0)
  expect(api.urls()).not.toContain(BACKUPS[0])
})

test('AC70_请求马上失败_不等三秒就问backup', async ({ page, api }) => {
  await opened(page)
  api.blocked[OLD] = 'refused'
  cutOff(api, 'silent', ...BACKUPS)
  await stopClock(page)
  api.asked = []
  await page.reload()
  await expect(connecting(page)).toBeVisible({ timeout: 2500 })
  await page.clock.runFor(3100)
  await page.waitForTimeout(300)
  expect(api.urls()).toEqual([OLD, ...BACKUPS]) // and asks each of them once
})

test('AC70_回到前台的那一次始终不出现', async ({ page, api }) => {
  await opened(page)
  api.blocked[OLD] = 'silent'
  await stopClock(page)
  api.asked = []
  await comeBack(page)
  await page.clock.runFor(3100)
  await expect.poll(api.urls).toEqual([OLD, ...BACKUPS])
  await expect(connecting(page)).toHaveCount(0)
  await page.clock.runFor(8000)
  await expect(lost(page)).toHaveCount(0)
  await running(page)
})

// Nothing a backup says may move a phone unless the list is ours, newer, and names another drive.
const useless: [string, string][] = [
  ['签名不对', signed({ v: 9, drive: NEW, backups: BACKUPS, mail: 'help@example.com' }, '08'.repeat(32))],
  ['版本不新', signed({ v: 1, drive: NEW, backups: BACKUPS, mail: 'help@example.com' })],
  ['drive没有变', signed({ v: 9, drive: OLD, backups: BACKUPS, mail: 'new@example.com' })],
]
for (const [name, list] of useless) {
  test(`AC71_backup给的清单_${name}_不跳转`, async ({ page, api }) => {
    await opened(page)
    const before = await local(page, 'domains')
    api.blocked[OLD] = 'refused'
    api.lists[new URL(BACKUPS[0]).origin] = list
    api.asked = []
    await page.reload()
    await expect(lost(page)).toBeVisible()
    expect(page.url()).toContain(OLD)
    expect(api.urls()).toEqual([OLD, ...BACKUPS])
    // A list that is good and newer is kept all the same: it may bring another mailbox.
    expect(await local(page, 'domains')).toBe(name === 'drive没有变' ? list : before)
  })
}

test('AC71_backup给了新地址_新地址有了应答才跳转', async ({ page, api }) => {
  await opened(page)
  api.move(NEW)
  api.blocked = { [OLD]: 'silent', [NEW]: 'silent' }
  await stopClock(page)
  await page.reload()
  await page.clock.runFor(3100)
  await expect.poll(api.urls).toContain(NEW)
  expect(page.url()).toContain(OLD)
  // The time starts anew with the new address.
  await page.clock.runFor(8000)
  await expect(connecting(page)).toBeVisible()
  await page.clock.runFor(2500)
  await expect(lost(page)).toBeVisible()
  expect(page.url()).toContain(OLD)
  api.blocked = { [OLD]: 'silent' }
  await again(page).click()
  await jumped(page)
})

test('AC71_连接失败页之后才到的应答_照样进去', async ({ page, api }) => {
  await opened(page)
  const [late, open] = gate()
  api.hold = (_, origin) => (origin === OLD ? late : undefined)
  await stopClock(page)
  await page.reload()
  await page.clock.runFor(3100)
  await page.clock.runFor(7000)
  await expect(lost(page)).toBeVisible()
  open()
  await running(page)
  await expect(lost(page)).toHaveCount(0)
  expect(api.usersCreated).toBe(1)
})

test('AC71_连接失败页之后_backup给出新地址_留到新地址有应答再跳', async ({ page, api }) => {
  await opened(page)
  const [backup, giveList] = gate(), [drive, answer] = gate()
  api.move(NEW)
  api.blocked[OLD] = 'silent'
  api.hold = (_, origin) => (origin === NEW ? drive : backup)
  await stopClock(page)
  await page.reload()
  await page.clock.runFor(3100)
  await page.clock.runFor(7000)
  await expect(lost(page)).toBeVisible()
  giveList()
  await expect.poll(api.urls).toContain(NEW)
  await page.clock.runFor(3100)
  await expect(lost(page)).toBeVisible()
  await expect(connecting(page)).toHaveCount(0)
  answer()
  await jumped(page)
})

test('AC71_点了重试_上一轮迟到的应答不再用', async ({ page, api }) => {
  await opened(page)
  const [late, open] = gate()
  api.lists[OLD] = signed({ v: 5, drive: NEW, backups: BACKUPS, mail: 'help@example.com' })
  api.hold = (_, origin) => (origin === OLD ? late : undefined)
  await stopClock(page)
  await page.reload()
  await page.clock.runFor(3100)
  await page.clock.runFor(7000)
  await expect(lost(page)).toBeVisible()
  api.blocked[OLD] = 'silent'
  await again(page).click()
  await expect(lost(page)).toHaveCount(0) // what is over the page is about the new round
  open()
  await page.waitForTimeout(500)
  await expect(page.locator('.tabbar')).toHaveCount(0)
  expect(api.urls()).not.toContain(NEW)
  expect(await local(page, 'domains')).toBe(api.list)
})

test('AC72_连接失败页的文字和两个复制', async ({ page, api, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await opened(page)
  api.blocked[OLD] = 'refused'
  await page.reload()
  await expect(lost(page)).toBeVisible()
  const text = (await page.locator('.lost').innerText()).split('\n').map(l => l.trim()).filter(Boolean)
  expect(text).toEqual([
    '连接失败', '请先检查网络，然后重试。', '重试', '一直连不上？',
    `保存你的恢复码：${api.recovery} 复制`, '发邮件到 help@example.com，获取最新下载地址 复制', '安装后打开【我的】，用恢复码登录原来的账号',
    '不要把恢复码告诉任何人，邮件里也不要写。',
  ])
  const copied = () => page.evaluate(() => navigator.clipboard.readText())
  await page.getByRole('button', { name: '复制' }).first().click()
  await expect(page.getByRole('button', { name: '已复制' })).toHaveCount(1)
  expect(await copied()).toBe(api.recovery)
  await page.getByRole('button', { name: '复制', exact: true }).click()
  await expect(page.getByRole('button', { name: '已复制' })).toHaveCount(2)
  expect(await copied()).toBe('help@example.com')
})

test('AC72_断网时只有上半部分', async ({ page, api }) => {
  await opened(page)
  api.blocked[OLD] = 'refused'
  await page.addInitScript(() => Object.defineProperty(navigator, 'onLine', { get: () => false }))
  await page.reload()
  await expect(lost(page)).toBeVisible()
  await expect(page.getByText('请先检查网络，然后重试。')).toBeVisible()
  await expect(page.getByRole('button')).toHaveText(['重试'])
  await expect(page.locator('.lost')).not.toContainText('恢复码')
})

test('AC72_有恢复码但没有清单_只有上半部分', async ({ page, api }) => {
  api.fail = call => (call === 'GET /domains' ? [502, ''] : undefined)
  await page.goto(OLD)
  await running(page)
  expect([await local(page, 'recovery_code'), await local(page, 'domains')]).toEqual([api.recovery, null])
  api.blocked[OLD] = 'refused'
  await page.reload()
  await expect(lost(page)).toBeVisible()
  await expect(page.getByRole('button')).toHaveText(['重试'])
  await expect(page.locator('.lost')).not.toContainText('恢复码')
})

test('AC72_重试连上之后回到原处_并重试原来的请求', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.folders = [f]
  await opened(page)
  await tab(page, '网盘')
  await expect(page.locator('.albums li')).toHaveCount(1)
  api.blocked[OLD] = 'refused'
  await page.locator('.albums li').click()
  await again(page).click()
  await expect(lost(page)).toBeVisible()
  await expect(page.locator('.sub h1')).toBeAttached() // the page stays below it
  api.blocked = {}
  api.calls = []
  await stopClock(page)
  await page.locator('.lost').getByRole('button', { name: '重试' }).click()
  await expect(lost(page)).toHaveCount(0)
  await expect(page.locator('.sub h1')).toHaveText('家常菜合集')
  await expect(page.locator('.cards .title')).toHaveText(['红烧肉.mp4'])
  expect(page.url()).toBe(`${OLD}/#/folders/${f.id}`)
  await page.clock.runFor(10100)
  await page.waitForTimeout(300)
  expect(api.calls).toEqual([`GET /saves/${f.id}/videos`]) // once
})

const errors: [string, [number, string], string][] = [['服务器出错', [500, 'INTERNAL'], '网络异常'], ['限流', [429, 'RATE_LIMITED'], '操作太频繁，请稍后再试']]
for (const [name, failure, text] of errors) {
  test(`AC73_服务器有应答但是报错_${name}_不问backup`, async ({ page, api }) => {
    await opened(page)
    api.asked = []
    api.fail = () => failure
    await stopClock(page)
    await page.reload()
    await expect(page.locator('.screen')).toContainText(text)
    await expect(page.getByRole('button')).toHaveText(['重试'])
    await page.clock.runFor(3100)
    await page.clock.runFor(8000)
    await expect(page.locator('.screen')).toContainText(text)
    await expect(lost(page)).toHaveCount(0)
    expect(api.urls()).toEqual([OLD])
    api.fail = () => undefined
    await again(page).click()
    await running(page)
  })
}

test('AC73_域名通但启动请求没有应答_满十秒显示网络异常_迟到的照样进去', async ({ page, api }) => {
  await opened(page)
  const [late, open] = gate()
  api.hold = call => (call === 'GET /me' ? late : undefined)
  await stopClock(page)
  await page.reload()
  await expect(page.locator('.brand')).toBeVisible()
  await page.clock.runFor(3100)
  await expect(page.locator('.brand')).toBeVisible()
  await expect(connecting(page)).toHaveCount(0)
  await page.clock.runFor(7000)
  await expect(page.getByText('网络异常')).toBeVisible()
  open()
  await running(page)
})

test('AC73_启动请求先有应答_不等domains', async ({ page, api }) => {
  await opened(page)
  const [late, open] = gate()
  api.hold = call => (call === 'GET /domains' ? late : undefined)
  api.move(NEW)
  await stopClock(page)
  await page.reload()
  await running(page)
  await page.clock.runFor(3100)
  await page.clock.runFor(8000)
  await running(page)
  await expect(connecting(page)).toHaveCount(0)
  expect(api.urls()).not.toContain(BACKUPS[0])
  // Its answer still counts whenever it comes.
  open()
  await jumped(page)
})

test('AC73_域名通但启动请求没到_显示网络异常', async ({ page, api }) => {
  await opened(page)
  const [late, drop] = gate()
  await page.route('**/api/v1/me', async r => {
    await late
    return r.abort('internetdisconnected')
  })
  api.asked = []
  await page.reload()
  await expect.poll(api.urls).toEqual([OLD])
  await page.waitForTimeout(300)
  drop()
  await expect(page.getByText('网络异常')).toBeVisible()
  await expect(lost(page)).toHaveCount(0)

  // The other way round. Only the answer about the domains tells whether the domain is gone.
  const [list, answer] = gate()
  api.hold = call => (call === 'GET /domains' ? list : undefined)
  api.asked = []
  await page.reload()
  await page.waitForTimeout(300)
  expect(api.urls()).toEqual([OLD])
  await expect(connecting(page)).toHaveCount(0)
  answer()
  await expect(page.getByText('网络异常')).toBeVisible()
})

test('AC73_连上之后backup才给出新地址_不打断_下次再去', async ({ page, api }) => {
  await opened(page)
  const [me, answerMe] = gate(), [backup, answerBackup] = gate()
  api.move(NEW)
  api.lists[OLD] = 'nothing'
  api.hold = (call, origin) => (call === 'GET /me' ? me : origin !== OLD && origin !== NEW ? backup : call === 'GET /domains' && origin === OLD ? new Promise(() => {}) : undefined)
  await stopClock(page)
  await page.reload()
  await page.clock.runFor(3100)
  await expect(connecting(page)).toBeVisible()
  answerMe()
  await running(page)
  answerBackup()
  await expect.poll(() => local(page, 'domains')).toBe(api.list)
  await page.waitForTimeout(300)
  await running(page)
  expect(api.urls()).not.toContain(NEW)
  await page.reload()
  await jumped(page)
})

test('AC73_启动请求先有应答_domains随后失败_不显示连接失败页', async ({ page, api }) => {
  await opened(page)
  const [me, answerMe] = gate(), [domains, answerDomains] = gate()
  api.hold = call => (call === 'GET /me' ? me : call === 'GET /domains' ? domains : undefined)
  cutOff(api, 'refused', ...BACKUPS)
  await stopClock(page)
  await page.reload()
  await page.clock.runFor(3100)
  await expect(connecting(page)).toBeVisible()
  answerMe()
  await running(page)
  await expect(connecting(page)).toHaveCount(0)
  api.fail = call => (call === 'GET /domains' ? 'offline' : undefined)
  answerDomains()
  await expect(page.locator('.discover .load-error')).toBeVisible()
  await page.clock.runFor(8000)
  await expect(lost(page)).toHaveCount(0)
})

test('AC73_domains先失败_启动请求再有应答_backup都有了结果也不显示连接失败页', async ({ page, api }) => {
  await opened(page)
  const [me, answerMe] = gate(), [backup, answerBackup] = gate()
  api.fail = call => (call === 'GET /domains' ? 'offline' : undefined)
  api.hold = (call, origin) => (call === 'GET /me' ? me : origin !== OLD ? backup : undefined)
  await page.reload()
  await expect(connecting(page)).toBeVisible()
  answerMe()
  await expect(connecting(page)).toHaveCount(0)
  answerBackup()
  await page.waitForTimeout(300)
  await expect(page.locator('.tabbar')).toBeVisible()
  await expect(lost(page)).toHaveCount(0)
})

// 到达.
test('AC74_带着恢复码到达_登录原来的账号_不新建用户', async ({ page, api }) => {
  const code = await newcomer(page, api)
  api.calls = []
  await watchAddress(page)
  await visit(page, `${NEW}/#rc=${code}`)
  await running(page)
  expect(await drawnAt(page)).toMatch(new RegExp(`^${NEW}/(#/)?$`))
  expect(page.url()).toBe(`${NEW}/#/`)
  expect(await local(page, 'recovery_code')).toBe(code)
  expect(api.calls.filter(c => c.startsWith('POST'))).toEqual(['POST /sessions'])
  await page.goBack().catch(() => {})
  expect(await page.evaluate(() => location.href)).not.toContain('rc=')
})

test('AC74_这里已有账号的_不被带来的盖掉', async ({ page, api }) => {
  await opened(page)
  const code = await local(page, 'recovery_code')
  await visit(page, `${OLD}/#rc=${api.other.recovery.replaceAll('-', '')}`)
  await running(page)
  expect(await local(page, 'recovery_code')).toBe(code)
  expect(api.user.id).toBe('1')
  expect(api.calls).not.toContain('POST /sessions')
})

for (const bad of ['', '7K3QM9XD2HTWB4N', '7K3QM9XD2HTWB4NPP', '7K3QM9XD2HTWB4NU', '7K3QM9XD2HTWB4N/', '<b>7K3QM9XD2HTWB']) {
  test(`AC74_格式不对的rc当作没带_${bad || '空的'}`, async ({ page, api }) => {
    await page.goto(`${OLD}/#rc=${bad}`)
    await running(page)
    expect(api.calls[0]).toBe('POST /users')
    expect(api.calls).not.toContain('POST /sessions')
    expect(await local(page, 'recovery_code')).toBe(api.recovery)
    expect(page.url()).toBe(`${OLD}/#/`)
  })
}

test('AC74_带来的恢复码先规范化', async ({ page, api }) => {
  const code = await newcomer(page, api)
  await visit(page, `${NEW}/#rc=${api.recovery.toLowerCase()}`)
  await running(page)
  expect(await local(page, 'recovery_code')).toBe(code)
  expect(api.usersCreated).toBe(1)
})

test('AC75_恢复码下面有求助邮箱_账号信息和切换账号', async ({ page, api, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await opened(page)
  await tab(page, '我的') // the account information comes up by itself
  const mail = page.locator('.credential .field').filter({ hasText: '求助邮箱' })
  await expect(page.locator('.credential .value')).toContainText(['1', api.recovery, 'help@example.com'])
  await mail.getByRole('button', { name: '复制' }).click()
  await expect(mail.getByRole('button')).toHaveText('已复制')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('help@example.com')
  await page.getByRole('button', { name: '我知道了' }).click()
  await page.getByRole('button', { name: '切换账号' }).click()
  await expect(mail).toContainText('help@example.com')
})

test('AC75_没有清单时没有求助邮箱这一行', async ({ page, api }) => {
  api.fail = call => (call === 'GET /domains' ? [502, ''] : undefined)
  await page.goto(OLD)
  await running(page)
  await tab(page, '我的')
  await expect(page.locator('.credential .value')).toHaveCount(2)
  await expect(page.locator('.credential')).not.toContainText('求助邮箱')
})

test('AC80_换了find之后_回到前台时换成新地址重新加载_只认新地址的消息', async ({ page, api }) => {
  const f = folder('家常菜合集', video('红烧肉.mp4'))
  api.published = [f]
  await opened(page)
  const src = () => page.locator('iframe').getAttribute('src').then(s => new URL(s!).origin)
  await expect.poll(src).toBe('https://discover.test')
  api.find = 'https://discover-b.test'
  await comeBack(page)
  await expect.poll(src).toBe('https://discover-b.test')
  await expect.poll(() => heard(page).catch(() => [])).toEqual([{ type: 'auth', discover_token: '1.signature' }])
  await page.evaluate(data => dispatchEvent(new MessageEvent('message', { data, origin: 'https://discover.test', source: document.querySelector('iframe')!.contentWindow })), { type: 'save', folder_id: f.id })
  await page.waitForTimeout(300)
  await expect(page.locator('.sheet')).toHaveCount(0)
  await say(page, { type: 'save', folder_id: f.id })
  await expect(page.locator('.sheet h2')).toBeVisible()
})

test('AC80_地址没变_回到前台不重新加载', async ({ page, api }) => {
  await opened(page)
  await expect.poll(() => heard(page).catch(() => [])).toHaveLength(1)
  api.asked = []
  await comeBack(page)
  await expect.poll(api.urls).toEqual([OLD])
  await page.waitForTimeout(300)
  expect(await heard(page)).toHaveLength(1)
})

test('AC80_回到前台没取到find_手里的不丢', async ({ page, api }) => {
  await opened(page)
  await expect.poll(() => heard(page).catch(() => [])).toHaveLength(1)
  for (const failure of [[502, ''], 'offline'] as const) {
    api.fail = call => (call === 'GET /domains' ? failure as [number, string] | 'offline' : undefined)
    api.asked = []
    await comeBack(page)
    await expect.poll(api.urls).toContain(OLD)
    await page.waitForTimeout(300)
    expect(await heard(page)).toHaveLength(1)
  }
})

test('AC80_没取到find_显示加载失败和重试', async ({ page, api }) => {
  api.fail = call => (call === 'GET /domains' ? [502, ''] : undefined)
  await page.goto(OLD)
  await expect(page.locator('.discover .load-error')).toContainText('加载失败')
  await expect(page.locator('iframe')).toHaveCount(0)
  api.fail = () => undefined
  await page.locator('.discover').getByRole('button', { name: '重试' }).click()
  await expect.poll(() => heard(page).catch(() => [])).toHaveLength(1)
  await expect(page.locator('.discover .load-error')).toHaveCount(0)
})

test('AC80_find满十秒没有应答_显示加载失败', async ({ page, api }) => {
  await opened(page)
  api.hold = call => (call === 'GET /domains' ? new Promise(() => {}) : undefined)
  await stopClock(page)
  await page.reload()
  await running(page)
  await expect(page.locator('.discover .loading')).toBeVisible()
  await page.clock.runFor(10100)
  await expect(page.locator('.discover .load-error')).toContainText('加载失败')
})

test('AC81_覆盖安装_从apk给的地址拿到新清单_跳过去', async ({ page, api, context }) => {
  await opened(page)
  const code = api.recovery
  // Two switches behind: the drive in the list on the phone and both backups are gone.
  api.move(NEW)
  cutOff(api, 'refused', OLD, ...BACKUPS)
  await visit(page, `${OLD}/#apk=${NEW}`)
  await jumped(page)
  expect(api.usersCreated).toBe(1)
  expect((await kept(context, NEW)).recovery_code).toBe(code.replaceAll('-', ''))
  expect(JSON.stringify(await kept(context, OLD))).not.toContain('apk')
})

for (const bad of ['http://drive-b.test', 'https://drive-b.test/x', 'drive-b.test', 'javascript:alert(1)']) {
  test(`AC81_不是https来源的apk当作没带_${bad.replace(/\W+/g, '_')}`, async ({ page, api }) => {
    await opened(page)
    api.move(NEW)
    cutOff(api, 'refused', OLD, ...BACKUPS)
    api.asked = []
    await visit(page, `${OLD}/#apk=${bad}`)
    await expect(lost(page)).toBeVisible()
    expect(page.url()).toBe(`${OLD}/#/`)
    expect(api.urls().sort()).toEqual([OLD, ...BACKUPS].sort())
  })
}

test('AC81_连接失败页的重试_仍然问apk给的地址', async ({ page, api }) => {
  await opened(page)
  cutOff(api, 'refused', OLD, NEW, ...BACKUPS)
  await watchAddress(page)
  await visit(page, `${OLD}/#apk=${NEW}`)
  await expect(lost(page)).toBeVisible()
  expect(await drawnAt(page)).toMatch(new RegExp(`^${OLD}/(#/)?$`))
  api.move(NEW)
  delete api.blocked[NEW]
  await again(page).click()
  await jumped(page)
})

// A list is worth nothing unless this phone's key signed it and it is newer, wherever it comes from.
const forged: [string, (l: object) => string][] = [
  ['签名不对', l => signed(l).slice(0, -6) + 'AAAAAA'],
  ['别的密钥签的', l => signed(l, '08'.repeat(32))],
  ['版本相同', l => signed({ ...l, v: 1 })],
  ['版本更低', l => signed({ ...l, v: 0 })],
  ['版本是小数', l => signed({ ...l, v: 2.5 })],
  ['版本超过二的五十三次方', l => signed({ ...l, v: 2 ** 53 })],
  ['版本是字符串', l => signed({ ...l, v: '9' })],
]
for (const [name, forge] of forged) {
  test(`Rule_OnlySignedNewerListCounts_${name}`, async ({ page, api }) => {
    await opened(page)
    const before = await local(page, 'domains')
    const list = forge({ v: 7, drive: NEW, backups: BACKUPS, mail: 'evil@example.com' })
    // From the drive itself.
    api.lists[OLD] = list
    api.asked = []
    await page.reload()
    await running(page)
    await page.waitForTimeout(300)
    expect(api.urls()).toEqual([OLD])
    expect(await local(page, 'domains')).toBe(before)
    // From a backup, and from the address a newer APK brings.
    api.lists = { [new URL(BACKUPS[0]).origin]: list, [NEW]: list }
    api.blocked[OLD] = 'refused'
    await visit(page, `${OLD}/#apk=${NEW}`)
    await expect(lost(page)).toBeVisible()
    expect(page.url()).toContain(OLD)
    expect(await local(page, 'domains')).toBe(before)
  })
}

test('Rule_OnlySignedNewerListCounts_公钥只认本域名给的', async ({ page, api, context }) => {
  await opened(page)
  const before = await local(page, 'domains')
  // An error, whatever comes with it, or a key that is none, leaves the one on the phone alone.
  const other = { key: publicKey('08'.repeat(32)), list: signed({ v: 9, drive: NEW, backups: BACKUPS, mail: 'evil@example.com' }, '08'.repeat(32)), find: api.find }
  for (const answer of [{ status: 500, json: other }, { json: { ...other, key: 'AAAA' } }]) {
    await page.route(`${OLD}/api/v1/domains`, r => r.fulfill(answer), { times: 1 })
    await page.reload()
    await running(page)
    await page.waitForTimeout(300)
    expect([await local(page, 'domain_key'), await local(page, 'domains')]).toEqual([vector.key, before])
    await expect(page.locator('iframe')).toHaveCount(answer.status ? 0 : 1)
  }
  // The address from the APK is a backup: its list counts if our key signed it, its own key does not.
  await page.route(`${NEW}/api/v1/domains`, r => r.fulfill({ headers: { 'Access-Control-Allow-Origin': '*' }, json: other }))
  api.blocked[OLD] = 'refused'
  await visit(page, `${OLD}/#apk=${NEW}`)
  await expect(lost(page)).toBeVisible()
  expect([await local(page, 'domain_key'), await local(page, 'domains')]).toEqual([vector.key, before])
  await page.unroute(`${NEW}/api/v1/domains`)
  // The domain it goes to is only asked whether it is there.
  api.move(NEW)
  api.key = other.key
  await page.reload()
  await page.waitForURL(`${NEW}/**`)
  expect((await kept(context, OLD)).domain_key).toBe(vector.key)
})

test('Rule_OnlySignedNewerListCounts_没有公钥时什么清单都不收', async ({ page, api }) => {
  api.key = 'not a key'
  api.move(NEW)
  await page.goto(OLD)
  await running(page)
  await expect.poll(api.urls).toEqual([OLD])
  await page.waitForTimeout(300)
  expect([await local(page, 'domains'), await local(page, 'domain_key')]).toEqual([null, null])
  expect(page.url()).toContain(OLD)
})

test('Rule_ListVector_浏览器验得过样本_改一个字节就验不过', async ({ page }) => {
  await page.goto(OLD)
  const verify = (list: string) => page.evaluate(async ({ key, list }) => {
    const bytes = (s: string) => Uint8Array.from(atob(s.replaceAll('-', '+').replaceAll('_', '/')), c => c.charCodeAt(0))
    const [body, sig] = list.split('.')
    const pub = await crypto.subtle.importKey('raw', bytes(key), { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify'])
    return [bytes(sig).length, await crypto.subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, pub, bytes(sig), bytes(body))]
  }, { key: vector.key, list })
  expect(await verify(vector.list)).toEqual([64, true])
  const changed = (at: number) => vector.list.slice(0, at) + (vector.list[at] === 'A' ? 'B' : 'A') + vector.list.slice(at + 1)
  expect(await verify(changed(10))).toEqual([64, false])
  expect(await verify(changed(vector.list.indexOf('.') + 5))).toEqual([64, false])
})

test('Rule_ListVector_外壳收下样本', async ({ page, api }) => {
  api.list = vector.list
  api.blocked[NEW] = 'silent'
  await page.goto(OLD)
  await running(page)
  await expect.poll(() => local(page, 'domains')).toBe(vector.list)
  await expect.poll(api.urls).toContain(NEW)
})

const failures: [string, (api: Api) => void, string][] = [
  ['恢复码被重置', api => (api.recovery = 'replaced by an admin'), '登录已失效，请联系管理员'],
  ['断网', api => (api.fail = () => 'offline'), '连接失败'],
  ['服务器出错', api => (api.fail = () => [500, 'INTERNAL']), '网络异常'],
]
for (const [name, spoil, text] of failures) {
  test(`Rule_JumpNeverCreatesUser_${name}`, async ({ page, api }) => {
    const code = await newcomer(page, api)
    spoil(api)
    api.calls = []
    await visit(page, `${NEW}/#rc=${code}`)
    await expect(page.getByText(text).first()).toBeVisible()
    expect(api.calls).not.toContain('POST /users')
    expect(await local(page, 'recovery_code')).toBe(code)
    if (name === '恢复码被重置') return
    api.fail = () => undefined
    await again(page).click()
    await running(page)
    expect(api.usersCreated).toBe(1)
  })
}

test('Rule_NoCodeNoJump_只向本域名新建用户_成功之后才连接和跳转', async ({ page, api, context }) => {
  api.move(NEW)
  api.fail = () => 'offline'
  await page.goto(OLD)
  await expect(lost(page)).toBeVisible()
  await expect(page.getByRole('button')).toHaveText(['重试']) // no account, no list: nothing to save, nobody to write to
  await comeBack(page)
  await again(page).click()
  await expect.poll(() => api.calls).toEqual(['POST /users', 'POST /users'])
  await expect(lost(page)).toBeVisible()
  api.fail = () => [500, 'INTERNAL']
  await again(page).click()
  await expect(page.getByText('网络异常')).toBeVisible()
  await comeBack(page)
  expect(api.urls()).toEqual([])
  expect(page.url()).toContain(OLD)

  api.fail = () => undefined
  await again(page).click()
  await jumped(page)
  expect(api.usersCreated).toBe(1)
  expect(api.calls).not.toContain('GET /me') // POST /users has said who this is
  const code = api.recovery.replaceAll('-', '')
  expect((await kept(context, NEW)).recovery_code).toBe(code)
  expect((await kept(context, OLD)).recovery_code.replaceAll('-', '')).toBe(code)
})

test('Rule_NoCodeNoJump_三秒显示连接中_十秒显示连接失败_迟到的照样用_重试取消上一个', async ({ page, api }) => {
  const [first, answerFirst] = gate(), [second, answerSecond] = gate()
  const waits = [first, second]
  api.hold = call => (call === 'POST /users' ? waits.shift() : undefined)
  await stopClock(page)
  await page.goto(OLD)
  await page.clock.runFor(2000)
  await expect(connecting(page)).toHaveCount(0)
  await page.clock.runFor(1100)
  await expect(connecting(page)).toBeVisible()
  await page.clock.runFor(7000)
  await expect(lost(page)).toBeVisible()
  await again(page).click()
  await expect.poll(() => api.calls).toEqual(['POST /users', 'POST /users'])
  answerFirst()
  await page.waitForTimeout(300)
  await expect(page.locator('.tabbar')).toHaveCount(0)
  await page.clock.runFor(3100)
  await page.clock.runFor(7000)
  await expect(lost(page)).toBeVisible()
  answerSecond()
  await running(page)
  await expect(lost(page)).toHaveCount(0)
  expect(await local(page, 'recovery_code')).toBe(api.recovery)
})

test('Rule_ProbeIsPlainGet_发给别的域名的请求什么都不多带', async ({ page, api, context }) => {
  await opened(page)
  await context.addCookies([NEW, ...BACKUPS].map(url => ({ name: 'c', value: '1', url: new URL(url).origin })))
  api.asked = []
  // The use of the cache cannot be seen from outside.
  await page.addInitScript(() => {
    const { fetch } = window, caches = ((window as any).caching = {} as Record<string, unknown>)
    window.fetch = (url, init) => {
      caches[String(url)] = init?.cache
      return fetch(url, init)
    }
  })
  api.blocked[OLD] = 'refused'
  await visit(page, `${OLD}/#apk=${NEW}`)
  await expect(lost(page)).toBeVisible()
  expect(await page.evaluate(() => (window as any).caching)).toMatchObject(
    Object.fromEntries([`${OLD}/api/v1/domains`, `${NEW}/api/v1/domains`, ...BACKUPS].map(url => [url, 'no-store'])))
  api.move(NEW)
  await again(page).click()
  await jumped(page)
  const away = api.asked.filter(r => !r.url().startsWith(OLD) && r.frame().url() !== NEW)
  expect(new Set(away.map(r => new URL(r.url()).origin))).toEqual(new Set([NEW, ...BACKUPS].map(u => new URL(u).origin)))
  for (const r of away) {
    const own = Object.keys(await r.allHeaders()).filter(h => !/^(accept|accept-encoding|accept-language|user-agent|referer|origin|cache-control|pragma|sec-.*|:.*|host|connection|priority)$/.test(h))
    expect([r.method(), r.url(), own]).toEqual(['GET', r.url(), []])
  }
})

// 回到前台 does something only on a page in normal use.
test('回到前台_在没有重试的那几屏和等结果的时候_什么都不做', async ({ page, api }) => {
  await opened(page)
  api.session = 'taken by another device'
  await page.reload()
  await expect(page.getByText('账号已在其他设备登录')).toBeVisible()
  await expect.poll(api.urls).toHaveLength(2)
  await comeBack(page)
  await page.waitForTimeout(300)
  expect(api.urls()).toHaveLength(2)

  api.blocked[OLD] = 'silent'
  await page.reload()
  await expect.poll(api.urls).toHaveLength(3)
  await comeBack(page)
  await page.waitForTimeout(300)
  expect(api.urls()).toHaveLength(3)
})

test('切到后台的时候_什么都不问', async ({ page, api }) => {
  await opened(page)
  api.asked = []
  await page.evaluate(() => {
    Object.defineProperty(document, 'visibilityState', { value: 'hidden' })
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await page.waitForTimeout(300)
  expect(api.urls()).toEqual([])
})

test('回到前台_点了重试还在等的时候_停在连接失败页的时候_什么都不做', async ({ page, api }) => {
  api.folders = [folder('家常菜合集', video('红烧肉.mp4'))]
  await opened(page)
  api.fail = call => (call === 'GET /saves' ? [500, 'INTERNAL'] : undefined)
  await tab(page, '网盘')
  await expect(page.locator('.load-error')).toBeVisible()
  const [late, open] = gate()
  api.hold = call => (call === 'GET /domains' ? late : undefined)
  api.asked = []
  await again(page).click()
  await expect.poll(api.urls).toEqual([OLD])
  await comeBack(page)
  await page.waitForTimeout(300)
  expect(api.urls()).toEqual([OLD])
  // What the user waits for has not been forgotten either.
  api.fail = () => undefined
  open()
  await expect(page.locator('.albums .name')).toHaveText(['家常菜合集'])

  api.blocked[OLD] = 'refused'
  await tab(page, '我的')
  await page.getByRole('button', { name: '我知道了' }).click()
  await tab(page, '网盘')
  await again(page).click()
  await expect(lost(page)).toBeVisible()
  api.asked = []
  await comeBack(page)
  await page.waitForTimeout(300)
  expect(api.urls()).toEqual([])
})

test('重新登录的时候_还没到的find和清单照样用', async ({ page, api }) => {
  await opened(page)
  api.session = 'taken by another device'
  const [late, answer] = gate()
  api.hold = call => (call === 'GET /domains' ? late : undefined)
  await stopClock(page)
  await page.reload()
  await page.getByRole('button', { name: '重新登录' }).click()
  await running(page)
  await expect(page.locator('iframe')).toHaveCount(0)
  answer()
  await expect(page.locator('iframe')).toHaveAttribute('src', api.find)
  await page.clock.runFor(10100) // by which a login has to be answered: this one was
  await running(page)

  api.session = 'taken by another device'
  const [later, answerLater] = gate()
  api.hold = (call, origin) => (call === 'GET /domains' && origin === OLD ? later : undefined)
  api.move(NEW)
  await page.reload()
  await page.getByRole('button', { name: '重新登录' }).click()
  await running(page)
  answerLater()
  await jumped(page)
})

test('重新登录的时候_安静的一轮找到新地址但连不上_照样登录', async ({ page, api }) => {
  await opened(page)
  const [list, answerList] = gate(), [login, answerLogin] = gate()
  api.hold = call => (call === 'GET /domains' ? list : call === 'POST /sessions' ? login : undefined)
  await comeBack(page)
  api.session = 'taken by another device'
  await tab(page, '网盘')
  api.move(NEW)
  api.blocked[NEW] = 'silent'
  await page.getByRole('button', { name: '重新登录' }).click()
  answerList()
  await expect.poll(api.urls).toContain(NEW)
  answerLogin()
  await running(page)
  expect(page.url()).toContain(OLD)
})

test('重新登录的时候_安静的一轮换回本域名_登录之后不再被打回', async ({ page, api }) => {
  await opened(page)
  api.move(NEW)
  api.blocked[NEW] = 'silent'
  await comeBack(page)
  await expect.poll(() => local(page, 'domains')).toBe(api.list) // from now on NEW is asked first, and the page is on OLD
  api.move(OLD, 3)
  api.blocked = {}
  const [list, answerList] = gate(), [login, answerLogin] = gate(), [me, answerMe] = gate()
  api.hold = async call => ({ 'GET /domains': list, 'POST /sessions': login, 'GET /me': me })[call]
  await comeBack(page)
  api.session = 'taken by another device'
  await tab(page, '网盘')
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect.poll(() => api.calls).toContain('POST /sessions')
  api.asked = []
  answerList()
  await expect.poll(api.urls).toEqual([OLD])
  answerLogin()
  await running(page)
  answerMe() // nobody should have asked: with the token from before, the answer is a 401
  await page.waitForTimeout(300)
  await running(page)
})

test('重新登录的时候_已经跳走_不再留下凭证', async ({ page, api, context }) => {
  await opened(page)
  api.session = 'taken by another device'
  const [login, answerLogin] = gate(), [list, answerList] = gate(), [there, open] = gate()
  api.hold = (call, origin) => (call === 'POST /sessions' && origin === OLD ? login : call === 'GET /domains' && origin === OLD ? list : call === 'GET /' ? there : undefined)
  await page.reload()
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect.poll(() => api.calls).toContain('POST /sessions')
  api.move(NEW)
  answerList()
  await expect.poll(api.urls).toContain(NEW)
  await expect.poll(async () => (await kept(context, OLD)).session_token).toBeUndefined()
  answerLogin()
  await new Promise(r => setTimeout(r, 300))
  open()
  await jumped(page)
  expect((await kept(context, OLD)).session_token).toBeUndefined()
})

test('重新登录没有应答_满十秒显示网络异常_由重试找到新地址', async ({ page, api }) => {
  await opened(page)
  api.session = 'taken by another device'
  await stopClock(page)
  await page.reload()
  await expect(page.getByText('账号已在其他设备登录')).toBeVisible()
  api.move(NEW)
  api.blocked[OLD] = 'silent'
  const [late, drop] = gate()
  await page.route('**/api/v1/sessions', async r => {
    await late
    return r.abort('connectionreset').catch(() => {}) // the page may have given it up by then
  }, { times: 1 })
  await page.getByRole('button', { name: '重新登录' }).click()
  await expect(page.locator('.brand')).toBeVisible()
  await page.clock.runFor(10100)
  await expect(page.getByText('网络异常')).toBeVisible()
  await again(page).click()
  drop()
  await page.waitForTimeout(300)
  await expect(page.locator('.brand')).toBeVisible() // whatever becomes of that login
  await page.clock.runFor(3100)
  await jumped(page)
  expect(api.usersCreated).toBe(1)
})

test('清单里的地址和本域名写法不同_还是本域名', async ({ page, api }) => {
  await opened(page)
  api.move('HTTP://LOCALHOST:4173')
  await page.reload()
  await running(page)
  await expect.poll(() => local(page, 'domains')).toBe(api.list)
  api.asked = []
  await page.reload() // now it is the first address to ask
  await running(page)
  await page.waitForTimeout(300)
  expect(api.urls()).toEqual([OLD])
  expect(await local(page, 'session_token')).toBe(api.session)
})

test('drive换回以前用过的域名_自动登录', async ({ page, api }) => {
  await opened(page)
  api.move(NEW)
  await page.reload()
  await jumped(page)
  api.move(OLD, 3)
  await page.goto(OLD)
  await running(page)
  await expect.poll(() => local(page, 'session_token')).toBe(api.session)
  expect(new URL(page.url()).origin).toBe(OLD)
  expect(api.usersCreated).toBe(1)
})
