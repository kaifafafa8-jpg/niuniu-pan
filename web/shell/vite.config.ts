import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Served by Nginx as static files at the root of https://<DRIVE_HOST>/, the host of the drive API.
// The floor is iOS 15 and Android system WebView 90: the WebView is not updated by the app store on many
// phones in China, and syntax newer than its engine leaves a white page. Syntax only, no polyfills.
export default defineConfig({
  plugins: [vue()],
  build: { target: ['safari15', 'ios15', 'chrome90'] },
  // The policy Nginx sends in production (README), with the hosts of the end-to-end tests filled in:
  // they run against this server, so what the policy would break in production breaks there first.
  preview: {
    headers: {
      'Content-Security-Policy':
        "default-src 'self'; connect-src 'self' https://cdn.test https://static.test; img-src 'self' blob:; " +
        "media-src 'self' blob: https://cdn.test; frame-src https://discover.test; object-src 'none'; base-uri 'none'; frame-ancestors 'none'",
    },
  },
})
