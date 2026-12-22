import { createRouter, createWebHashHistory } from 'vue-router'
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

// The second half of a double tap must not hit what the first one uncovered: under 返回 lies 推荐, which
// would take the feed back to its top. Only clicks: a swipe may start at once.
let changed = -300
router.isReady().then(() => router.afterEach(() => (changed = performance.now())))
addEventListener('click', e => performance.now() - changed < 300 && e.stopPropagation(), true)
