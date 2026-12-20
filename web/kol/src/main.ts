import { createApp } from 'vue'
import { createRouter, createWebHashHistory } from 'vue-router'
import App from './App.vue'
import { getToken } from './api'
import Login from './views/Login.vue'
import Profile from './views/Profile.vue'
import Folders from './views/Folders.vue'
import FolderVideos from './views/FolderVideos.vue'
import Posts from './views/Posts.vue'

// Hash history: Nginx serves the built files as they are, with no fallback rule to keep in sync.
const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/login', component: Login },
    { path: '/', component: Profile },
    { path: '/folders', component: Folders },
    { path: '/folders/:id', component: FolderVideos, props: true },
    { path: '/posts', component: Posts },
  ],
})

router.beforeEach(to => (to.path !== '/login' && !getToken() ? '/login' : true))

createApp(App).use(router).mount('#app')
