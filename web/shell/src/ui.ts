import { ref, shallowRef, watch, type Ref } from 'vue'
import type { Router } from 'vue-router'
import { onReturn } from '../../away'

// The tab lives outside the components: a re-login rebuilds the app and must land on the same tab.
// Switching tabs is not a history entry; only sub-pages are (folder, player).
export type Tab = 'discover' | 'drive' | 'me'
export const tab = ref<Tab>('discover')

// The two parts of 网盘. There is only the first one until something has been bought.
export const part = ref<'saved' | 'bought'>('saved')

// The folder 立即查看 leads to, or 查看资源 under a post that was saved: the next look at the list starts at the top, newest first, and marks it.
export const justSaved = ref('')
// The same for 查看资源: the folder, in the list of what was bought from this KOL.
export const justBought = ref<{ kid: string; fid: string } | null>(null)
// 立即查看 and 查看资源 lead to 网盘 from wherever 发现 was open. Home.vue goes there.
export function toDrive(to: { saved: string } | { kid: string; fid: string }) {
  if ('saved' in to) justSaved.value = to.saved
  else justBought.value = to
  tab.value = 'drive'
  visit.value = null
}

// The folder that has just come into 网盘, or was deleted there: 发现 has a button for it.
export const owned = shallowRef<{ fid: string; on: boolean }>()

// 查看主页: the page of this KOL in 发现, which lies over the folders until it closes.
export const visit = shallowRef<{ id: string; name: string; avatar_url: string | null } | null>(null)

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

// How often the user has come back after a long time. The list in sight loads anew, any other when it is next looked at.
export const returns = ref(0)
onReturn(() => returns.value++)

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
const byName = (a: string, b: string) => rank(a) - rank(b) || collator.compare(a, b)

// Both lists sort in the browser. "recent" and "default" are the server's own order: newest save first,
// and the order the KOL arranged. name_desc is name turned around as a whole.
export function sorted<T>(list: T[], order: string, name: (item: T) => string): T[] {
  if (order === 'oldest') return [...list].reverse()
  if (order === 'name') return [...list].sort((a, b) => byName(name(a), name(b)))
  if (order === 'name_desc') return [...list].sort((a, b) => byName(name(b), name(a)))
  return list
}

// A user has no name of their own yet: everyone goes by one of these, chosen by user id.
const names = [
  '云朵', '星星', '月亮', '太阳', '彩虹', '微风', '雪花', '露珠', '海浪', '山谷',
  '森林', '草地', '溪水', '晴天', '春天', '夏天', '秋天', '冬天', '橘子', '菠萝',
  '葡萄', '西瓜', '栗子', '花生', '芝麻', '饼干', '布丁', '汤圆', '年糕', '麻薯',
]
export const nameOf = (id: string) => `${names[Number(id) % names.length]}牛牛`

// 9999, 1.2万, 23万: cut, never rounded up. The same as in 发现.
export function count(n: number): string {
  if (n < 10000) return String(n)
  const w = Math.floor(n / 1000) / 10
  return `${w < 10 ? w : Math.floor(w)}万`
}

export function duration(sec: number): string {
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60
  const mm = String(m).padStart(2, '0'), ss = String(s).padStart(2, '0')
  return h ? `${h}:${mm}:${ss}` : `${m}:${ss}`
}

// back leaves a sub-page for the page it belongs to. When that page is not the one before it in the
// history (a link pasted into the address bar), it takes the sub-page's place instead.
export function back(router: Router, parent: string) {
  if (history.state?.back === parent) router.back()
  else router.replace(parent)
}

// The sheets that may lie over any page: buy, account, switch. The address says which one is open (?sheet=…),
// so each is one history entry of the page below it, and the phone's back key closes it. name and seen
// belong to that page (Folder.vue) and must be on this entry too, for a reload.
export function openSheet(router: Router, query: { sheet: string; vid?: string; fid?: string }) {
  const { name, seen } = history.state ?? {}
  router.push({ path: router.currentRoute.value.path, query, state: { name, seen } })
}
export const closeSheet = (router: Router) => back(router, router.currentRoute.value.path)
