import { defineConfig } from '@playwright/test'

// End-to-end tests of the built app against an in-memory drive API, see e2e/shell.ts. Chromium only: it
// stands for Android; the iPhone's own player needs a real device (T9).
export default defineConfig({
  testDir: 'e2e',
  outputDir: 'node_modules/.e2e/results',
  globalSetup: './e2e/clip.ts',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  use: { baseURL: 'http://localhost:4173', viewport: { width: 390, height: 844 }, hasTouch: true },
  // A build of its own: the address of the other page is baked in, and dist/ is what gets deployed.
  webServer: {
    command: 'npx vite build --outDir node_modules/.e2e/dist && npx vite preview --outDir node_modules/.e2e/dist --port 4173 --strictPort',
    env: { VITE_DISCOVER_URL: 'https://discover.test/' },
    url: 'http://localhost:4173',
  },
})
