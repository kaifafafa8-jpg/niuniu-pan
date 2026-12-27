import { start } from '../shared/start'
import App from './App.vue'
import Domains from './views/Domains.vue'
import Kol from './views/Kol.vue'
import Kols from './views/Kols.vue'
import KolStats from './views/KolStats.vue'
import Log from './views/Log.vue'
import Reviewers from './views/Reviewers.vue'
import Stats from './views/Stats.vue'

start('admin', '管理后台', App, [
  { path: '/', component: Kols },
  { path: '/kols/:id', component: Kol, props: true },
  { path: '/stats', component: Stats },
  { path: '/stats/:id', component: KolStats, props: true },
  { path: '/reviewers', component: Reviewers },
  { path: '/domains', component: Domains },
  { path: '/log', component: Log },
])
