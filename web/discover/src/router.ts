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
