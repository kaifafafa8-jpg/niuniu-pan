import { defineConfig } from '@playwright/test'

// End-to-end tests of the built app (run `npm run build` first) inside a stand-in for the shell, against an
// in-memory discover API, see e2e/page.ts. Chromium only: it stands for Android.
export default defineConfig({
  testDir: 'e2e',
  outputDir: 'node_modules/.e2e/results',
  globalSetup: './e2e/film.ts',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  use: { baseURL: 'http://localhost:4174', viewport: { width: 390, height: 844 }, hasTouch: true, timezoneId: 'Asia/Shanghai' },
  webServer: { command: 'npx vite preview --port 4174 --strictPort', url: 'http://localhost:4174' },
})
