import type { Locator, Page } from '@playwright/test'
import { broken, expect, folder, gate, openFolder, openPlayer, playing, sortBy, test, time, video } from './shell'

const series = () => folder('古装剧', video('第1集.mp4'), video('第2集.mp4'), video('第10集.mp4'))
const seconds = 720
const clock = (page: Page) => page.locator('.clock')
const jump = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const isFull = (page: Page) => page.evaluate(() => !!document.fullscreenElement)
const at = async (page: Page, sec: number) =>
  expect.poll(async () => Math.abs((await time(page)) - sec), `playback near ${sec} s`).toBeLessThan(4)
const fadedOut = (l: Locator) => expect(l).toHaveCSS('opacity', '0')

test('AC34_会员点视频进入播放页并开始播放', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0], '第2集.mp4')
  await expect(page.locator('.player-title')).toHaveText('第2集.mp4')
  expect(api.calls).toContain(`GET /videos/${api.folders[0].videos[1].id}/play`)
})

test('AC34_非会员点视频直接选套餐_不进入播放页', async ({ page, api }) => {
  api.folders = [series()]
  api.member = false
  await openFolder(page, '古装剧')
  await page.locator('.cards').getByText('第1集.mp4').click()
  await expect(page.getByRole('dialog')).toContainText('开通大会员')
  await expect(page.locator('.player')).toHaveCount(0)
  await page.getByRole('button', { name: '关闭' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)

  // Bought meanwhile: the next tap asks the server again.
  api.member = true
  await page.locator('.cards').getByText('第1集.mp4').click()
  await playing(page)
})

test('AC34_看的时候会员到期_换视频时弹窗_当前视频继续', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  api.member = false
  await page.locator('.queue').getByText('第2集.mp4').click()
  await expect(page.getByRole('dialog')).toContainText('开通大会员')
  await expect(page.locator('.player-title')).toHaveText('第1集.mp4')
  await playing(page)
})

// A WebView has a poster of its own for a film without one, and the policy of this page refuses it.
// Before 128 it reported that as an error event of the <video> itself.
test('AC36_封面图没加载出来_不算播放失败', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await page.locator('video').dispatchEvent('error')
  await playing(page)
  await expect(page.getByText('播放失败')).toHaveCount(0)
})

test('AC36_播放出错可以重试_从出错的位置继续', async ({ page, api }) => {
  test.slow() // hls.js keeps trying for about 30 s before it gives up
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  api.cdnDown = true
  await jump(page, '前进 10m').click()
  await expect(page.getByText('播放失败')).toBeVisible({ timeout: 60_000 })

  // The drive is there but this request fails: 重试 says so and stays.
  api.fail = call => (call.endsWith('/play') ? 'offline' : undefined)
  await page.getByRole('button', { name: '重试' }).click()
  await expect(page.getByRole('status')).toHaveText('播放失败，请重试')

  api.fail = () => undefined
  api.cdnDown = false
  await page.getByRole('button', { name: '重试' }).click()
  await at(page, 600)
  await playing(page)
})

test('AC36_重试过之后又回到开头_再出错从开头继续', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  const retry = async () => {
    await broken(page)
    await page.getByRole('button', { name: '重试' }).click()
    await playing(page)
  }
  await jump(page, '前进 10m').click()
  await at(page, 600)
  await retry()
  await at(page, 600)
  // Paused at exactly 0, the one position that reads like "none yet".
  await page.locator('video').evaluate(async (v: HTMLVideoElement) => {
    v.pause()
    v.currentTime = 0
    await new Promise(done => v.addEventListener('seeked', done, { once: true }))
  })
  await retry()
  await at(page, 0)
})

test('AC36_点了重试_等的时候换了别的视频_不打断它', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await broken(page)
  const [late, answer] = gate()
  api.hold = call => (call === 'GET /domains' ? late : undefined)
  await page.getByRole('button', { name: '重试' }).click()
  await page.locator('.queue').getByText('第2集.mp4').click()
  await playing(page)
  api.calls = []
  answer()
  await page.waitForTimeout(300)
  await expect(page.locator('.player-title')).toHaveText('第2集.mp4')
  expect(api.calls.filter(c => c.endsWith('/play'))).toEqual([])
})

