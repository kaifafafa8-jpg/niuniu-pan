import { execFileSync } from 'node:child_process'
import { mkdirSync } from 'node:fs'

// 20 s of black, upright, with a silent sound track.
export const film = new URL('../node_modules/.e2e/film.mp4', import.meta.url).pathname

export default function () {
  mkdirSync(new URL('.', `file://${film}`), { recursive: true })
  execFileSync('ffmpeg', ['-loglevel', 'error', '-y', '-f', 'lavfi', '-i', 'color=s=36x64:r=10:d=20', '-f', 'lavfi', '-i', 'anullsrc',
    '-shortest', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-movflags', '+faststart', film])
}
