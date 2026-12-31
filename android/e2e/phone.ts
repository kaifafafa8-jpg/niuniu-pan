import { execFileSync } from 'node:child_process'
import { mkdirSync, writeFileSync } from 'node:fs'
import { setTimeout as sleep } from 'node:timers/promises'

// A phone or an emulator with the trial app, seen from outside: adb for what a person does to the phone, and the debug
// connection of the WebView to look into the page. Touches are real ones, so the page takes them for a user's.
const APP = 'com.niuniu.pan.trial'
export const OLD = 'https://localhost:8441', NEW = 'https://localhost:8442'

const built = (name: string) => new URL(`../build/trial/${name}`, import.meta.url).pathname
export const adb = (...args: string[]) => execFileSync('adb', args, { encoding: 'utf8', maxBuffer: 1 << 26 })
export const sh = (command: string) => adb('shell', command).trim()

export async function until<T>(what: string, look: () => T | Promise<T>, seconds = 20): Promise<NonNullable<T>> {
  const end = Date.now() + seconds * 1000
  let last: unknown
  while (Date.now() < end) {
    try {
      const seen = (last = await look())
      if (seen) return seen
    } catch (e) {
      last = e
    }
    await sleep(200)
  }
  throw new Error(`${what}: not within ${seconds} s, last ${last}`)
}

export const install = (which: 'old' | 'new') => {
  adb('install', '-r', built(`${which}.apk`))
  sh('sleep 2') // Android stops the old one once more after it says that it is done
}
// For a person to look at: what a test cannot judge.
export function shot(name: string) {
  mkdirSync(built('shots'), { recursive: true })
  writeFileSync(built(`shots/${name}.png`), execFileSync('adb', ['exec-out', 'screencap', '-p'], { maxBuffer: 1 << 26 }))
}
export const flip = (values: Record<string, boolean>) =>
  sh(`am start -W -n ${APP}/com.niuniu.pan.Switches ${Object.entries(values).map(([k, v]) => `--ez ${k} ${v}`).join(' ')}`)
export const switches = (values: Record<string, boolean>) => {
  flip(values)
  stop()
}
export const stop = () => sh(`am force-stop ${APP}`)
export const press = (key: 'BACK' | 'HOME') => sh(`input keyevent ${key}`)
export const front = () => sh('dumpsys activity activities').match(/(?:topResumedActivity|mResumedActivity|ResumedActivity)[=:].*? ([\w.]+\/[\w.$]+)/)?.[1] ?? ''
export const inFront = () => front().startsWith(`${APP}/`)
export const ownWindow = () => sh('dumpsys window windows').split('Window #').find(w => /^\d+ [^\n]*MainActivity\}/.test(w)) ?? ''
// The address the app has kept, from its own file.
export const keptStart = () => {
  try {
    return sh(`run-as ${APP} sh -c 'cat shared_prefs/kept.xml'`).match(/name="start">([^<]+)</)?.[1] ?? ''
  } catch {
    return ''
  }
}

// A phone that never had the app, but for these switches.
export async function fresh(which: 'old' | 'new', values: Record<string, boolean> = {}) {
  sh(`pm uninstall ${APP} || true`) // old over new is a downgrade, which a phone refuses
  install(which)
  switches(values)
  return open()
}

export async function open() {
  sh(`am start -W -n ${APP}/com.niuniu.pan.MainActivity`)
  return attach()
}

