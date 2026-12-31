import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Served by Nginx as static files at the root of every drive domain, next to the drive API.
// The floor is iOS 15 and Android system WebView 90: the WebView is not updated by the app store on many
// phones in China, and syntax newer than its engine leaves a white page. Syntax only, no polyfills: what these engines lack
// of the library, like Array.at, must not be called, so tsconfig.json has that of ES2021.
export default defineConfig({
  plugins: [vue()],
  build: { target: ['safari15', 'ios15', 'chrome90'] },
  // The policy Nginx sends in production (README), with the hosts of the end-to-end tests filled in:
  // they run against this server, so what the policy would break in production breaks there first.
  preview: {
    headers: {
      'Content-Security-Policy':
        "default-src 'self'; connect-src 'self' https:; img-src 'self' blob:; media-src 'self' blob: https:; " +
        "frame-src https://discover.test https://discover-b.test; object-src 'none'; base-uri 'none'; frame-ancestors 'none'",
    },
  },
})
