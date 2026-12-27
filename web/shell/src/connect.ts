import { ref } from 'vue'
import { ApiError, firstRequest, isCode, logIn, ownCode, plainCode, RECOVERY, screenFor, state, TOKEN } from './api'

// Finding the drive domain (contract: 换域名). The icon on the home screen always opens the domain it was made with. When
// that one is blocked, this page still comes up, from the phone itself (public/sw.js), asks where the drive is now, and
// takes the recovery code there.

const LIST = 'domains'
const KEY = 'domain_key'

// What the server signs. It is sent, and kept, as base64url(JSON) + "." + base64url(signature).
type List = { v: number; drive: string; backups: string[]; mail: string }

const bytes = (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), c => c.charCodeAt(0))
const read = (list: string): List => JSON.parse(new TextDecoder().decode(bytes(list.split('.')[0])))

// The list on this phone. A phone without a recovery code has none.
export function held() {
  const list = localStorage.getItem(LIST)
  return list ? read(list) : undefined
}

const importKey = async (key: string) =>
  crypto.subtle.importKey('raw', bytes(key), { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify'])

// Keeps a list that is signed with our key and newer than the one here, and gives the drive in it. The signature is
// against whoever gets hold of a backup: he must not lead phones, and with them the recovery codes, to a site of his
// own. The version is against an old list of ours, with a domain we may no longer own.
async function keep(list: string, signal: AbortSignal) {
  try {
    const [body, signature] = list.split('.')
    const key = await importKey(localStorage.getItem(KEY)!) // throws while this phone has none
    const ours = await crypto.subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, key, bytes(signature), bytes(body))
    const { v, drive } = read(list)
    if (!ours || signal.aborted || !Number.isSafeInteger(v) || v <= (held()?.v ?? 0)) return
    localStorage.setItem(LIST, list)
    return drive
  } catch {} // no list at all
}

const same = (a: string, b: string) => new URL(a).origin === new URL(b).origin

// Where the 发现 page is. Undefined until the drive has been asked, '' when it did not say.
export const find = ref<string>()

// What lies over the page while the drive does not answer.
export const trouble = ref<'' | 'connecting' | 'failed'>('')

// The address in a newer APK than the one that set this phone up. Good for this run only.
let apk = ''

// First of all at every start, before the router looks at the address: takes out of it what a jump or the APK put behind
// the "#", so that no recovery code stands there once there is something to see.
export function arrive() {
  const [, what, value] = location.hash.match(/^#(rc|apk)=(.*)/) ?? []
  if (!what) return
  history.replaceState(null, '', location.pathname)
  if (what === 'apk') apk = /^https:\/\/[\w.-]+(:\d+)?$/.test(value) ? value : ''
  else {
    // The account this domain already has wins: the user may have switched to it here.
    const code = plainCode(value)
    if (isCode(code) && !ownCode()) localStorage.setItem(RECOVERY, code)
  }
}

// Whatever is on its way belongs to one address, asked in one round. The next address, or round, drops all of it.
let current = new AbortController()
// A loud round, which the user waits for, has no result yet.
let waiting = false
function next(loud: boolean) {
  current.abort()
  waiting = loud
  return (current = new AbortController()).signal
}

// The 重新登录 on its way. It is not part of a round: a silent one that turns to another address, and finds nobody there,
// would leave the user with nothing to press.
let login = new AbortController()

// The request that a 重试 is there for.
let again: (() => void) | undefined

// The start has no answer yet. The state does not tell: a 重新登录 on its way looks the same, and the token it replaces
// would get a 401 that ends the new login.
let starting = false

export function boot() {
  login.abort()
  starting = true
  state.value = 'boot'
  again = undefined
  round(true)
}

// Every 重试 in the shell first finds out whether the drive is still here; only then its request goes out again. The one
// on the failure page has none of its own: it carries on for the 重试 that led there.
export function retry(request?: () => void) {
  if (state.value !== 'ready') return boot()
  again = request ?? again
  round(true)
}

// Back in the foreground. A phone keeps the app for days without starting it, so a start is not enough to hear of a new
// domain. Not while the screen has a 重试 of its own, or nothing to do with the domain.
export function lookAgain() {
  if (state.value === 'ready' && !waiting) round(false)
}

// 重新登录. The domain has just answered, so no other is asked; 重试 does that if this one is gone by now. The round goes
// on: its answer, with the 发现 page in it, may not be here yet.
export function relogin() {
  const { signal } = (login = new AbortController())
  state.value = 'boot'
  const timer = setTimeout(() => { if (!signal.aborted) state.value = 'network' }, 10000)
  logIn(signal).catch(e => { if (!signal.aborted) state.value = screenFor(e, 'reset') }).finally(() => clearTimeout(timer))
}

// A phone without a recovery code has no list, so only this domain is asked, for an account. The icon goes on opening
// this domain: an account it has never heard of would be lost with the next switch.
function round(loud: boolean) {
  if (loud) trouble.value = ''
  probe(held()?.drive ?? location.origin, loud)
}

// A plain GET without anything of our own in it: a header more, and the browser would ask for permission first, which
// neither the server nor the bucket answers. Null is an answer too, but an error.
async function get(url: string, signal: AbortSignal) {
  const res = await fetch(url, { signal, credentials: 'omit', cache: 'no-store' })
  return res.ok ? res.text().catch(() => null) : null
}
type Domains = { list: string; key: string; find: string }
async function getDomains(drive: string, signal: AbortSignal): Promise<Partial<Domains>> {
  const text = await get(`${drive}/api/v1/domains`, signal)
  try {
    return JSON.parse(text!) ?? {}
  } catch {
    return {}
  }
}

// Asks one address until it answers. Any answer will do, also an error: the domain works then, and moving would not help.
function probe(want: string, loud: boolean) {
  const signal = next(loud)
  const here = same(want, location.origin)
  const code = ownCode()
  let connected = false
  let refused = false
  let left: number | undefined // of the backups asked, those without a result
  let start: 'none' | 'asked' | 'failed' = here && starting ? 'asked' : 'none'

  const later = (ms: number, what: () => void) => setTimeout(() => { if (!signal.aborted) what() }, ms)
  const show = (what: 'connecting' | 'failed') => {
    if (loud && !connected && trouble.value !== 'failed') trouble.value = what
  }
  const giveUp = () => { if (refused && left === 0) show('failed') }

  // It is only this request that failed if the domain answers another one. Until then the domain itself is gone.
  function startFailed() {
    start = 'failed'
    if (connected) state.value = 'network'
  }

  function connect() {
    connected = true
    waiting = false
    if (start === 'failed') state.value = 'network'
    if (!loud) return
    trouble.value = ''
    again?.()
    again = undefined
  }

  // Their answer does not mean that the drive has moved. Only a newer list with another drive in it does.
  function askBackups() {
    if (connected || left !== undefined) return
    show('connecting')
    const lists: Promise<string | null | undefined>[] = (held()?.backups ?? []).map(url => get(url, signal))
    if (code && apk) lists.push(getDomains(apk, signal).then(d => d.list))
    left = lists.length
    for (const list of lists)
      list.then(async list => {
        const drive = list && await keep(list, signal)
        if (drive && !connected && !same(drive, want)) probe(drive, loud)
      }).catch(() => {}).finally(() => { left!--; if (!signal.aborted) giveUp() })
  }

  async function answered(d: Partial<Domains>) {
    if (here) {
      // Its own key and 发现 page a domain names over HTTPS. Another domain's word for them is worth nothing.
      const good = d.key && await importKey(d.key).catch(() => null)
      if (signal.aborted) return
      if (good) localStorage.setItem(KEY, d.key!)
      find.value = d.find || find.value || ''
    }
    const drive = d.list && await keep(d.list, signal)
    if (signal.aborted) return
    if (drive && !same(drive, want)) probe(drive, loud)
    else if (here) connect()
    else jump(want)
  }

  function lost() {
    if (signal.aborted) return
    refused = true
    if (here) find.value ||= ''
    askBackups()
    giveUp()
  }

  // The request the app starts with. An answer to it is an answer of the domain.
  async function begin() {
    try {
      await firstRequest(signal)
    } catch (e) {
      if (signal.aborted) return
      if (!(e as ApiError).status) {
        startFailed()
        if (!code) lost()
        return
      }
      state.value = screenFor(e, localStorage.getItem(TOKEN) ? 'kicked' : 'reset')
    }
    start = 'none'
    starting = false
    connect()
    if (!code && state.value === 'ready') round(false)
  }

  if (start === 'asked') begin()
  if (code) getDomains(want, signal).then(answered, lost)
  later(3000, askBackups)
  later(10000, () => {
    if (start === 'asked') startFailed()
    show('failed')
  })
}

function jump(drive: string) {
  next(false)
  login.abort()
  // This login ends with the one over there. Were the drive to come back to this domain, the dead one would tell the
  // user that another device had taken his account. And without one the pages here have nothing more to ask.
  localStorage.removeItem(TOKEN)
  state.value = 'boot'
  trouble.value = ''
  location.replace(`${drive}/#rc=${ownCode()}`)
}
