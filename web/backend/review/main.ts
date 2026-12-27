import { start } from '../shared/start'
import App from './App.vue'
import Desk from './views/Desk.vue'
import History from './views/History.vue'
import Live from './views/Live.vue'
import Record from './views/Record.vue'

start('review', '审核后台', App, [
  { path: '/', component: Desk },
  { path: '/live', component: Live },
  { path: '/history', component: History },
  { path: '/folders/:id', component: Record, props: true },
])
