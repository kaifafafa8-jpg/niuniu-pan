// Builds the demo: the real shell with the real 发现 page in it, the three real back offices, one server in memory behind
// them all (world.js), photos and films, inlined into one HTML file that runs from disk. Needs `npm ci` here, in web/shell and in web/discover, ffmpeg
// with libx264 and libwebp, the WenQuanYi font, and the network at the first run (web/shell/preview/media.mjs).
// Usage: node preview/build.mjs <out.html> [<phone.html>]. The second one is the user's app alone, to be opened on a phone.
import { mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { build } from 'vite'
import plainPictures from '../../preview-picture.mjs'
import { media, photos } from '../../shell/preview/media.mjs'
import { film, films, still } from './films.mjs'

const [out, alone] = process.argv.slice(2)
if (!out) throw new Error('usage: node preview/build.mjs <out.html> [<phone.html>]')
const here = new URL('.', import.meta.url).pathname
const tmp = mkdtempSync(join(tmpdir(), 'backend-preview-'))
const text = file => readFileSync(join(here, file), 'utf8')
const esc = js => js.replace(/<\/script/gi, '<\\/script') // inline code must not close its own tag
const script = js => `<script>${esc(js)}</script>\n`

// The films of the demo are plain mp4 files in the page around it, by the id of the video. hls.js would ask a server for a
// playlist.
const plainFilms = {
  name: 'preview-hls', enforce: 'pre',
  resolveId: id => (id === 'hls.js/light' ? '\0hls' : null),
  load: id => (id === '\0hls' ? `export default class {
    static Events = {}
    on() {}
    loadSource(url) { this.url = window.__WORLD__.film(url.match(/(\\d+)\\.m3u8/)[1]) }
    attachMedia(video) { this.video = video, video.src = this.url }
    destroy() { this.video?.removeAttribute('src'), this.video?.load() }
  }` : null),
}
// The phone of the demo has a user, so that 【关注】 can be compared with 【推荐】. At the real desk nobody is logged in there, as
// here in the KOL's own back office.
const loggedIn = { name: 'preview-user', transform: (code, id) => (id.endsWith('discover/src/shell.ts') ? `${code}\nsetTimeout(() => window.__DEMO_USER__ && (token.value = 'demo'))` : null) }

// Builds one app and returns its page as one HTML text, with this script ahead of the app.
async function page(root, configFile, name, before) {
  const dist = join(tmp, name)
  // ancestorOrigins: phone.js says so where the shell is around the 发现 page; in a back office there is none.
  await build({ root, configFile, plugins: [plainPictures, plainFilms, loggedIn], define: { 'location.ancestorOrigins': 'window.__DEMO_SHELL__' }, logLevel: 'warn', build: { outDir: dist, emptyOutDir: true, rollupOptions: { output: { codeSplitting: false } } } })
  const assets = join(dist, 'assets')
  const read = ext => readFileSync(join(assets, readdirSync(assets).find(f => f.endsWith(ext))), 'utf8')
  return readFileSync(join(dist, 'index.html'), 'utf8')
    .replace(/<script type="module"[^>]*><\/script>/, '')
    .replace(/<link rel="stylesheet"[^>]*>/, '')
    .replace('</head>', () => `<style>${read('.css')}</style>\n${script(before)}<script type="module">${esc(read('.js'))}</script>\n</head>`)
}

const discover = join(here, '../../discover')
const find = await page(discover, join(discover, 'vite.config.ts'), 'find', text('find.js'))
const offices = {}
for (const office of ['review', 'admin', 'kol'])
  offices[office] = await page(join(here, '..', office), join(here, '../vite.config.ts'), office, `const OFFICE = '${office}';\n${text('office.js')}`)

const shell = join(here, '../../shell')
const drive = await page(shell, join(shell, 'vite.config.ts'), 'shell', text('phone.js'))

const pictures = await media()
const b64 = file => readFileSync(file).toString('base64')
const reels = {}
for (const name of Object.keys(films)) reels[name] = [films[name][0], b64(await film(name)), b64(await still(name))]
const authors = [...new Set(Object.values(photos).map(p => p[2]))].join('、')
// As data inside a script: no "<" may stand in it, or the page around it would end there.
const data = value => JSON.stringify(value).replaceAll('<', '\\u003c')
const whole = (around, more, ...scripts) => text(around).replace('</body>', () => `<!-- 照片来自 Open Images 数据集（Flickr，CC BY 2.0），有裁切和缩小，作者：${authors}。短片取自 Tears of Steel 和 Sintel（(CC) Blender Foundation，CC BY 3.0）。 -->
<script>window.__DEMO_MEDIA__ = ${data(pictures)}
window.__DEMO_FILMS__ = ${data(reels)}
window.__DEMO_FIND__ = ${data(find)}
window.__DEMO_SHELL_PAGE__ = ${data(drive)}
${more}</script>
${['../../shell/preview/posts.js', 'samples.js', 'world.js', 'history.js', 'user.js', ...scripts].map(file => script(text(file))).join('')}</body>`)
function write(file, html) {
  writeFileSync(file, html)
  console.log(`${file}: ${(html.length / 1024 / 1024).toFixed(1)} MB`)
}
write(out, whole('stage.html', `window.__DEMO_OFFICES__ = ${data(offices)}`, 'stage.js'))
if (alone) write(alone, whole('alone.html', '', 'alone.js'))
rmSync(tmp, { recursive: true })
