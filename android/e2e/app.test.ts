import assert from 'node:assert/strict'
import { after, afterEach, before, test } from 'node:test'
import { setTimeout as sleep } from 'node:timers/promises'
import { adb, flip, fresh, front, inFront, install, keptStart, NEW, OLD, open, ownWindow, pickPicture, press, sh, shot, stop, switches, until, type Page } from './phone.ts'

// The app on a real Android with a real WebView, against the servers inside the trial app (src/debug).
// ANDROID_HOME/platform-tools on the PATH, one phone or emulator attached, build/trial/old.apk and new.apk built.

// The page shows a code in fours, and carries it to another domain without the lines.
const code = async (page: Page) => (await page.run<string>(`localStorage.getItem('recovery_code') ?? ''`)).replaceAll('-', '')
const id = async (page: Page) => {
  await page.tap('.tabbar button', '我的')
  return until('用户 ID', async () => (await page.text()).match(/用户 ID[^\n]*\n+(\d+)/)?.[1])
}
const at = (page: Page) => page.run<string>('location.origin')
const home = async (page: Page) => {
  await page.sees('网盘')
  await until('账号', () => code(page))
}
async function player(page: Page, title: string) {
  await page.tap('.tabbar button', '网盘')
  await page.tap('.albums *', '试用视频')
  await page.tap('.cards *', title)
  await until('播放页', () => page.run(`!!document.querySelector('.player video')`))
  await moving(page)
}
const time = (page: Page) => page.run<number>(`document.querySelector('.player video').currentTime`)
async function moving(page: Page) {
  const from = await time(page)
  await until('画面在动', async () => (await time(page)) > from + 0.3)
}
// The buttons over the picture leave by themselves after 3 s. A tap on the picture brings them back.
async function button(page: Page, selector: string) {
  await until('按钮藏起来', () => page.run(`!!document.querySelector('.stage.off')`))
  await page.tap('.player video')
  await page.tap(selector)
}
const darkLetters = () => /apr=[^\n]*LIGHT_STATUS_BARS/.test(ownWindow())
const noStatusBar = () => /type=(ITYPE_STATUS_BAR|statusBars)[^\n]*visible=false/.test(sh('dumpsys window'))

// Android explains full screen once in a while, over the app, and takes the touches until it is told 知道了.
before(() => sh('settings put secure immersive_mode_confirmations confirmed'))
afterEach(t => {
  shot(t.name)
  if (!t.passed) console.log(sh(`logcat -d -b all -t 5000 | grep -E 'com.niuniu.pan|AndroidRuntime|chromium' | tail -60`))
})
after(() => stop())

const failed = (page: Page) => until('WebView 自己的错误页', () => page.run(`location.protocol === 'chrome-error:'`), 90)

test('Rule_KeepsAddressOnceThereIsAnAccount', async () => {
  const page = await fresh('old', { moved: true }) // the account is made on the old domain, and the page leaves it at once
  await until('跳到新域名', async () => (await at(page)) === NEW, 30)
  await home(page)
  press('HOME')
  await until('记下地址', () => keptStart())
  assert.equal(keptStart(), OLD)
})

test('Rule_NoAccountNoAddress_装了旧安装包打不开_覆盖安装新的直接用新地址', async () => {
  let page = await fresh('old', { old: true, moved: true })
  await failed(page)
  press('HOME')
  await sleep(2000)
  assert.equal(keptStart(), '')
  install('new')
  page = await open()
  await home(page)
  assert.equal(await at(page), NEW)
  press('HOME')
  await until('记下地址', () => keptStart() === NEW)
})

test('第一次打开就连不上_连上之后回到App自己重新加载', async () => {
  const page = await fresh('old', { old: true })
  await failed(page)
  press('HOME')
  await sleep(2000)
  flip({ old: false })
  press('HOME') // or the back key below would lead to the switches
  await sleep(1000)
  await home(await open())
  press('BACK')
  await until('一次就离开App', () => !inFront())
})

