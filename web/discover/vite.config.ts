import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Served by Nginx as static files at the root of every find domain, next to the discover API, and
// shown in an iframe of the shell. Same floor as the shell: iOS 15 and Android system WebView 90.
export default defineConfig({
  plugins: [vue()],
  build: { target: ['safari15', 'ios15', 'chrome90'] },
  // The policy Nginx sends in production (README), with the hosts of the end-to-end tests filled in.
  preview: {
    headers: {
      'Content-Security-Policy':
        "default-src 'self'; connect-src 'self' https://static.test; img-src 'self' blob:; media-src https://static.test; " +
        "object-src 'none'; base-uri 'none'; frame-ancestors https://shell.test https://shell-b.test",
    },
  },
})
