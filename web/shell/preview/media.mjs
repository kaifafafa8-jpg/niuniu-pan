// The pictures and films of the preview. None is in the repository: photos.json names them, and they are fetched
// from where they are published for reuse, once, into node_modules/.cache (empty it after changing how one is made).
//   photos.json: Open Images (photos from Flickr, CC BY 2.0): [set, id, author, page on Flickr]
//   films below: Tears of Steel and Sintel, (CC) Blender Foundation, CC BY 3.0
// Nobody can be recognised on the faces: a real person must not stand for a KOL who does not exist.
import { execFile } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync, renameSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { promisify } from 'node:util'

const run = promisify(execFile)
export const ff = args => run('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-y', ...args])
const cache = new URL('../node_modules/.cache/preview/', import.meta.url).pathname
export const photos = JSON.parse(readFileSync(new URL('photos.json', import.meta.url), 'utf8'))

// Avatar of a KOL: a photo, the centre of the square and its side, all three as parts of the photo.
export const faces = {
  show: ['theatre8', 0.5, 0.55, 0.9], fit: ['gym12', 0.36, 0.27, 0.7], excel: ['coffee4', 0.52, 0.55, 0.85], film: ['cine11', 0.5, 0.45, 1],
  sea: ['jelly8', 0.55, 0.45, 0.85], anime: ['shiba2', 0.55, 0.5, 0.9], demo: ['cow14', 0.68, 0.3, 0.65], travel: ['back19', 0.45, 0.5, 0.9],
  cook: ['noodle1', 0.55, 0.55, 0.9], cat: ['cat11', 0.5, 0.5, 1], photo: ['camera5', 0.5, 0.5, 1], vinyl: ['vinyl10', 0.5, 0.5, 1],
}
const film = 'https://storage.googleapis.com/shaka-demo-assets/'
const clips = {
  steel: { from: 88, video: `${film}tos/video_360p_400k.mp4`, audio: `${film}tos/audio_eng_2c_128k.mp4`, size: [640, 266] },
  sintel: { from: 337, video: `${film}sintel-mp4-only/v-0360p-0750k-libx264.mp4`, audio: `${film}sintel-mp4-only/a-eng-0128k-aac.mp4`, size: [640, 272] },
  piano: { of: ['piano19', 'liner10', 'piano1', 'liner0'], size: [640, 360] },
  gym: { of: ['yoga16', 'gym12', 'yoga15', 'gym0'], size: [360, 640] },
  road: { of: ['mountain5', 'desert14', 'back13', 'milky8'], size: [360, 640] },
}

// Makes a file once. Under another name first: a run that was stopped must not leave half of one.
async function once(name, make) {
  const to = join(cache, name)
  if (!existsSync(to)) {
    const part = join(cache, `part-${name}`)
    await make(part)
    renameSync(part, to)
  }
  return to
}
export const original = key => once(`${key}.jpg`, async to => {
  const [set, id] = photos[key]
  const res = await fetch(`https://open-images-dataset.s3.amazonaws.com/${set}/${id}.jpg`)
  if (!res.ok) throw new Error(`${key}: ${res.status}`)
  writeFileSync(to, Buffer.from(await res.arrayBuffer()))
})

const picture = async key => {
  const from = await original(key)
  return once(`${key}.webp`, to => ff(['-i', from, '-vf', "scale='if(gt(iw,ih),960,-2)':'if(gt(iw,ih),-2,960)'", '-quality', '62', to]))
}
const face = async name => {
  const [key, x, y, side] = faces[name]
  const from = await original(key)
  const s = `min(iw,ih)*${side}`
  return once(`face-${key}-${x}-${y}-${side}.webp`, to => ff(['-i', from, '-vf', `crop='${s}':'${s}':iw*${x}-ow/2:ih*${y}-oh/2,scale=216:216`, '-quality', '80', to]))
}

const encode = ['-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-crf', '30', '-c:a', 'aac', '-ac', '1', '-b:a', '48k', '-movflags', '+faststart']
async function clip(name) {
  const { from, video, audio, of, size: [w, h] } = clips[name]
  if (video) return once(`${name}.mp4`, to => ff(['-ss', `${from}`, '-i', video, '-ss', `${from}`, '-i', audio, '-t', '16', '-vf', `scale=${w}:${h}`, ...encode, to]))
  // Photos that slowly come closer, 4 s each, and a few soft notes, so there is a sound to switch on and off.
  const files = await Promise.all(of.map(original))
  const near = files.map((_, i) => `[${i}]scale=${w * 3}:${h * 3}:force_original_aspect_ratio=increase,crop=${w * 3}:${h * 3},zoompan=z='1+on*0.0012':x='(iw-iw/zoom)/2':y='(ih-ih/zoom)/2':d=108:s=${w}x${h}:fps=24[p${i}]`)
  const fade = files.slice(1).map((_, i) => `[${i ? `f${i}` : 'p0'}][p${i + 1}]xfade=duration=0.5:offset=${(i + 1) * 4 - 0.5 * (i + 1) + 0.5 * i}[f${i + 1}]`)
  const notes = [262, 330, 392, 523, 392, 330, 220, 262, 330, 440, 330, 262]
  const note = notes.reduceRight((rest, f, i) => `if(eq(mod(floor(t*2),12),${i}),${f},${rest})`, '0')
  return once(`${name}.mp4`, to => ff([...files.flatMap(f => ['-i', f]), '-f', 'lavfi', '-i', `aevalsrc='0.2*sin(2*PI*t*(${note}))*exp(-3*mod(t,0.5))*min(1,mod(t,0.5)*100)':s=22050:d=16`,
    '-filter_complex', [...near, ...fade].join(';'), '-map', `[f${files.length - 1}]`, '-map', `${files.length}:a`, '-t', '16', ...encode, to]))
}

const pool = async (list, make) => {
  const out = []
  let next = 0
  await Promise.all(Array.from({ length: 6 }, async () => {
    for (let i; (i = next++) < list.length;) out[i] = await make(list[i])
  }))
  return out
}
const b64 = file => readFileSync(file).toString('base64')
const size = async file => (await run('ffprobe', ['-v', 'error', '-show_entries', 'stream=width,height', '-of', 'csv=p=0', file])).stdout.trim().split(',').slice(0, 2).map(Number)

export async function media() {
  mkdirSync(cache, { recursive: true })
  const all = async (keys, make) => Object.fromEntries((await pool(keys, make)).map((v, i) => [keys[i], v]))
  return {
    photos: await all(Object.keys(photos), async key => {
      const file = await picture(key)
      return { size: await size(file), data: b64(file) }
    }),
    faces: await all(Object.keys(faces), async name => b64(await face(name))),
    clips: await all(Object.keys(clips), async name => {
      const file = await clip(name)
      const poster = await once(`${name}-poster.webp`, to => ff(['-ss', '1', '-i', file, '-frames:v', '1', '-quality', '62', to]))
      return { size: clips[name].size, data: b64(file), poster: b64(poster) }
    }),
  }
}
