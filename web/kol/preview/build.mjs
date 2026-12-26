// Builds the demo: the real KOL app, preview/*.js and a set of photos inlined into one HTML file that runs
// from disk, with no server. Not part of the production build. Needs ffmpeg with libx264.
// Usage: node preview/build.mjs <out.html> <photos dir>
// The photos dir holds avatars/*.webp, photos/*.webp and credits.json (author and page of each photo).
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { build } from 'vite'
import plainPictures from '../../preview-picture.mjs'

const [out, photos] = process.argv.slice(2)
if (!photos) throw new Error('usage: node preview/build.mjs <out.html> <photos dir>')
const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const dist = mkdtempSync(join(tmpdir(), 'kol-preview-'))
await build({ root, plugins: [plainPictures], logLevel: 'warn', build: { outDir: dist, emptyOutDir: true } })
const asset = f => readFileSync(join(dist, 'assets', f), 'utf8')
const escape = js => js.replaceAll('</script', '<\\/script') // inline code must not close its own tag
const mock = readFileSync(join(root, 'preview', 'mock.js'), 'utf8')
const homepage = readFileSync(join(root, 'preview', 'homepage.js'), 'utf8')

const webp = f => `data:image/webp;base64,${readFileSync(join(photos, f)).toString('base64')}`
const CLIP = 'turtle7', AVATAR = 'sea'
const used = [...new Set([...mock.matchAll(/photo\('(\w+)'\)/g)].map(m => m[1]))]
const credits = JSON.parse(readFileSync(join(photos, 'credits.json'), 'utf8'))
// The video of a post: a slow zoom into one photo.
execFileSync('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-y', '-i', join(photos, 'photos', `${CLIP}.webp`),
  '-vf', "scale=2560:-2,zoompan=z='1+on/480':x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2':d=192:s=640x426:fps=24,format=yuv420p",
  '-c:v', 'libx264', '-crf', '28', '-movflags', '+faststart', join(dist, 'clip.mp4')])
const data = {
  __DEMO_PHOTOS__: Object.fromEntries(used.map(n => [n, webp(`photos/${n}.webp`)])),
  __DEMO_AVATAR__: webp(`avatars/${AVATAR}.webp`),
  __DEMO_CLIP__: readFileSync(join(dist, 'clip.mp4')).toString('base64'),
  __DEMO_CREDITS__: [...new Set([...used, CLIP, credits.avatars[AVATAR].photo])].map(n => credits.photos[n]),
}
const inline = escape(`Object.assign(window, ${JSON.stringify(data)});\n${mock}\n${homepage}`)
const html = readFileSync(join(dist, 'index.html'), 'utf8')
  .replace('<title>牛牛网盘 KOL 后台</title>', () => '<title>牛牛网盘 KOL 后台（演示）</title>')
  .replace(/<link rel="stylesheet"[^>]*href="\/assets\/([^"]+)"[^>]*>/, (_, f) => `<style>${asset(f)}</style>`)
  .replace(/<script type="module" crossorigin src="\/assets\/([^"]+)"><\/script>/,
    (_, f) => `<script>${inline}</script>\n<script type="module">${escape(asset(f))}</script>`)
if (html.includes('/assets/')) throw new Error('an asset was not inlined')
writeFileSync(out, html)
rmSync(dist, { recursive: true })
console.log(`wrote ${out} (${Math.round(html.length / 1024)} KB)`)
