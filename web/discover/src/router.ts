import { createRouter, createWebHashHistory } from 'vue-router'
import { followed, follows, type Kol as Author } from './api'
import { receive } from './shell'
import Feed from './views/Feed.vue'
import Kol from './views/Kol.vue'

// The KOL page is nested so the feed under it stays mounted and keeps its scroll position. An open
// picture or video is ?view=1 on whichever page it was opened from, so the phone's back key closes it.
export const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/', name: 'feed', component: Feed, children: [{ path: 'kols/:id(\\d+)', name: 'kol', component: Kol, props: true }] },
    { path: '/:rest(.*)*', redirect: '/' },
  ],
})

// The name and the face go along, so the page has them at once. The page asks the server for the KOL, which counts as
// having seen what is new. Always a new list, also without a dot: an answer that is on its way may still have one.
export function openKol({ id, name, avatar_url }: Author) {
  if (follows(id)) followed.value = followed.value!.map(k => (k.id === id ? { ...k, has_new: false } : k))
  router.push({ name: 'kol', params: { id }, state: { name, avatar_url } })
}

// 查看主页 in 网盘. The shell brings this page to the front and goes back there once the page of the KOL has closed.
receive('kol', ({ id, name, avatar_url }) => openKol({ id, name, avatar_url }))

// 立即查看 or 查看资源 has taken the user to 网盘. What is open here closes: its entries in the history would swallow the
// next presses of the back key there, with nothing to be seen.
receive('home', () => {
  const { name, query } = router.currentRoute.value
  const open = Number(name === 'kol') + Number(query.view !== undefined)
  if (open) router.go(-open)
})

// The second half of a double tap must not hit what the first one uncovered: under 返回 lies 推荐, which
// would take the feed back to its top. Only clicks: a swipe may start at once.
let changed = -300
router.isReady().then(() => router.afterEach(() => (changed = performance.now())))
addEventListener('click', e => performance.now() - changed < 300 && e.stopPropagation(), true)
