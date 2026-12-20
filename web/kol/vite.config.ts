import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Served by Nginx as static files at https://<domain2>/kol/: the KOL API only accepts its own origin.
export default defineConfig({ base: '/kol/', plugins: [vue()] })