test('AC34_看到一半会员到期_重试时弹窗并退回列表', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  api.member = false
  await broken(page)
  await page.getByRole('button', { name: '重试' }).click()
  await expect(page.getByRole('dialog')).toContainText('开通大会员')
  await expect(page.locator('.player')).toHaveCount(0)
})

test('AC35_看到一半视频被删_重试时提示并退回列表', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  api.folders[0].videos.shift()
  await broken(page)
  await page.getByRole('button', { name: '重试' }).click()
  await expect(page.getByRole('status')).toHaveText('视频已被作者删除')
  await expect(page.locator('.player')).toHaveCount(0)
  await expect(page.locator('.cards').getByText('第1集.mp4')).toHaveCount(0)
})

test('AC36_出错后发现被踢下线_重新登录后从出错的位置继续', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await jump(page, '前进 10m').click()
  await at(page, 600)
  await broken(page)
  api.session = 'taken by another device'
  await page.getByRole('button', { name: '重试' }).click()
  await page.getByRole('button', { name: '重新登录' }).click()
  await at(page, 600)
  // Closed and opened again by hand, it starts over.
  await page.locator('.player .back').click()
  await page.locator('.cards').getByText('第1集.mp4').click()
  await playing(page)
  await at(page, 0)
})

test('Rule_刷新播放页_重新问服务器_列表停在当前一集', async ({ page, api }) => {
  api.folders = [folder('健身入门', ...Array.from({ length: 30 }, (_, i) => video(`第${i + 1}天.mp4`)))]
  await openPlayer(page, api.folders[0], '第25天.mp4')
  await page.reload()
  await expect(page.locator('.player-title')).toHaveText('第25天.mp4')
  await expect(page.locator('.queue .on')).toBeInViewport()
  expect(api.calls.filter(c => c.endsWith('/play'))).toHaveLength(2)
})

test('Rule_浏览器前进回到播放页_重新问服务器', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await page.goBack()
  api.member = false
  await page.goForward()
  await expect(page.getByRole('dialog')).toContainText('开通大会员')
  await expect(page.locator('.player')).toHaveCount(0)
})

test('Rule_等播放应答时按前进回到播放页_不会一直转圈', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await page.goBack()
  await expect(page.locator('.player')).toHaveCount(0)
  const plays = () => api.calls.filter(c => c.endsWith('/play')).length
  const [late, release] = gate()
  api.hold = call => (call.endsWith('/play') ? late : undefined)
  await page.locator('.cards').getByText('第2集.mp4').click()
  await expect.poll(plays).toBe(2)
  await page.goForward()
  await expect(page.locator('.player-title')).toHaveText('第1集.mp4')
  release()
  await playing(page)
  await expect(page.locator('.player-title')).toHaveText('第1集.mp4')
})

test('Rule_换集被拒之前退出又前进_不会一直转圈', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  const [late, release] = gate()
  api.hold = call => (call.endsWith('/play') ? late : undefined)
  api.fail = call => (call.endsWith('/play') ? [500, 'INTERNAL'] : undefined)
  await page.locator('.queue').getByText('第2集.mp4').click()
  await expect.poll(() => api.calls.filter(c => c.endsWith('/play')).length).toBe(2)
  api.fail = () => undefined
  await page.goBack()
  await expect(page.locator('.player')).toHaveCount(0)
  await page.goForward()
  await expect(page.locator('.player-title')).toHaveText('第1集.mp4')
  release()
  await playing(page)
})

