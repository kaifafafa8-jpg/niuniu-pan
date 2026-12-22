import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Served by Nginx as static files at the root of https://<domain1>/, the host of the discover API, and
// shown in an iframe of the shell. Same floor as the shell: iOS 15 and Android system WebView 90.
export default defineConfig({
  plugins: [vue()],
  build: { target: ['safari15', 'ios15', 'chrome90'] },
})
