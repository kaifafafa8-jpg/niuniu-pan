import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Served by Nginx as static files at the root of https://kol.<BACKEND_HOST>/, the host that also serves the
// KOL API: same origin, so no CORS, and a localStorage the pages for users cannot read.
export default defineConfig({ plugins: [vue()] })