test('Rule_关掉播放页就停止下载', async ({ page, api }) => {
  api.hold = call => (call === 'segment' ? new Promise(done => setTimeout(done, 400)) : undefined)
  api.folders = [series()]
  await openFolder(page, '古装剧')
  await page.locator('.cards').getByText('第1集.mp4').click()
  await expect.poll(() => api.segments, { intervals: [50] }).toBe(1)
  await page.goBack()
  await expect(page.locator('.player')).toHaveCount(0)
  const asked = api.segments
  await page.waitForTimeout(1500) // time for three more, had it gone on
  expect(api.segments).toBe(asked)
})

test('AC37_从地址直接打开播放页_返回仍逐级退回', async ({ page, api }) => {
  api.folders = [series()]
  const { id, videos } = api.folders[0]
  await page.goto(`/#/folders/${id}/videos/${videos[0].id}`)
  await expect(page.locator('.player-title')).toHaveText('第1集.mp4')
  await page.locator('.player .back').click()
  await expect(page).toHaveURL(new RegExp(`#/folders/${id}$`))
  await page.locator('.sub .back').click()
  await expect(page).toHaveURL(/#\/$/)
})

test('AC37_后退和返回逐级退回_换过视频也一样', async ({ page, api }) => {
  api.folders = [series()]
  const player = page.locator('.player'), files = page.locator('.sub'), folders = page.locator('.rows')
  const ways = [() => page.goBack(), () => page.locator('.back').last().click()]
  await openPlayer(page, api.folders[0])
  for (const leave of ways) {
    await page.locator('.queue').getByText('第2集.mp4').click()
    await expect(page.locator('.player-title')).toHaveText('第2集.mp4')
    await leave()
    await expect(player).toHaveCount(0)
    await expect(files).toBeVisible()
    await leave()
    await expect(files).toHaveCount(0)
    await expect(folders).toBeVisible()
    await folders.getByText('古装剧').click()
    await page.locator('.cards').getByText('第1集.mp4').click()
    await playing(page)
  }
})

test('AC37_全屏时返回先退出全屏', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await page.getByRole('button', { name: '全屏' }).click()
  await expect.poll(() => isFull(page)).toBe(true)
  await page.locator('.player .back').click()
  await expect.poll(() => isFull(page)).toBe(false)
  await expect(page.locator('.queue')).toBeVisible()
  await page.locator('.player .back').click()
  await expect(page.locator('.player')).toHaveCount(0)

  // The system's own 后退 closes the player at once, and must not leave the app in full screen.
  await page.locator('.cards').getByText('第1集.mp4').click()
  await playing(page)
  await page.getByRole('button', { name: '全屏' }).click()
  await expect.poll(() => isFull(page)).toBe(true)
  await page.goBack()
  await expect(page.locator('.player')).toHaveCount(0)
  await expect.poll(() => isFull(page)).toBe(false)
})

test('AC40_播放暂停_声音开关', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  const v = page.locator('video')
  await page.getByRole('button', { name: '暂停' }).click()
  await expect(v).toHaveJSProperty('paused', true)
  await page.locator('.line').getByRole('button', { name: '播放' }).click()
  await playing(page)
  await page.getByRole('button', { name: '关闭声音' }).click()
  await expect(v).toHaveJSProperty('muted', true)
  await page.getByRole('button', { name: '打开声音' }).click()
  await expect(v).toHaveJSProperty('muted', false)
})

test('AC40_六个跳转按钮_不越过开头和结尾', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await page.getByRole('button', { name: '暂停' }).click()
  await jump(page, '后退 10s').click()
  await at(page, 0)
  for (const [name, sec] of [['前进 1m', 60], ['前进 10s', 70], ['后退 1m', 10], ['前进 10m', 610], ['后退 10s', 600], ['前进 10m', seconds], ['后退 10m', 120], ['后退 10m', 0]] as const) {
    await jump(page, name).click()
    await at(page, sec)
  }
})

