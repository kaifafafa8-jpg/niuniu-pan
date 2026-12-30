import { start } from '../shared/start'
import App from './App.vue'
import Paid from './views/Paid.vue'
import Post from './views/Post.vue'
import Posts from './views/Posts.vue'
import Profile from './views/Profile.vue'

start('kol', ' KOL 后台', App, [
  { path: '/', component: Profile },
  { path: '/posts', component: Posts },
  { path: '/posts/:id', component: Post, props: true },
  { path: '/paid', component: Paid },
])
