// The films in the folders of the preview, one for each KOL: ten photos of theirs in turn under a clock, so that every
// jump of a tenth shows another one. One frame a second and no sound: 45 minutes are a few hundred KB. Made once, into
// node_modules/.cache (empty it after a change here).
import { existsSync, mkdirSync, renameSync } from 'node:fs'
import { join } from 'node:path'
import { ff, original } from '../../shell/preview/media.mjs'

// KOL of posts.js: how long the film is (sec of the folders of that KOL), and photos.
export const films = {
  show: [2610, 'lantern18 temple18 shrine13 temple9 lantern0 temple1 lantern18 temple18 shrine13 temple9'],
  film: [1985, 'theatre3 piano19 liner10 cine12 theatre12 piano1 cine11 liner0 theatre8 piano11'],
  cat: [410, 'cat2 cat14 cat10 cat12 cat18 cat4 cat9 cat5 cat16 cat11'],
  excel: [960, 'laptop7 coffee11 coffee4 laptop7 coffee11 coffee4 laptop7 coffee11 coffee4 laptop7'],
  travel: [1320, 'back13 desert17 snow9 train2 mountain7 shrine3 desert14 milky8 back19 mountain5'],
  cook: [540, 'noodle4 dimsum10 barbecue7 noodle13 dimsum13 noodle9 noodle1 dimsum7 noodle4 barbecue7'],
  fit: [640, 'yoga15 gym12 yoga0 gym11 yoga16 gym0 yoga15 gym12 yoga0 gym11'],
  sea: [1740, 'jelly13 turtle17 reef13 turtle11 jelly5 turtle7 jelly16 reef10 jelly8 turtle17'],
  anime: [880, 'shrine0 sakura4 snow10 temple3 temple14 shiba2 shrine0 sakura4 snow10 temple3'],
  photo: [1100, 'camera15 camera8 skyline7 camera1 train14 camera5 train7 skyline15 camera15 camera8'],
  vinyl: [1500, 'vinyl15 vinyl6 vinyl18 piano11 vinyl10 vinyl15 vinyl6 vinyl18 piano11 vinyl10'],
  long: [3010, 'desert5 sunrise15 mountain5 skyline15 milky7 snow4 desert16 milky8 desert14 snow9'],
}

const cache = new URL('../node_modules/.cache/preview/', import.meta.url).pathname
const font = '/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc'
// It moves every ten seconds: every second would double the size.
const clock = "%{eif\\:trunc(t/60)\\:d\\:2} 分 %{eif\\:trunc(mod(t\\,60)/10)*10\\:d\\:2} 秒"

// What a worker takes out of the middle of it when the KOL gave no cover: as sharp there as his own would be.
export async function still(name) {
  const middle = films[name][0] / 2, photo = films[name][1].split(' ')[5]
  mkdirSync(cache, { recursive: true })
  const to = join(cache, `still-${name}-${films[name][0]}.webp`)
  if (existsSync(to)) return to
  const at = [middle / 60, middle % 60].map(n => String(Math.trunc(n)).padStart(2, '0'))
  await ff(['-i', await original(photo), '-vf', `scale=960:540:force_original_aspect_ratio=increase,crop=960:540,drawtext=fontfile=${font}:text='${at[0]} 分 ${at[1]} 秒':fontcolor=white:fontsize=36:box=1:boxcolor=black@0.45:boxborderw=12:x=24:y=24`,
    '-frames:v', '1', '-quality', '62', to])
  return to
}

export async function film(name) {
  const seconds = films[name][0], photos = films[name][1].split(' ')
  mkdirSync(cache, { recursive: true })
  const to = join(cache, `film-${name}-${seconds}.mp4`)
  if (existsSync(to)) return to
  const files = await Promise.all(photos.map(original))
  const each = files.map((_, i) => `[${i}]scale=480:270:force_original_aspect_ratio=increase,crop=480:270,setsar=1,format=yuv420p[p${i}]`)
  const graph = [...each, `${files.map((_, i) => `[p${i}]`).join('')}concat=n=10[all]`,
    `[all]drawtext=fontfile=${font}:text='${clock}':fontcolor=white:fontsize=18:box=1:boxcolor=black@0.45:boxborderw=6:x=12:y=12[out]`]
  const part = `${to}.part.mp4` // a run that was stopped must not leave half of one
  await ff([...files.flatMap(f => ['-loop', '1', '-framerate', '1', '-t', `${seconds / 10}`, '-i', f]), '-filter_complex', graph.join(';'), '-map', '[out]',
    '-r', '1', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-crf', '35', '-g', `${seconds / 10}`, '-bf', '0', '-movflags', '+faststart', part])
  renameSync(part, to)
  return to
}
