import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// For all three back offices. Each is served by Nginx as static files at the root of its own subdomain of BACKEND_HOST,
// which also serves its API: same origin, so no CORS, and a localStorage that no other page can read.
export default defineConfig({ plugins: [vue()] })
