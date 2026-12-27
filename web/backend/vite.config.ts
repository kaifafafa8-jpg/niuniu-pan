import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// For all three back offices. Each is served by Nginx as static files at the root of its own subdomain of BACKEND_HOST,
// which also serves its API: same origin, so no CORS, and a localStorage that no other page can read.
export default defineConfig({
  plugins: [vue()],
  // The policy Nginx sends in production (README), with the hosts of the end-to-end tests filled in.
  preview: {
    headers: {
      'Content-Security-Policy':
        "default-src 'self'; connect-src 'self' https://upload.test https://static.test https://video.test; img-src 'self' blob:; " +
        "media-src 'self' blob: https://static.test; frame-src https://find.test; object-src 'none'; base-uri 'none'; frame-ancestors 'none'",
    },
  },
})
