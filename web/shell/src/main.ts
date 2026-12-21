import { createApp } from 'vue'
import { createRouter, createWebHashHistory } from 'vue-router'
import App from './App.vue'
import Home from './views/Home.vue'
import Folder from './views/Folder.vue'
import Player from './views/Player.vue'

// Hash history: Nginx serves the built files as they are, with no fallback rule to keep in sync.
// Sub-pages are nested so the pages under them stay mounted: going back keeps the scroll position.
const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    {
      path: '/',
      component: Home,
      children: [
        {
          path: 'folders/:fid',
          name: 'folder',
          component: Folder,
          props: true,
          children: [{ path: 'videos/:vid', name: 'player', component: Player, props: true }],
        },
      ],
    },
    { path: '/:rest(.*)*', redirect: '/' },
  ],
})

// Ask the browser not to evict localStorage under storage pressure: losing it means a silent new
// account (risk R6). Browsers may ignore it.
navigator.storage?.persist?.()

createApp(App).use(router).mount('#app')
