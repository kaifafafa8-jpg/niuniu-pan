// Builds the acceptance preview: the real shell and the real 发现 page (web/discover), in-memory stand-ins
// for their APIs, photos and clips, inlined into one HTML file that opens straight from disk. Needs `npm ci` in
// both, ffmpeg with libx264 and libwebp, the WenQuanYi font, and the network at the first run (media.mjs).
// Usage: node preview/build.mjs <output.html>
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import encodeQR from 'qr'
import { build } from 'vite'
import plainPictures from '../../preview-picture.mjs'
import { media as pictures, photos } from './media.mjs'

const out = process.argv[2]
if (!out) throw new Error('usage: node preview/build.mjs <output.html>')
const root = new URL('..', import.meta.url).pathname
const tmp = mkdtempSync(join(tmpdir(), 'shell-preview-'))

// A 12 min clip that shows its own clock and ticks once a second, so the jumps, the resume after 重试 and
// the sound switch can all be checked. Long enough for one 10 min jump, 1 frame a second to stay small.
const font = '/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc'
const text = (t, size, y) => `drawtext=fontfile=${font}:text='${t}':fontcolor=0xfaf9f5:fontsize=${size}:x=(w-text_w)/2:y=${y}`
const clock = '%{eif\\:trunc(t/60)\\:d\\:2} 分 %{eif\\:mod(t\\,60)\\:d\\:2} 秒'
const enc = ['-f', 'lavfi', '-i', 'color=c=0x3a3631:s=480x270:r=1:d=720',
  '-f', 'lavfi', '-i', "aevalsrc='0.15*sin(2*PI*660*t)*lt(mod(t,1),0.06)':s=16000:d=720",
  '-vf', [text('演示视频', 24, 'h/2-52'), text(clock, 40, 'h/2-14')].join(','),
  '-c:v', 'libx264', '-profile:v', 'main', '-pix_fmt', 'yuv420p', '-preset', 'veryslow', '-crf', '34',
  '-g', '10', '-keyint_min', '10', '-sc_threshold', '0', '-bf', '0', '-c:a', 'aac', '-b:a', '12k']
const ff = args => execFileSync('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-y', ...args], { cwd: tmp })
ff([...enc, '-movflags', '+faststart', 'full.mp4'])
// Cut from the finished file: at 1 frame a second a direct HLS encode puts sound and picture 40 s apart.
ff(['-i', 'full.mp4', '-c', 'copy', '-f', 'hls', '-hls_time', '10', '-hls_playlist_type', 'vod', '-hls_segment_filename', 'seg%d.ts', 'index.m3u8'])
const b64 = f => readFileSync(join(tmp, f)).toString('base64')
const segs = readdirSync(tmp).filter(f => /^seg\d+\.ts$/.test(f)).sort((a, b) => parseInt(a.slice(3)) - parseInt(b.slice(3)))
const authors = [...new Set(Object.values(photos).map(p => p[2]))].join('、')
const other = 'W4TN8P2K5XRCJ9HD' // the recovery code of a second account, to switch to
const media = {
  other: { code: other, qr: encodeQR(other, 'data-url', { scale: 12, border: 4 }) },
  segments: segs.map(b64), full: b64('full.mp4'), ...(await pictures()),
  credits: `照片来自 Open Images 数据集（Flickr，CC BY 2.0），有裁切和缩小，作者：${authors}。短片取自 Tears of Steel 和 Sintel（(CC) Blender Foundation，CC BY 3.0）。`,
}

// Builds one app and returns its page as one HTML text, with these scripts ahead of the app.
const esc = s => s.replace(/<\/script/gi, '<\\/script')
const script = name => `<script>${esc(readFileSync(join(root, 'preview', name), 'utf8'))}</script>\n`
async function page(app, title, scripts) {
  const dist = join(tmp, title)
  await build({ root: app, plugins: [plainPictures], logLevel: 'warn', build: { outDir: dist, emptyOutDir: true } })
  const assets = join(dist, 'assets')
  const read = ext => readFileSync(join(assets, readdirSync(assets).find(f => f.endsWith(ext))), 'utf8')
  return readFileSync(join(dist, 'index.html'), 'utf8')
    .replace(/<script type="module"[^>]*><\/script>/, '')
    .replace(/<link rel="stylesheet"[^>]*>/, '')
    .replace(/<title>.*<\/title>/, `<title>${title}</title>`)
    .replace('</head>', () => `<style>${read('.css')}</style>\n${scripts}<script type="module">${esc(read('.js'))}</script>\n</head>`)
}

process.env.VITE_SHELL_ORIGIN = 'https://drive.demo'
process.env.VITE_DISCOVER_URL = 'https://discover.demo/'
const discover = await page(join(root, '../discover'), '发现', script('discover.js'))
// As data inside a script: no "<" may stand in it, or the page around it would end there.
const data = value => JSON.stringify(value).replaceAll('<', '\\u003c')
const html = await page(root, '牛牛网盘 我的 tab 和会员购买（验收预览）',
  `<script>window.__DEMO_MEDIA__ = ${data(media)}\nwindow.__DEMO_DISCOVER__ = ${data(discover)}</script>\n` + script('posts.js') + script('mock.js'))
writeFileSync(out, html)
console.log(`${out}: ${(html.length / 1024).toFixed(0)} KB`)