test('AC69_AC76_旧域名被封_离线网页从备份找到新域名_还是原来的账号', async () => {
  let page = await fresh('old')
  await home(page)
  const [before, who] = [await code(page), await id(page)]
  await until('离线网页存好', () => page.run(`caches.open('shell').then(c => c.keys()).then(k => k.length === 3)`))
  press('HOME')
  await until('记下地址', () => keptStart())
  switches({ old: true, moved: true })
  page = await open()
  await until('跳到新域名', async () => (await at(page)) === NEW, 30)
  await home(page)
  assert.equal(await code(page), before)
  assert.equal(await id(page), who)
  assert.ok(inFront(), front()) // not in the browser of the phone
  press('HOME')
  await sleep(1000)
  assert.equal(keptStart(), OLD)
})

test('AC81_旧域名和两个备份都被封_覆盖安装新的安装包_还是原来的账号', async () => {
  let page = await fresh('old')
  await home(page)
  const before = await code(page)
  await until('离线网页存好', () => page.run(`caches.open('shell').then(c => c.keys()).then(k => k.length === 3)`))
  press('HOME')
  await until('记下地址', () => keptStart())
  switches({ old: true, backup: true, moved: true })
  page = await open()
  await page.sees('连接失败')
  await page.sees('help@example.com')
  shot('连接失败')
  install('new')
  page = await open()
  await until('跳到新域名', async () => (await at(page)) === NEW, 30)
  await home(page)
  assert.equal(await code(page), before)
  assert.equal(await page.run('location.hash'), '#/')
  press('HOME')
  await sleep(1000)
  assert.equal(keptStart(), OLD)
})

test('全屏_横过来_返回键先退出全屏_再在网页里后退_最后离开App', async () => {
  const page = await fresh('old')
  await home(page)
  await player(page, '横的视频')
  assert.ok(darkLetters())
  await button(page, 'button[aria-label="全屏"]')
  await until('全屏', () => page.run('!!document.fullscreenElement'))
  await until('藏起状态栏', noStatusBar)
  await until('横屏', () => page.run('innerWidth > innerHeight'))
  await moving(page)
  shot('全屏')
  press('BACK')
  await until('退出全屏', () => page.run('!document.fullscreenElement'))
  await until('状态栏回来，字还是深色的', () => !noStatusBar() && darkLetters())
  await until('竖屏', () => page.run('innerWidth < innerHeight'))
  await moving(page)
  press('BACK')
  await until('回到文件夹', () => page.run(`!document.querySelector('.player') && location.hash === '#/folders/1'`))
  press('BACK')
  await until('回到网盘', () => page.run(`location.hash === '#/'`))
  assert.ok(inFront())
  press('BACK')
  await until('离开App', () => !inFront())
})

test('竖的视频全屏时不横过来', async () => {
  const page = await fresh('old')
  await home(page)
  await player(page, '竖的视频')
  await button(page, 'button[aria-label="全屏"]')
  await until('全屏', () => page.run('!!document.fullscreenElement'))
  await sleep(3000)
  assert.ok(await page.run('innerWidth < innerHeight'))
  await button(page, '.player .back')
  await until('退出全屏', () => page.run(`!document.fullscreenElement && !document.querySelector('.filled')`))
})

test('转动手机不重新加载网页', async () => {
  const page = await fresh('old')
  await home(page)
  await page.run('window.mark = 1')
  sh('settings put system accelerometer_rotation 0')
  sh('settings put system user_rotation 1')
  await until('横屏', () => page.run('innerWidth > innerHeight'))
  assert.equal(await page.run('window.mark'), 1)
  sh('settings put system user_rotation 0')
  await until('竖屏', () => page.run('innerWidth < innerHeight'))
  assert.equal(await page.run('window.mark'), 1)
})

