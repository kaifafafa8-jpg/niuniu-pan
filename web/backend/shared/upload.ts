import * as tus from 'tus-js-client'
import { reactive } from 'vue'
import type { Upload } from './client'

// Uploads run in the background of the single-page app, so switching pages does not stop them.
// Keyed by target: "video:<post>:<video>", "post:<version>:<slot>", "avatar", "cover:<video>", "front:<post>".
export const uploads = reactive(new Map<string, { percent: number; error: string | null }>())
// The running upload of each key and how to settle its send() promise, so a cancelled send still returns.
const running = new Map<string, { u: tus.Upload; settle: (ok: boolean) => void }>()
// Upload tokens stay valid for 24h, so within this page load a failed upload (a network blip, a worker
// restart) can be sent again with the same token, even if it never got a tus URL to resume.
const tokens = new Map<string, Upload>()

// active counts uploads still running. Pages reload their list when it changes: an upload that ended,
// well or badly, has changed its target's status on the worker.
export const active = () => [...uploads.values()].filter(p => p.error === null).length

window.addEventListener('beforeunload', e => {
  if (active()) e.preventDefault()
})

// Resume records hold the upload token, which is useless after 24h; drop them so localStorage stays small.
for (const k of Object.keys(localStorage)) {
  if (!k.startsWith('tus::niuniu-kol:')) continue
  let created = NaN
  try {
    created = Date.parse(JSON.parse(localStorage.getItem(k) ?? '').creationTime)
  } catch {} // unreadable: dropped like an old one
  if (!(Date.now() - created < 24 * 3600 * 1000)) localStorage.removeItem(k)
}

// cancel stops and forgets the upload of a key, or of every key under a prefix ending in ":" (so that
// "post:7:" cannot match post 70), because its target was deleted.
// Without it the browser would keep sending a deleted video's gigabytes.
export function cancel(target: string) {
  for (const key of [...uploads.keys()]) {
    if (key !== target && !(target.endsWith(':') && key.startsWith(target))) continue
    const r = running.get(key)
    running.delete(key)
    tokens.delete(key)
    r?.u.abort() // the worker has termination disabled; its leftover is swept after 24h
    r?.settle(false)
    uploads.delete(key)
  }
}

function uploadErrorText(err: Error): string {
  const status = (err as tus.DetailedError).originalResponse?.getStatus() ?? 0
  if (status === 413) return '文件超过大小上限'
  if (status === 415) return '文件格式不支持'
  if (status === 422) return '文件处理失败'
  if (status === 403) return '上传凭证已过期'
  if (status === 404 || status === 409) return '上传已失效'
  return '上传中断'
}

// send uploads one file with tus. Folder videos (resume = true) keep their tus URL in localStorage,
// so after the page is closed the KOL can pick the same file again and continue from what the worker
// already has; the worker re-checks the token stored at creation on every resume. Post media, avatars and
// covers are small and are not resumed across page loads.
export function send(key: string, file: File, up: Upload | null, resume = false): Promise<boolean> {
  up ??= tokens.get(key) ?? null
  cancel(key)
  if (up) tokens.set(key, up)
  const p = reactive({ percent: 0, error: null as string | null })
  uploads.set(key, p)
  return new Promise(resolve => {
    const fail = (msg: string) => {
      running.delete(key)
      p.error = msg
      resolve(false)
    }
    const u = new tus.Upload(file, {
      endpoint: up?.url,
      metadata: up ? { token: up.token } : {},
      retryDelays: [0, 1000, 3000, 5000, 10000],
      storeFingerprintForResuming: resume,
      removeFingerprintOnSuccess: true,
      fingerprint: async f => `niuniu-kol:${key}:${f instanceof File ? `${f.name}:${f.size}:${f.lastModified}` : ''}`,
      onProgress: (sent, total) => {
        p.percent = Math.floor((sent / total) * 100)
      },
      onSuccess: () => {
        running.delete(key)
        tokens.delete(key)
        uploads.delete(key)
        resolve(true)
      },
      onError: err => fail(uploadErrorText(err)),
    })
    running.set(key, { u, settle: resolve })
    u.findPreviousUploads()
      .then(prev => {
        if (running.get(key)?.u !== u) return // cancelled meanwhile
        if (prev.length) u.resumeFromPreviousUpload(prev[0])
        else if (!up) return fail('找不到之前的上传记录，请确认选的是同一个文件')
        u.start()
      })
      .catch(() => fail('上传中断'))
  })
}
