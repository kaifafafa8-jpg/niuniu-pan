import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Served by Nginx as static files at the root of https://<domain2>/, the host of the drive API.
// The floor is iOS 15 and Android system WebView 90: the WebView is not updated by the app store on many
// phones in China, and syntax newer than its engine leaves a white page. Syntax only, no polyfills.
export default defineConfig({
  plugins: [vue()],
  build: { target: ['safari15', 'ios15', 'chrome90'] },
})
