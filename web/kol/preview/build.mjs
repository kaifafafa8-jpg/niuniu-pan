// Builds the demo: the real KOL app and preview/mock.js inlined into one HTML file that runs from disk,
// with no server. Usage: node preview/build.mjs <out.html>. Not part of the production build.
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { build } from 'vite'

const out = process.argv[2]
if (!out) throw new Error('usage: node preview/build.mjs <out.html>')
const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const dist = mkdtempSync(join(tmpdir(), 'kol-preview-'))
await build({ root, logLevel: 'warn', build: { outDir: dist, emptyOutDir: true } })
const asset = f => readFileSync(join(dist, 'assets', f), 'utf8')
const escape = js => js.replaceAll('</script', '<\\/script') // inline code must not close its own tag
const mock = readFileSync(join(root, 'preview', 'mock.js'), 'utf8')
let html = readFileSync(join(dist, 'index.html'), 'utf8')
html = html
  .replace('<title>牛牛网盘 KOL 后台</title>', () => '<title>牛牛网盘 KOL 后台（演示）</title>')
  .replace(/<link rel="stylesheet"[^>]*href="\/assets\/([^"]+)"[^>]*>/, (_, f) => `<style>${asset(f)}</style>`)
  .replace(/<script type="module" crossorigin src="\/assets\/([^"]+)"><\/script>/,
    (_, f) => `<script>${escape(mock)}</script>\n<script type="module">${escape(asset(f))}</script>`)
if (html.includes('/assets/')) throw new Error('an asset was not inlined')
writeFileSync(out, html)
rmSync(dist, { recursive: true })
console.log(`wrote ${out} (${Math.round(html.length / 1024)} KB)`)
