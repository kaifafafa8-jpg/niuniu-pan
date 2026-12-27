import { defineConfig } from '@playwright/test'

// End-to-end test of the built review office against an in-memory API, see e2e/held.spec.ts.
export default defineConfig({
  testDir: 'e2e',
  outputDir: 'node_modules/.e2e/results',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  use: { baseURL: 'http://localhost:4175', viewport: { width: 1440, height: 900 } },
  // A build of its own: dist/ is what gets deployed.
  webServer: {
    command: 'npx vite build review -c vite.config.ts --outDir ../node_modules/.e2e/dist --emptyOutDir && npx vite preview review -c vite.config.ts --outDir ../node_modules/.e2e/dist --port 4175 --strictPort',
    url: 'http://localhost:4175',
  },
})
