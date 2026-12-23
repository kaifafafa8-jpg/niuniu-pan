import { defineConfig } from '@playwright/test'

// End-to-end tests of the built app inside a stand-in for the shell, against an in-memory discover API, see
// e2e/page.ts. Chromium only: it stands for Android.
export default defineConfig({
  testDir: 'e2e',
  outputDir: 'node_modules/.e2e/results',
  globalSetup: './e2e/film.ts',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  use: { baseURL: 'http://localhost:4174', viewport: { width: 390, height: 844 }, hasTouch: true, timezoneId: 'Asia/Shanghai' },
  // A build of its own: the address of the other page is baked in, and dist/ is what gets deployed.
  webServer: {
    command: 'npx vite build --outDir node_modules/.e2e/dist && npx vite preview --outDir node_modules/.e2e/dist --port 4174 --strictPort',
    env: { VITE_SHELL_ORIGIN: 'https://shell.test' },
    url: 'http://localhost:4174',
  },
})