// A drag along the bar from one share of its length to another, dy pixels off its centre line.
type Pointer = { down(x: number, y: number): Promise<unknown>; move(x: number, y: number): Promise<unknown>; up(): Promise<unknown> }
async function dragBar(page: Page, p: Pointer, from: number, to: number, dy: number) {
  const b = (await page.locator('.track').boundingBox())!
  const x = (share: number) => b.x + b.width * share, y = b.y + b.height / 2 + dy
  await p.down(x(from), y)
  for (let i = 1; i <= 5; i++) await p.move(x(from + ((to - from) * i) / 5), y)
  await p.up()
}
const mouse = (page: Page): Pointer => ({
  down: (x, y) => page.mouse.move(x, y).then(() => page.mouse.down()), move: (x, y) => page.mouse.move(x, y), up: () => page.mouse.up(),
})
// A real finger covers about 24 px. Chrome gives such a touch to the nearest thing with a click handler,
// which was the button below the bar until the bar got its own.
async function finger(page: Page): Promise<Pointer> {
  const cdp = await page.context().newCDPSession(page)
  const send = (type: 'touchStart' | 'touchMove' | 'touchEnd', points: { x: number; y: number }[]) =>
    cdp.send('Input.dispatchTouchEvent', { type, touchPoints: points.map(p => ({ ...p, radiusX: 12, radiusY: 12 })) })
  return { down: (x, y) => send('touchStart', [{ x, y }]), move: (x, y) => send('touchMove', [{ x, y }]), up: () => send('touchEnd', []) }
}

test('AC40_拖动进度条_手指不必落准', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  for (const p of [mouse(page), await finger(page)])
    for (const dy of [-20, 0, 10]) {
      await dragBar(page, p, 0.05, 0.75, dy)
      await at(page, seconds * 0.75)
      await dragBar(page, p, 0.9, 0.25, dy)
      await at(page, seconds * 0.25)
    }
})

test('AC40_页面上有选中的文字时_鼠标仍能拖动进度条', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await page.evaluate(() => getSelection()!.selectAllChildren(document.querySelector('.player')!))
  await dragBar(page, mouse(page), 0.1, 0.5, 0)
  await at(page, seconds * 0.5)
})

test('AC40_拖到一半出错_重试后进度照常走', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  const b = (await page.locator('.track').boundingBox())!
  await page.mouse.move(b.x + 20, b.y)
  await page.mouse.down()
  await page.mouse.move(b.x + 200, b.y)
  await broken(page) // takes the bar away from under the pointer
  await page.mouse.up()
  await page.getByRole('button', { name: '重试' }).click()
  await playing(page)
  const shown = await clock(page).textContent()
  await expect(clock(page)).not.toHaveText(shown!)
})

test('AC40_控件自动隐藏后仍能拖动_轻点只唤出控件', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  const controls = page.locator('.controls')
  for (const p of [mouse(page), await finger(page)]) {
    await fadedOut(controls)
    await dragBar(page, p, 0.1, 0.5, 0)
    await at(page, seconds * 0.5)
    await fadedOut(controls)
    await dragBar(page, p, 0.9, 0.9, 0)
    await expect(controls).toHaveCSS('opacity', '1')
    expect(await time(page)).toBeLessThan(seconds * 0.6)
    await jump(page, '后退 10m').click()
  }
})

// 后退 on the left, 前进 on the right, all six and the title on top of the picture.
async function expectOverlay(page: Page) {
  const size = page.viewportSize()!
  await expect.poll(() => page.locator('.frame').boundingBox()).toEqual({ x: 0, y: 0, width: size.width, height: size.height })
  await expect(page.locator('.player-title')).toHaveText('第1集.mp4')
  for (const [way, side] of [['后退', 0], ['前进', 1]] as const)
    for (const step of ['10m', '1m', '10s']) {
      const b = (await jump(page, `${way} ${step}`).boundingBox())!
      expect(Math.round(b.x / size.width), `${way} ${step}`).toBe(side)
      expect(b.y).toBeGreaterThan(0)
      expect(b.y + b.height).toBeLessThan(size.height)
    }
  await jump(page, '前进 10m').click()
  await at(page, 600)
  // The title and the buttons leave with the controls, and a tap where a button was only wakes them.
  for (const part of ['.controls', '.stage .subhead', '.group >> nth=0', '.group >> nth=1']) await fadedOut(page.locator(part))
  const b = (await jump(page, '后退 10m').boundingBox())!
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2)
  await expect(page.locator('.controls')).toHaveCSS('opacity', '1')
  expect(await time(page)).toBeGreaterThan(590)
}

