import { defineConfig } from '@playwright/test'

// End-to-end tests of the three built offices against an API in memory, see e2e/.
const office = (name: string, port: number) => ({ // a build of its own: dist/ is what gets deployed
  command: `npx vite build ${name} -c vite.config.ts --outDir ../node_modules/.e2e/${name} --emptyOutDir && npx vite preview ${name} -c vite.config.ts --outDir ../node_modules/.e2e/${name} --port ${port} --strictPort`,
  url: `http://localhost:${port}`,
})
export default defineConfig({
  outputDir: 'node_modules/.e2e/results',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  use: { viewport: { width: 1440, height: 900 } },
  projects: [
    { name: 'review', testDir: 'e2e', testMatch: 'held.spec.ts', use: { baseURL: 'http://localhost:4175' } },
    { name: 'kol', testDir: 'e2e', testMatch: 'kol.spec.ts', use: { baseURL: 'http://localhost:4176' } },
    { name: 'admin', testDir: 'e2e', testMatch: 'admin.spec.ts', use: { baseURL: 'http://localhost:4177' } },
  ],
  webServer: [office('review', 4175), office('kol', 4176), office('admin', 4177)],
})
