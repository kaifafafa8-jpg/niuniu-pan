import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import { send } from './shell'
import { pictures } from '../../picture'

createApp(App).directive('picture', pictures('.posts')).use(router).mount('#app')
send({ type: 'ready' })
