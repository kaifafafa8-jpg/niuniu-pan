import { defineConfig } from '@playwright/test'

// End-to-end tests of the built app against an in-memory drive API, see e2e/shell.ts. Chromium only: it
// stands for Android; the iPhone's own player needs a real device (T9).
export default defineConfig({
  testDir: 'e2e',
  outputDir: 'node_modules/.e2e/results',
  globalSetup: './e2e/clip.ts',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  use: { baseURL: 'http://localhost:4173', viewport: { width: 390, height: 844 }, hasTouch: true, serviceWorkers: 'block' },
  // A build of its own: dist/ is what gets deployed.
  webServer: {
    command: 'npx vite build --outDir node_modules/.e2e/dist && npx vite preview --outDir node_modules/.e2e/dist --port 4173 --strictPort',
    url: 'http://localhost:4173',
  },
})
