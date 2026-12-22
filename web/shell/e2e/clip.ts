import { execFileSync } from 'node:child_process'
import { mkdirSync } from 'node:fs'

// 12 min of black at 1 frame a second, cut into 72 segments of 10 s: long enough for a 10 min jump.
export const clipDir = new URL('../node_modules/.e2e/clip/', import.meta.url).pathname
export const segmentCount = 72

export default function () {
  mkdirSync(clipDir, { recursive: true })
  execFileSync('ffmpeg', ['-loglevel', 'error', '-y', '-f', 'lavfi', '-i', 'color=s=64x36:r=1:d=720',
    '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-bf', '0', '-g', '10', '-keyint_min', '10', '-sc_threshold', '0',
    '-f', 'hls', '-hls_time', '10', '-hls_list_size', '0', '-hls_segment_filename', '%d.ts', 'index.m3u8'], { cwd: clipDir })
}