test('AC40_全屏时画面上有标题返回和六个按钮', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await page.getByRole('button', { name: '全屏' }).click()
  await expect.poll(() => isFull(page)).toBe(true)
  await expectOverlay(page)
  await page.getByRole('button', { name: '退出全屏' }).click()
  await expect.poll(() => isFull(page)).toBe(false)
  await expect(page.locator('.queue')).toBeVisible()
})

test('AC40_手机横过来时画面占满屏幕_按钮齐全', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await page.setViewportSize({ width: 740, height: 360 })
  await expectOverlay(page)
  await page.locator('.player .back').click()
  await expect(page.locator('.player')).toHaveCount(0)
})

test('AC40_iPhone用系统播放器全屏', async ({ page, api }) => {
  // What an iPhone's Safari lacks and has. Its HLS playback itself is checked on a real one (T9).
  await page.addInitScript(() => {
    delete (window as any).MediaSource
    delete (Element.prototype as any).requestFullscreen
    ;(HTMLVideoElement.prototype as any).webkitEnterFullscreen = () => ((window as any).systemPlayer = true)
    Object.defineProperty(HTMLMediaElement.prototype, 'duration', { get: () => 720 })
  })
  await page.route('**/*.m3u8*', () => {}) // Chromium cannot play it here, so it never gets to try
  api.folders = [series()]
  await openFolder(page, '古装剧')
  await page.locator('.cards').getByText('第1集.mp4').click()
  await expect(page.locator('video')).toHaveAttribute('src', /\/api\/v1\/hls\/\d+\.m3u8\?/)
  await page.locator('video').dispatchEvent('durationchange')
  await page.getByRole('button', { name: '全屏' }).click()
  expect(await page.evaluate(() => (window as any).systemPlayer)).toBe(true)
})

test('AC41_画面固定在上方_下方是文件夹的列表', async ({ page, api }) => {
  api.folders = [folder('健身入门', ...Array.from({ length: 30 }, (_, i) => video(`第${i + 1}天.mp4`)))]
  await openPlayer(page, api.folders[0], '第15天.mp4')
  const list = page.locator('.queue'), current = page.locator('.queue .on')
  await expect(page.locator('.listhead h2')).toHaveText('健身入门')
  await expect(list.locator('li')).toHaveCount(30)
  await expect(current).toHaveText(/第15天\.mp4/)
  await expect(current).toBeInViewport()

  const top = () => page.locator('.frame').boundingBox()
  const before = await top()
  await list.evaluate(e => e.scrollTo(0, e.scrollHeight))
  await expect(list.locator('li').last()).toBeInViewport()
  expect(await top()).toEqual(before)

  await list.getByText('第30天.mp4').click()
  await expect(page.locator('.player-title')).toHaveText('第30天.mp4')
  await expect(current).toHaveText(/第30天\.mp4/)
  await playing(page)
})

test('AC41_播放页改排序_文件列表跟着变_不打断播放', async ({ page, api }) => {
  api.folders = [series()]
  await openPlayer(page, api.folders[0])
  await jump(page, '前进 1m').click()
  await sortBy(page, '.listhead', '名字倒序')
  await expect(page.locator('.queue .title')).toHaveText(['第10集.mp4', '第2集.mp4', '第1集.mp4'])
  await at(page, 60)
  await page.locator('.player .back').click()
  await expect(page.locator('.cards .title')).toHaveText(['第10集.mp4', '第2集.mp4', '第1集.mp4'])
})
