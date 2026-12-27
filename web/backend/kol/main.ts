import { start } from '../shared/start'
import App from './App.vue'
import FolderVideos from './views/FolderVideos.vue'
import Folders from './views/Folders.vue'
import Posts from './views/Posts.vue'
import Profile from './views/Profile.vue'
import Stats from './views/Stats.vue'

start('kol', ' KOL 后台', App, [
  { path: '/', component: Profile },
  { path: '/folders', component: Folders },
  { path: '/folders/:id', component: FolderVideos, props: true },
  { path: '/posts', component: Posts },
  { path: '/stats', component: Stats },
])