export class Page {
  private id = 0
  private waiting = new Map<number, (m: any) => void>()
  contexts: { id: number; origin: string }[] = []
  private socket: WebSocket
  constructor(socket: WebSocket) {
    this.socket = socket
    socket.onmessage = e => {
      const m = JSON.parse(e.data)
      if (m.id) this.waiting.get(m.id)?.(m)
      else if (m.method === 'Runtime.executionContextCreated') this.contexts.push(m.params.context)
      else if (m.method === 'Runtime.executionContextsCleared') this.contexts = []
    }
  }
  send(method: string, params: object = {}): Promise<any> {
    const id = ++this.id
    this.socket.send(JSON.stringify({ id, method, params }))
    return new Promise((done, fail) => {
      const timer = setTimeout(() => fail(new Error(`${method}: no answer`)), 10_000)
      this.waiting.set(id, m => (clearTimeout(timer), m.error ? fail(new Error(m.error.message)) : done(m.result)))
    })
  }
  async run<T = any>(code: string, contextId?: number): Promise<T> {
    const { result, exceptionDetails } = await this.send('Runtime.evaluate', { expression: code, awaitPromise: true, returnByValue: true, contextId })
    if (exceptionDetails) throw new Error(exceptionDetails.exception?.description ?? exceptionDetails.text)
    return result.value
  }
  text = () => this.run<string>('document.body.innerText')
  sees = (text: string, seconds?: number) => until(`「${text}」`, async () => {
    const all = await this.text()
    if (!all.includes(text)) throw new Error(`the page says: ${all}`)
    return true
  }, seconds)

  // The middle of the first visible element that fits, in pixels of the screen.
  private spot = (selector: string, text = '') => until(`${selector} ${text}`, async () => {
    const at = await this.run<[number, number] | null>(`(() => {
      for (const e of document.querySelectorAll(${JSON.stringify(selector)})) {
        const r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2
        if ((e.innerText ?? '').includes(${JSON.stringify(text)}) && r.width && e.contains(document.elementFromPoint(x, y))) return [x * devicePixelRatio, y * devicePixelRatio]
      }
      return null
    })()`)
    if (!at) return null
    // Just back from another app, `dumpsys activity top` shows that one's views for up to a second more. Then this throws.
    const [left, top] = corner()
    return [Math.round(at[0] + left), Math.round(at[1] + top)]
  })
  async tap(selector: string, text?: string) {
    const [x, y] = await this.spot(selector, text)
    sh(`input tap ${x} ${y}`)
  }
}

// The only picture on the phone: the files of Android 12 or the photo picker of later ones.
export async function pickPicture() {
  const [, left, top, right, bottom] = await until('图片', () => {
    const all = sh('uiautomator dump /sdcard/screen.xml > /dev/null && cat /sdcard/screen.xml')
    const found = all.match(/(?:resource-id="[^"]*:id\/icon_thumb"|content-desc="[^"]* taken on [^"]*")[^>]*bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"/)
    if (!found) throw new Error(all.match(/(resource-id|text|content-desc)="[^"]+"/g)?.join(' '))
    return found
  })
  sh(`input tap ${(+left + +right) >> 1} ${(+top + +bottom) >> 1}`)
}

// Where the page begins on the screen: below the status bar, or in full screen below the camera, where the window begins.
function corner() {
  const [, left, top] = ownWindow().match(/\bm?frame=\[(\d+),(\d+)\]/i)!
  const stack: [number, number, number][] = []
  for (const line of sh('dumpsys activity top').split('\n')) {
    const m = line.match(/^( *)([\w.$]+)\{\S+ \S+ \S+ (-?\d+),(-?\d+)-(-?\d+),(-?\d+)/)
    if (!m) continue
    while (stack.length && stack.at(-1)![0] >= m[1].length) stack.pop()
    const [, x, y] = stack.at(-1) ?? [0, +left, +top]
    stack.push([m[1].length, x + Number(m[3]), y + Number(m[4])])
    if (/WebView$|FullScreenView$/.test(m[2]) && line.includes(' V')) return stack.at(-1)!.slice(1)
  }
  throw new Error('no WebView on the screen')
}

async function attach() {
  const url = await until('the page', async () => {
    adb('forward', 'tcp:9222', `localabstract:webview_devtools_remote_${sh(`pidof ${APP}`)}`)
    return (await (await fetch('http://127.0.0.1:9222/json')).json()).find((t: any) => t.type === 'page')?.webSocketDebuggerUrl
  }, 60)
  const socket = new WebSocket(url)
  await new Promise((done, fail) => { socket.onopen = done; socket.onerror = fail })
  const page = new Page(socket)
  await page.send('Runtime.enable')
  return page
}
