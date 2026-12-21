import { ref, watch, type Ref } from 'vue'
import type { Router } from 'vue-router'

// The tab lives outside the components: a re-login rebuilds the app and must land on the same tab.
// Switching tabs is not a history entry; only sub-pages are (folder, player).
export type Tab = 'discover' | 'drive' | 'me'
export const tab = ref<Tab>('discover')

export const folderIcon =
  'M3 6.5A1.5 1.5 0 0 1 4.5 5h4.2l2 2h8.8A1.5 1.5 0 0 1 21 8.5v9a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5v-11Z'

// One short line at the bottom of the screen, for what happened when a page had to close itself.
export const notice = ref('')
let timer = 0
export function notify(text: string) {
  notice.value = text
  clearTimeout(timer)
  timer = window.setTimeout(() => (notice.value = ''), 3000)
}

// A choice kept in localStorage: an iOS Web Clip is often killed and restarted by the system.
export function stored<T extends string>(key: string, values: readonly T[]): Ref<T> {
  const saved = localStorage.getItem(key) as T
  const r = ref(values.includes(saved) ? saved : values[0]) as Ref<T>
  watch(r, v => localStorage.setItem(key, v))
  return r
}

// Names sort digits first, then Latin, then Chinese by pinyin, with numbers compared by value
// ("第2集" before "第10集"). The zh collator alone puts Chinese before Latin, hence the rank.
const collator = new Intl.Collator('zh-CN', { numeric: true })
const rank = (s: string) => (/^\d/.test(s) ? 0 : /^[a-z]/i.test(s) ? 1 : 2)
export const byName = (a: string, b: string) => rank(a) - rank(b) || collator.compare(a, b)

export function duration(sec: number | null): string {
  if (sec === null) return ''
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60
  const mm = String(m).padStart(2, '0'), ss = String(s).padStart(2, '0')
  return h ? `${h}:${mm}:${ss}` : `${m}:${ss}`
}

// back leaves a sub-page. A sub-page opened as the first entry (a link pasted into a new tab) has
// nothing behind it, so it is replaced by its parent instead.
export function back(router: Router, parent: string) {
  if (history.state?.back) router.back()
  else router.replace(parent)
}