test('退到后台没有声音_回来重新问一次域名', async () => {
  const page = await fresh('old')
  await home(page)
  await player(page, '横的视频')
  press('HOME')
  await until('网页知道自己在后台', () => page.run(`document.visibilityState === 'hidden'`))
  await sleep(1000)
  const from = await time(page)
  await sleep(2000)
  assert.ok((await time(page)) - from < 0.3, '还在播放')
  const asked = `performance.getEntriesByType('resource').filter(e => e.name.endsWith('/api/v1/domains')).length`
  const before = await page.run<number>(asked)
  await open()
  await until('回到前台', () => page.run(`document.visibilityState === 'visible'`))
  await until('又问了一次', async () => (await page.run<number>(asked)) > before)
})

// web/away.ts goes by these events. The 发现 page listens for itself, from its frame on another domain.
test('AC130_离开满30分钟回来_网盘重新取一次_嵌在里面的发现页也知道', async () => {
  const page = await fresh('old')
  await home(page)
  await page.tap('.tabbar button', '网盘')
  await page.sees('试用视频')
  const frame = await until('发现页', () => page.contexts.find(c => c.origin === 'https://localhost:8444'))
  await page.run(`seen = []; document.addEventListener('visibilitychange', () => seen.push(document.visibilityState))`, frame.id)
  const lists = () => page.run<number>(`performance.getEntriesByType('resource').filter(e => e.name.includes('/api/v1/saves?')).length`)
  const before = await lists()
  for (const minutes of [0, 30]) {
    press('HOME')
    await until('网页知道自己在后台', () => page.run(`document.visibilityState === 'hidden'`))
    await page.run(`{ const now = Date.now; Date.now = () => now() + ${minutes} * 60000 }`)
    await open()
    await until('回到前台', () => page.run(`document.visibilityState === 'visible'`))
    if (minutes) await until('重新取了一次', async () => (await lists()) > before)
    await sleep(1000)
    assert.equal(await lists(), before + (minutes ? 1 : 0))
  }
  assert.equal(await page.run('seen.join()', frame.id), 'hidden,visible,hidden,visible')
})

// The recovery code comes up by itself, once.
async function mine(page: Page) {
  await page.tap('.tabbar button', '我的')
  await page.sees('我知道了')
}
async function toSwitch(page: Page) {
  await page.tap('button', '我知道了')
  await until('弹窗关掉', () => page.run(`!document.querySelector('.sheet')`))
  await page.tap('button', '切换账号')
  await page.tap('button', '已保存，继续')
  await page.sees('从相册选二维码')
}

test('键盘弹出时网页缩小_输入框看得见', async () => {
  const page = await fresh('old')
  await home(page)
  await mine(page)
  await toSwitch(page)
  const before = await page.run<number>('innerHeight')
  await page.tap('input.code')
  await until('网页缩小', async () => (await page.run<number>('visualViewport.height')) < before - 100)
  await until('输入框在键盘上面', () => page.run(`(() => { const r = document.querySelector('input.code').getBoundingClientRect(); return r.top >= 0 && r.bottom <= visualViewport.height })()`))
  assert.equal(await page.run('innerHeight'), await page.run('Math.round(visualViewport.height)'))
})

test('从相册选图片_取消之后还能再选_截下来的二维码认得出', async () => {
  const page = await fresh('old')
  await home(page)
  await mine(page)
  await sleep(2000) // the sheet slides in
  sh('mkdir -p /sdcard/Pictures && screencap -p /sdcard/Pictures/code.png && am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d file:///sdcard/Pictures/code.png')
  await toSwitch(page)
  for (let i = 0; i < 2; i++) {
    await page.tap('button', '从相册选二维码')
    await until('选图片的界面', () => !inFront())
    await sleep(1000)
    press('BACK')
    await until('回到App', () => inFront())
    await sleep(500)
  }
  await page.tap('button', '从相册选二维码')
  await pickPicture()
  await page.sees('已切换到')
})

