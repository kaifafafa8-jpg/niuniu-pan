// Builds the acceptance preview: the real app plus preview/mock.js and a demo clip, inlined into one
// HTML file that opens straight from disk. Needs ffmpeg with libx264 and the WenQuanYi font.
// Usage: node preview/build.mjs <output.html>
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { build } from 'vite'

const out = process.argv[2]
if (!out) throw new Error('usage: node preview/build.mjs <output.html>')
const root = new URL('..', import.meta.url).pathname
const tmp = mkdtempSync(join(tmpdir(), 'shell-preview-'))

// A 30 s clip that shows its own second counter, so the 10 s preview cut and the resume after 重试
// are visible. 2 s segments, like the real transcode.
const font = '/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc'
const text = (t, size, y) => `drawtext=fontfile=${font}:text='${t}':fontcolor=0xfaf9f5:fontsize=${size}:x=(w-text_w)/2:y=${y}`
const enc = ['-f', 'lavfi', '-i', 'color=c=0x3a3631:s=640x360:r=15:d=30',
  '-vf', [text('演示视频', 34, 'h/2-60'), text('第 %{eif\\:t\\:d\\:2} 秒', 64, 'h/2-8')].join(','),
  '-c:v', 'libx264', '-profile:v', 'main', '-pix_fmt', 'yuv420p', '-preset', 'veryslow', '-crf', '32',
  '-g', '30', '-keyint_min', '30', '-sc_threshold', '0']
const ff = args => execFileSync('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-y', ...args], { cwd: tmp })
ff([...enc, '-f', 'hls', '-hls_time', '2', '-hls_playlist_type', 'vod', '-hls_segment_filename', 'seg%d.ts', 'index.m3u8'])
ff([...enc, '-movflags', '+faststart', 'full.mp4'])
ff(['-i', 'full.mp4', '-t', '10', '-c', 'copy', '-movflags', '+faststart', 'preview.mp4'])
const b64 = f => readFileSync(join(tmp, f)).toString('base64')
const segs = readdirSync(tmp).filter(f => /^seg\d+\.ts$/.test(f)).sort((a, b) => parseInt(a.slice(3)) - parseInt(b.slice(3)))
const media = { segments: segs.map(b64), full: b64('full.mp4'), preview: b64('preview.mp4') }

// One chunk: the file has to work without loading anything else, hls.js included.
const dist = join(tmp, 'dist')
await build({
  root,
  logLevel: 'warn',
  build: { outDir: dist, rolldownOptions: { output: { codeSplitting: false } } },
})
const assets = join(dist, 'assets')
const read = ext => readFileSync(join(assets, readdirSync(assets).find(f => f.endsWith(ext))), 'utf8')
const esc = s => s.replace(/<\/script/gi, '<\\/script')
const html = readFileSync(join(dist, 'index.html'), 'utf8')
  .replace(/<script type="module"[^>]*><\/script>/, '')
  .replace(/<link rel="stylesheet"[^>]*>/, '')
  .replace('<title>牛牛网盘</title>', '<title>牛牛网盘 网盘 tab（验收预览）</title>')
  .replace('</head>', () =>
    `<style>${read('.css')}</style>\n` +
    `<script>window.__DEMO_MEDIA__ = ${JSON.stringify(media)}</script>\n` +
    `<script>${esc(readFileSync(join(root, 'preview/mock.js'), 'utf8'))}</script>\n` +
    `<script type="module">${esc(read('.js'))}</script>\n</head>`)
writeFileSync(out, html)
console.log(`${out}: ${(html.length / 1024).toFixed(0)} KB`)
