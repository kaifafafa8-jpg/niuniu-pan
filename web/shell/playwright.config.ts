import { defineConfig } from '@playwright/test'

// End-to-end tests of the built app (run `npm run build` first) against an in-memory drive API, see
// e2e/shell.ts. Chromium only: it stands for Android; the iPhone's own player needs a real device (T9).
export default defineConfig({
  testDir: 'e2e',
  outputDir: 'node_modules/.e2e/results',
  globalSetup: './e2e/clip.ts',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  use: { baseURL: 'http://localhost:4173', viewport: { width: 390, height: 844 }, hasTouch: true },
  webServer: { command: 'npx vite preview --port 4173 --strictPort', url: 'http://localhost:4173' },
})