test('复制恢复码', async () => {
  const page = await fresh('old')
  await home(page)
  await mine(page)
  await page.tap('.field:nth-child(2) button', '复制')
  await page.sees('已复制')
  // From Android 13 on the system shows the copy for a while, over our buttons.
  const shown = () => /Window\{[^}]*Clipboard/.test(sh('dumpsys window windows'))
  if (+sh('getprop ro.build.version.sdk') > 32) await until('系统的提示', shown)
  await until('系统的提示消失', () => !shown(), 30)
  await toSwitch(page)
  await page.tap('input.code')
  sh('input keyevent PASTE')
  await until('粘贴出来', async () => (await page.run<string>(`document.querySelector('input.code').value`)).replaceAll('-', '') === (await code(page)))
})

test('手机自己没有网_不叫人重装', async () => {
  let page = await fresh('old')
  await home(page)
  await until('离线网页存好', () => page.run(`caches.open('shell').then(c => c.keys()).then(k => k.length === 3)`))
  switches({ old: true, backup: true })
  sh('svc wifi disable; svc data disable')
  try {
    page = await open()
    await until('网页知道没有网', () => page.run('!navigator.onLine'))
    await page.sees('连接失败')
    assert.doesNotMatch(await page.text(), /一直连不上/)
  } finally {
    sh('svc wifi enable; svc data enable')
  }
})

test('付款页交给微信_没有装也不离开App_返回键回到等待支付', async () => {
  const page = await fresh('old')
  await home(page)
  await mine(page)
  await page.tap('button', '我知道了')
  await until('弹窗关掉', () => page.run(`!document.querySelector('.sheet')`))
  await page.tap('button', '续费大会员')
  await page.tap('button', '继续')
  await sleep(600)
  await page.tap('button', '确认支付')
  await page.sees('试用的付款页')
  shot('付款页')
  adb('logcat', '-c')
  await page.tap('a', '打开微信')
  await until('交给系统', () => /START.*weixin:/.test(adb('logcat', '-d')))
  assert.ok(inFront(), front())
  await page.tap('a', '打开支付宝')
  await until('交给系统', () => /START.*alipays:/.test(adb('logcat', '-d')))
  assert.ok(inFront(), front())
  await page.sees('试用的付款页')
  press('BACK')
  await page.sees('等待支付结果')
  switches({ paid: true })
  await (await open()).sees('支付成功')
})

test('Rule_NoBackupNoSharedTask', async () => {
  await fresh('old')
  assert.doesNotMatch(sh('dumpsys package com.niuniu.pan.trial'), /ALLOW_BACKUP/)
  // A task with an affinity shows it as A=, one without shows the activity that began it as I=.
  assert.match(sh('dumpsys activity activities'), /Task\{[^}]* I=com\.niuniu\.pan\.trial\/com\.niuniu\.pan\.MainActivity/)
})

test('Rule_FrameOpensNoApp_网页只打得开微信和支付宝_框里的视频自己播放', async () => {
  const page = await fresh('old')
  await home(page)
  const frame = await until('发现页', () => page.contexts.find(c => c.origin === 'https://localhost:8444'))
  await until('自己播放', () => page.run(`document.querySelector('video').currentTime > 0.5`, frame.id))
  const go = (url: string, contextId?: number) => page.send('Runtime.evaluate', { expression: `void (location.href = '${url}')`, contextId, userGesture: true })
  adb('logcat', '-c')
  await go('weixin://', frame.id)
  await go('tel:10086')
  await sleep(1500)
  assert.doesNotMatch(adb('logcat', '-d'), /START.*(weixin|tel):/)
  assert.ok(await page.run(`!!document.querySelector('video')`, frame.id))
  await go('weixin://') // the same from the page itself does open it
  await until('交给系统', () => /START.*weixin:/.test(adb('logcat', '-d')))
})
