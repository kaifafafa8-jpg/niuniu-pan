import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Served by Nginx as static files at the root of https://kol.<domain2>/, the host that also serves the
// KOL API: same origin, so no CORS, and a localStorage the user shell on <domain2> cannot read.
export default defineConfig({ plugins: [vue()] })
