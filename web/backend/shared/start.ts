import { createApp, h, type Component } from 'vue'
import { createRouter, createWebHashHistory, type RouteRecordRaw } from 'vue-router'
import { pictures } from '../../picture'
import Ask from './Ask.vue'
import { enter, getToken, type Office } from './client'
import './fields'
import './office.css'
import SignIn from './SignIn.vue'

// Everything the three back offices do in the same way before their own pages begin.
export function start(office: Office, title: string, app: Component, pages: RouteRecordRaw[]) {
  enter(office)
  // Hash history: Nginx serves the built files as they are, with no fallback rule to keep in sync.
  const router = createRouter({ history: createWebHashHistory(), routes: [{ path: '/login', component: SignIn, props: { title } }, ...pages] })
  router.beforeEach(to => (to.path !== '/login' && !getToken() ? '/login' : true))
  createApp({ render: () => [h(app), h(Ask)] }).directive('picture', pictures('dialog')).use(router).mount('#app')
}
