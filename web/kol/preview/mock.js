// Preview only, never in the production build: an in-memory stand-in for the KOL API and the tus entry,
// so the real app runs from one HTML file (node preview/build.mjs <out.html>). It models the rules a demo
// can show: the v1.5 cover rules (formats, thin images, 960x540 crop), the video order (stale order 409,
// new videos last), paging, upload size limits and the main validation. It is not a test double: other
// checks are simplified, and its records carry a few bookkeeping fields the real API does not send.
(function () {
  const now = Date.now()
  const iso = ms => new Date(ms).toISOString().replace(/\.\d+Z$/, 'Z')
  const svg = (w, h, a, b) => 'data:image/svg+xml,' + encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}"><rect width="${w}" height="${h}" fill="${a}"/><circle cx="${w * 0.66}" cy="${h * 0.4}" r="${h * 0.28}" fill="${b}"/></svg>`)
  const palette = [['#2d3a4a', '#c9a96e'], ['#5a2d2d', '#e0b48a'], ['#24423a', '#9fcfb8'], ['#3b2d4f', '#c3a6e0'], ['#4a3a22', '#f0d28a']]
  const cover = i => svg(16, 9, ...palette[i % palette.length])
  let id = 200
  const ep = n => ['一', '二', '三', '四', '五', '六', '七', '八', '九', '十'][n - 1] ?? String(n)
  const tang = Array.from({ length: 24 }, (_, i) => ({
    id: String(101 + i), position: i + 1,
    title: i === 0 ? '唐朝诡事录 第1集 长安红茶（上）导演剪辑版 4K HDR 杜比视界.mp4' : `唐朝诡事录 第${i + 1}集.mp4`,
    duration_sec: 2600 + ((i * 97) % 300), status: 3, size_bytes: 1.1e9 + i * 3.7e7,
    cover_url: i < 10 ? cover(i) : null, created_at: iso(now - (30 - i) * 3600e3),
  }))
  tang[22] = { ...tang[22], status: 2, duration_sec: null } // transcoding
  tang[23] = { ...tang[23], status: 1, duration_sec: null } // upload not finished
  const db = {
    me: { id: '7', account: 'chenxi', name: '晨曦的放映室', bio: '每周更新两部纪录片解说，偏爱自然与城市题材。', avatar_url: svg(4, 4, '#d8cfc0', '#8a7a64'), fans_base: 1200, fans: 1386 },
    folders: [
      { id: '14', name: '唐朝诡事录', post_id: '32', created_at: iso(now - 864e5) },
      { id: '13', name: '城市夜景合集', post_id: null, created_at: iso(now - 2 * 864e5) },
      { id: '12', name: '深海纪录片解说', post_id: '31', created_at: iso(now - 9 * 864e5) },
      { id: '11', name: '高原徒步全记录', post_id: '30', created_at: iso(now - 20 * 864e5) },
    ],
    videos: {
      '14': tang,
      '13': [],
      '12': [
        { id: '51', position: 0, title: '第一集 光照不到的地方.mp4', duration_sec: 1834, status: 3, size_bytes: 1.21e9, cover_url: cover(2), created_at: iso(now - 9 * 864e5) },
        { id: '52', position: 0, title: '第二集 发光的鱼.mp4', duration_sec: 1712, status: 3, size_bytes: 1.08e9, cover_url: null, created_at: iso(now - 8 * 864e5) },
        { id: '53', position: 0, title: '第三集 鲸落.mov', duration_sec: null, status: 2, size_bytes: 2.4e9, cover_url: null, created_at: iso(now - 3600e3) },
        { id: '54', position: 0, title: '花絮.mkv', duration_sec: null, status: 4, size_bytes: 3.1e8, cover_url: null, created_at: iso(now - 7200e3) },
      ],
      '11': [{ id: '41', position: 0, title: '徒步 Day1.mp4', duration_sec: 2410, status: 3, size_bytes: 1.9e9, cover_url: cover(4), created_at: iso(now - 20 * 864e5) }],
    },
    posts: [
      { id: '32', text: '唐朝诡事录全 24 集整理好了，按播出顺序排列。', media_type: 0, image_urls: [], video_url: null, folder: { id: '14', name: '唐朝诡事录' }, published_at: iso(now - 864e5), status: 5 },
      { id: '31', text: '深海系列更新到第三集了，这一集讲鲸落，一头鲸的死亡能养活一个生态系统几十年。', media_type: 1, image_urls: [svg(4, 4, '#2d4a5a', '#9fc3cf')], video_url: null, folder: { id: '12', name: '深海纪录片解说' }, published_at: iso(now - 9 * 864e5), status: 5 },
      { id: '30', text: '海拔 4700 米的垭口，风大到站不住。全程 6 天的记录都放在文件夹里了。', media_type: 1, image_urls: [svg(4, 4, '#c9b99a', '#6f7f5a')], video_url: null, folder: { id: '11', name: '高原徒步全记录' }, published_at: iso(now - 20 * 864e5), status: 6 },
    ],
  }
  // The folder's videos in the KOL's order: position, then id (videos from before v1.5 are all 0).
  const ordered = fid => [...db.videos[fid]].sort((a, b) => a.position - b.position || a.id - b.id)
  const findVideo = vid => {
    for (const list of Object.values(db.videos)) {
      const i = list.findIndex(v => v.id === vid)
      if (i >= 0) return { list, i, v: list[i] }
    }
    return null
  }
  const MB = 1024 ** 2
  const uploadTargets = {} // upload token -> {kind, target, max}
  const files = {} // tus id -> {length, offset, token}
  const json = (status, body) => Promise.resolve(new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
  const err = (status, code, field) => json(status, { error: { code, message: code, field } })
  // Pages of limit items; the cursor is opaque to the app, here simply the offset.
  const page = (items, query) => {
    const limit = Math.min(100, +(query.get('limit') || 20))
    const from = +(query.get('cursor') || 0)
    const next = from + limit < items.length ? String(from + limit) : null
    return { items: items.slice(from, from + limit), next_cursor: next }
  }
  const upload = (kind, target, max) => {
    const t = 'mock-' + ++id
    uploadTargets[t] = { kind, target, max }
    return { url: 'https://upload.mock/files/', token: t, max_bytes: max, expires_at: iso(now + 864e5) }
  }
  const realFetch = window.fetch.bind(window)
  window.fetch = async (input, init = {}) => {
    const url = typeof input === 'string' ? input : input.url
    if (!url.startsWith('/api/v1/kol')) return realFetch(input, init)
    await new Promise(r => setTimeout(r, 150))
    const [rawPath, qs] = url.replace('/api/v1/kol', '').split('?')
    const path = rawPath, query = new URLSearchParams(qs || '')
    const m = init.method || 'GET'
    const body = init.body ? JSON.parse(init.body) : {}
    const trim = s => (s ?? '').trim()
    let x
    if (path === '/login') return body.password === 'wrong' ? err(401, 'KOL_LOGIN_FAILED') : json(200, { token: 'mock' })
    if (path === '/me' && m === 'GET') return json(200, db.me)
    if (path === '/me' && m === 'PATCH') {
      if (body.name !== undefined && !trim(body.name)) return err(400, 'INVALID_ARGUMENT', 'name')
      Object.assign(db.me, { name: trim(body.name ?? db.me.name), bio: trim(body.bio ?? db.me.bio) })
      return json(200, db.me)
    }
    if (path === '/me/avatar-upload') return json(200, { upload: upload('avatar', null, 2 * MB) })
    if (path === '/folders' && m === 'GET') return json(200, page(db.folders, query))
    if (path === '/folders' && m === 'POST') {
      if (!trim(body.name)) return err(400, 'INVALID_ARGUMENT', 'name')
      const f = { id: String(++id), name: trim(body.name), post_id: null, created_at: iso(Date.now()) }
      db.folders.unshift(f)
      db.videos[f.id] = []
      return json(201, { id: f.id, name: f.name })
    }
    if ((x = path.match(/^\/folders\/(\d+)$/))) {
      const f = db.folders.find(f => f.id === x[1])
      if (!f) return err(404, 'NOT_FOUND')
      if (m === 'PATCH') {
        if (!trim(body.name)) return err(400, 'INVALID_ARGUMENT', 'name')
        f.name = trim(body.name)
        db.posts.forEach(p => p.folder.id === f.id && (p.folder.name = f.name))
        return json(200, { id: f.id, name: f.name })
      }
      if (f.post_id) return err(409, 'FOLDER_HAS_POST')
      db.folders = db.folders.filter(g => g !== f)
      delete db.videos[f.id]
      return json(204)
    }
    if ((x = path.match(/^\/folders\/(\d+)\/videos$/))) {
      const list = db.videos[x[1]]
      if (!list) return err(404, 'NOT_FOUND')
      if (m === 'GET') return json(200, page(ordered(x[1]), query))
      if (!trim(body.title)) return err(400, 'INVALID_ARGUMENT', 'title')
      if (!(body.size_bytes > 0 && body.size_bytes <= 4 * 1024 ** 3)) return err(400, 'INVALID_ARGUMENT', 'size_bytes')
      const position = Math.max(0, ...list.map(v => v.position)) + 1 // new videos go last
      const v = { id: String(++id), position, title: trim(body.title), duration_sec: null, status: 1, size_bytes: body.size_bytes, cover_url: null, created_at: iso(Date.now()) }
      list.push(v)
      return json(201, { video: v, upload: upload('video', v, body.size_bytes) })
    }
    if ((x = path.match(/^\/folders\/(\d+)\/video-order$/)) && m === 'PUT') {
      const list = db.videos[x[1]]
      if (!list) return err(404, 'NOT_FOUND')
      const ids = body.video_ids
      if (!Array.isArray(ids) || ids.some(s => typeof s !== 'string' || !/^\d+$/.test(s))) return err(400, 'INVALID_ARGUMENT', 'video_ids')
      const current = new Set(list.map(v => v.id))
      if (ids.length !== current.size || new Set(ids).size !== ids.length || ids.some(s => !current.has(s))) return err(409, 'INVALID_STATE')
      ids.forEach((s, i) => (list.find(v => v.id === s).position = i + 1))
      return json(204)
    }
    if ((x = path.match(/^\/videos\/(\d+)\/cover-upload$/)) && m === 'POST') {
      const found = findVideo(x[1])
      if (!found) return err(404, 'NOT_FOUND')
      return json(200, { upload: upload('cover', found.v, 20 * MB) })
    }
    if ((x = path.match(/^\/videos\/(\d+)$/))) {
      const found = findVideo(x[1])
      if (!found) return err(404, 'NOT_FOUND')
      if (m === 'PATCH') {
        if (!trim(body.title)) return err(400, 'INVALID_ARGUMENT', 'title')
        found.v.title = trim(body.title)
        return json(200, found.v)
      }
      found.list.splice(found.i, 1)
      return json(204)
    }
    if (path === '/posts' && m === 'GET') return json(200, page(db.posts, query))
    if (path === '/posts' && m === 'POST') {
      const f = db.folders.find(f => f.id === body.folder_id)
      if (!f) return err(404, 'NOT_FOUND')
      if (f.post_id) return err(409, 'FOLDER_HAS_POST')
      const p = { id: String(++id), text: trim(body.text), media_type: body.media_type, image_urls: [], video_url: null, folder: { id: f.id, name: f.name }, published_at: null, status: body.media_count ? 1 : 5, slots: body.media_count, got: 0 }
      if (!body.media_count) p.published_at = iso(Date.now())
      f.post_id = p.id
      db.posts.unshift(p)
      const max = body.media_type === 2 ? 50 * MB : 20 * MB
      return json(201, { post: p, uploads: Array.from({ length: body.media_count }, (_, n) => upload('post', { p, n }, max)) })
    }
    if ((x = path.match(/^\/posts\/(\d+)\/hidden$/))) {
      const p = db.posts.find(p => p.id === x[1])
      if (!p) return err(404, 'NOT_FOUND')
      if (p.status !== 5 && p.status !== 6) return err(409, 'INVALID_STATE')
      p.status = body.hidden ? 6 : 5
      return json(200, p)
    }
    if ((x = path.match(/^\/posts\/(\d+)$/))) {
      const p = db.posts.find(p => p.id === x[1])
      if (!p) return err(404, 'NOT_FOUND')
      db.posts = db.posts.filter(q => q !== p)
      db.folders.forEach(f => f.post_id === p.id && (f.post_id = null))
      return json(204)
    }
    return err(404, 'NOT_FOUND')
  }

  const dataURL = blob => new Promise(r => { const fr = new FileReader(); fr.onload = () => r(fr.result); fr.readAsDataURL(blob) })

  // The cover rules of the worker: whitelisted formats only (415), decodable (422), not so thin that the
  // fill would hold more than 50 million pixels (422), then turned upright, scaled to fill 960x540 and
  // centre-cropped. The real worker writes webp; a browser that cannot encode webp gives png here.
  async function makeCover(blob) {
    const head = new Uint8Array(await blob.slice(0, 12).arrayBuffer())
    const s = String.fromCharCode(...head)
    const ok = (head[0] === 0xff && head[1] === 0xd8 && head[2] === 0xff) || s.startsWith('\x89PNG') ||
      (s.startsWith('RIFF') && s.slice(8, 12) === 'WEBP') || (s.slice(4, 8) === 'ftyp' && ['heic', 'heix', 'mif1'].includes(s.slice(8, 12)))
    if (!ok) return { status: 415 }
    let img
    try {
      img = await createImageBitmap(blob, { imageOrientation: 'from-image' })
    } catch {
      // The worker decodes heic; a browser other than Safari cannot, so the demo shows a stand-in.
      if (s.slice(4, 8) === 'ftyp') return { url: svg(16, 9, '#5b5a55', '#a8a59a') }
      return { status: 422 }
    }
    const { width: w, height: h } = img
    const filled = (a, b) => { const k = Math.max(960 / a, 540 / b); return a * b * k * k }
    if (w * h > 50e6 || Math.max(filled(w, h), filled(h, w)) > 50e6) return { status: 422 }
    const k = Math.max(960 / w, 540 / h)
    const c = document.createElement('canvas')
    c.width = 960
    c.height = 540
    c.getContext('2d').drawImage(img, (960 - w * k) / 2, (540 - h * k) / 2, w * k, h * k)
    return { url: c.toDataURL('image/webp', 0.85) }
  }

  // What the worker does when a file has fully arrived; resolves to an error status, or nothing.
  async function finished(token, blob) {
    const { kind, target } = uploadTargets[token]
    if (kind === 'avatar') { db.me.avatar_url = await dataURL(blob); return }
    if (kind === 'cover') {
      const r = await makeCover(blob)
      if (r.status) return r.status
      if (!findVideo(target.id)) return 404 // the video was deleted meanwhile
      target.cover_url = r.url
      return
    }
    if (kind === 'video') {
      target.status = 2
      setTimeout(() => { target.status = 3; target.duration_sec = 600 + Math.floor(Math.random() * 1800) }, 6000)
      return
    }
    const { p, n } = target
    if (p.media_type === 2) {
      p.status = 2
      p.video_url = URL.createObjectURL(blob)
      setTimeout(() => { p.status = 5; p.published_at = iso(Date.now()) }, 5000)
      return
    }
    p.image_urls[n] = await dataURL(blob)
    if (++p.got === p.slots) { p.status = 5; p.published_at = iso(Date.now()) }
  }

  // A minimal tus server behind XMLHttpRequest, throttled so the progress bar is visible.
  const RealXHR = window.XMLHttpRequest
  window.XMLHttpRequest = function () {
    const x = { status: 0, responseText: '', headers: {}, resp: {}, upload: {} }
    let method, url
    x.open = (m, u, ...rest) => {
      method = m
      url = u
      if (u.startsWith('https://upload.mock/')) return
      x.real = new RealXHR()
      x.real.open(m, u, ...rest)
    }
    x.setRequestHeader = (k, v) => (x.headers[k.toLowerCase()] = v)
    x.getResponseHeader = k => x.resp[k.toLowerCase()] ?? null
    x.getAllResponseHeaders = () => Object.entries(x.resp).map(([k, v]) => `${k}: ${v}`).join('\r\n')
    x.abort = () => (x.aborted = true)
    x.send = body => {
      const done = (status, resp = {}) => setTimeout(() => {
        if (x.aborted) return
        x.status = status
        x.resp = resp
        const code = { 403: 'SIGNATURE_INVALID', 404: 'NOT_FOUND' }[status] ?? 'MEDIA_INVALID'
        x.responseText = status >= 400 ? JSON.stringify({ error: { code, message: code } }) : ''
        x.onload && x.onload()
      }, 120)
      if (method === 'POST') {
        const meta = Object.fromEntries((x.headers['upload-metadata'] || '').split(',').map(s => s.trim().split(' ')).map(([k, v]) => [k, v ? atob(v) : '']))
        const target = uploadTargets[meta.token]
        if (!target) return done(403)
        const length = +x.headers['upload-length']
        if (length > target.max) return done(413)
        const tid = 'u' + ++id
        files[tid] = { length, offset: 0, token: meta.token }
        return done(201, { location: 'https://upload.mock/files/' + tid, 'tus-resumable': '1.0.0' })
      }
      const f = files[url.split('/').pop()]
      if (!f) return done(404)
      if (method === 'HEAD') return done(200, { 'upload-offset': String(f.offset), 'upload-length': String(f.length), 'tus-resumable': '1.0.0' })
      const size = body.size, start = Date.now(), dur = Math.min(6000, 800 + size / 4e5)
      const tick = setInterval(() => {
        if (x.aborted) return clearInterval(tick)
        const k = Math.min(1, (Date.now() - start) / dur)
        x.upload.onprogress && x.upload.onprogress({ lengthComputable: true, loaded: size * k, total: size })
        if (k < 1) return
        clearInterval(tick)
        f.offset += size
        Promise.resolve(f.offset === f.length ? finished(f.token, body) : undefined)
          .then(status => done(status || 204, status ? {} : { 'upload-offset': String(f.offset), 'tus-resumable': '1.0.0' }))
      }, 100)
    }
    return new Proxy(x, {
      get: (o, k) => (o.real ? (typeof o.real[k] === 'function' ? o.real[k].bind(o.real) : o.real[k]) : o[k]),
      set: (o, k, v) => ((o.real && k !== 'real' ? (o.real[k] = v) : (o[k] = v)), true),
    })
  }

  // One demo control, outside the app: another device adds a video to the folder on screen, so a
  // reorder saved afterwards is refused as stale (409) and the list refreshes.
  window.addEventListener('DOMContentLoaded', () => {
    const b = document.createElement('button')
    b.textContent = '演示：别处往当前文件夹加一个视频'
    b.style.cssText = 'position:fixed;right:16px;bottom:16px;z-index:9;font-size:12px;padding:4px 10px;opacity:.85'
    b.onclick = () => {
      const fid = (location.hash.match(/#\/folders\/(\d+)/) || [])[1]
      const list = db.videos[fid]
      if (!list) {
        b.textContent = '先打开一个文件夹'
        return setTimeout(() => (b.textContent = '演示：别处往当前文件夹加一个视频'), 2000)
      }
      const position = Math.max(0, ...list.map(v => v.position)) + 1
      list.push({ id: String(++id), position, title: `别处新增的视频 ${id}.mp4`, duration_sec: 1200, status: 3, size_bytes: 8e8, cover_url: null, created_at: iso(Date.now()) })
      b.textContent = '已加：现在拖动一次试试'
      setTimeout(() => (b.textContent = '演示：别处往当前文件夹加一个视频'), 3000)
    }
    document.body.appendChild(b)
  })
})()
