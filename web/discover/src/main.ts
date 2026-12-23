import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import { send } from './shell'

createApp(App).use(router).mount('#app')
send({ type: 'ready' })
