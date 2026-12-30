import { createApp } from 'vue'
import { createRouter, createWebHashHistory } from 'vue-router'
import App from './App.vue'
import Home from './views/Home.vue'
import BoughtKol from './views/BoughtKol.vue'
import Pictures from './views/Pictures.vue'
import Folder from './views/Folder.vue'
import Player from './views/Player.vue'
import Save from './views/Save.vue'
import { pictures } from '../../picture'
import { arrive } from './connect'

arrive()

// Hash history: Nginx serves the built files as they are, with no fallback rule to keep in sync.
// Sub-pages are nested so the pages under them stay mounted: going back keeps the scroll position.
// Ids go into request paths as they are, so an address with anything but digits is not a page.
const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    {
      path: '/',
      component: Home,
      children: [
        // The save sheet is a page of the history too, so the phone's back key closes it.
        { path: 'save/:id(\\d+)', name: 'save', component: Save, props: true },
        {
          path: 'folders/:fid(\\d+)',
          component: Folder,
          props: true,
          children: [{ path: 'videos/:vid(\\d+)', component: Player }],
        },
        // What was bought from one KOL, and in it the folders, of films or of pictures.
        {
          path: 'bought/:kid(\\d+)',
          component: BoughtKol,
          props: true,
          children: [
            { path: 'folders/:fid(\\d+)', component: Folder, props: true, children: [{ path: 'videos/:vid(\\d+)', component: Player }] },
            { path: 'pictures/:fid(\\d+)', component: Pictures, props: true },
          ],
        },
      ],
    },
    { path: '/:rest(.*)*', redirect: '/' },
  ],
})

// Ask the browser not to evict localStorage under storage pressure: losing it means a silent new
// account. Browsers may ignore it.
navigator.storage?.persist?.()

// Keeps this page on the phone, for the day the domain is blocked. A browser without service workers does without.
if (import.meta.env.PROD) navigator.serviceWorker?.register('/sw.js').catch(() => {})

createApp(App).directive('picture', pictures('.queue, .sheet, .layer')).use(router).mount('#app')
