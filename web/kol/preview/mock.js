// Preview only, never in the production build: an in-memory stand-in for the KOL API and the tus entry,
// so the real app runs from one HTML file (node preview/build.mjs <out.html>). It models the rules a demo
// can show: the v1.5 cover rules (formats, thin images, 960x540 crop), the video order (stale order 409,
// new videos last), editing and pinning posts, paging, upload size limits and the main validation. It is not a test double: other
// checks are simplified, and its records carry a few bookkeeping fields the real API does not send.
(function () {
  const now = Date.now()
  const iso = ms => new Date(ms).toISOString().replace(/\.\d+Z$/, 'Z')
  const svg = (w, h, a, b) => 'data:image/svg+xml,' + encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}"><rect width="${w}" height="${h}" fill="${a}"/><circle cx="${w * 0.66}" cy="${h * 0.4}" r="${h * 0.28}" fill="${b}"/></svg>`)
  // A picture of the demo, by its file name in the photo folder; build.mjs inlines every name used here.
  const photo = name => window.__DEMO_PHOTOS__[name]
  const covers = [photo('temple9'), photo('lantern18'), photo('temple18'), photo('shrine0'), photo('temple1'), photo('skyline15')]
  let id = 200
  const hour = 3600e3, day = 24 * hour
  const vid = (vid, position, title, duration_sec, cover_url, more) => ({ id: String(vid), position, title, duration_sec, status: 3, size_bytes: 4e8 + (vid * 7919 % 97) * 1.6e7, cover_url, created_at: iso(now - 9 * day), ...more })
  const tang = Array.from({ length: 24 }, (_, i) => vid(101 + i, i + 1,
    i === 0 ? '唐朝诡事录 第1集 长安红茶（上）导演剪辑版 4K HDR 杜比视界.mp4' : `唐朝诡事录 第${i + 1}集.mp4`, 2600 + ((i * 97) % 300), i < 10 ? covers[i % 6] : null))
  Object.assign(tang[22], { status: 2, duration_sec: null }) // transcoding
  Object.assign(tang[23], { status: 1, duration_sec: null }) // upload not finished
  const folder = (fid, name, days) => ({ id: String(fid), name, post_id: null, created_at: iso(now - days * day) })
  const post = (pid, fid, ago, text, media, more) => ({
    id: String(pid), text, media_type: media.length ? 1 : 0, image_urls: media, image_small_urls: media, video_url: null, folder: { id: String(fid), name: '' },
    published_at: iso(now - ago), created_at: iso(now - ago), pinned: false, pinned_at: 0, status: 5, edit_status: null, ...more,
  })
  const db = {
    me: { id: '5', account: 'chenxi', name: '晨曦的放映室', bio: '纪录片爱好者。每周更新两部，偏爱海洋、高原和老城。', avatar_url: window.__DEMO_AVATAR__, fans_base: 40000, fans: 45210 },
    folders: [
      folder(22, '火车旅行合集', 0.2), folder(21, '富士山四季延时', 0.5), folder(20, '深海纪录片解说', 1.5), folder(19, '鲸：一生', 4),
      folder(18, '亚洲老城建筑', 6), folder(17, '高原徒步全记录', 10), folder(16, '沙漠公路两千公里', 15), folder(15, '城市夜航', 17),
      folder(14, '唐朝诡事录', 21), folder(13, '城市夜景合集', 24), folder(11, '从这里开始：片单和观看顺序', 42),
    ],
    videos: {
      22: [], 13: [], 15: [], 14: tang,
      21: [vid(61, 1, '第一集 春.mp4', 1440, photo('sakura4')), vid(62, 2, '第二集 夏.mp4', 1512, photo('mountain5'))],
      20: [
        vid(51, 1, '第一集 光照不到的地方.mp4', 1834, photo('jelly13')), vid(52, 2, '第二集 发光的水母.mp4', 1712, photo('jelly5')),
        vid(53, 3, '第三集 鲸落.mov', null, null, { status: 2, size_bytes: 2.4e9 }), vid(54, 4, '花絮.mkv', null, null, { status: 4 }),
      ],
      19: [vid(71, 1, '鲸：一生.mp4', 3120, photo('turtle7'))],
      18: [vid(81, 1, '第一集 飞檐.mp4', 1980, photo('temple1')), vid(82, 2, '第二集 斗拱.mp4', 2040, photo('temple9'))],
      17: [vid(41, 1, '徒步 Day1.mp4', 2410, photo('back13')), vid(42, 2, '徒步 Day2.mp4', 2233, photo('snow9'))],
      16: [vid(91, 1, '沙漠公路.mp4', 5400, photo('desert17'))],
      11: [vid(31, 1, '三分钟片单.mp4', 184, photo('theatre12'))],
    },
    posts: [
      post(40, 21, 2 * hour, '攒了一整年的富士山，按四季剪成四集。\n前两集今天放上来，后两集这周补齐。', [photo('mountain5'), photo('snow10'), photo('sunrise17')]),
      post(39, 20, 26 * hour, '光照不到的地方，也有四季。\n更新到第二集，这一集讲会发光的水母。', [photo('jelly5'), photo('jelly16'), photo('reef13'), photo('turtle11')]),
      post(38, 19, 3.2 * day, '一头鲸的一生，剪成了五十二分钟。先看一小段。', [], { media_type: 2, video_url: URL.createObjectURL(new Blob([Uint8Array.from(atob(window.__DEMO_CLIP__), c => c.charCodeAt(0))], { type: 'video/mp4' })) }),
      post(37, 18, 5.1 * day, '两年里走过的老房子，按屋檐分的集。', [photo('temple1'), photo('temple14'), photo('temple18'), photo('temple3'), photo('temple9'), photo('shrine0'), photo('shrine13'), photo('shrine3'), photo('lantern0')]),
      post(36, 17, 9 * day, '海拔 4700 米的垭口，风大到站不住。全程六天的记录都在文件夹里。', [photo('back13'), photo('back16'), photo('snow9')], { status: 6 }),
      post(35, 16, 14 * day, '两千公里，没有一个红绿灯。', [photo('desert17'), photo('desert14')]),
      post(34, 15, 16 * day, '夜航城市，第一支试水。', [], { media_type: 2, published_at: null, status: 3 }),
      post(33, 14, 20 * day, '唐朝诡事录全 24 集整理好了，按播出顺序排列。', []),
      post(30, 11, 41 * day, '第一次来的朋友先看这条：\n想安静就看海，想出门就看高原，睡前看老城。\n每个系列都按集数排好了，保存之后直接从第一集看。', [photo('theatre12')], { pinned: true, pinned_at: 1 }),
    ],
  }
  for (const p of db.posts) {
    const f = db.folders.find(f => f.id === p.folder.id)
    f.post_id = p.id
    p.folder.name = f.name
  }
  window.__DEMO_DB__ = db // for homepage.js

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
    if (path === '/posts' && m === 'GET') {
      const at = p => p.published_at ?? p.created_at
      return json(200, page([...db.posts].sort((a, b) => at(b).localeCompare(at(a)) || b.id - a.id), query))
    }
    if (path === '/posts' && m === 'POST') {
      const f = db.folders.find(f => f.id === body.folder_id)
      if (!f) return err(404, 'NOT_FOUND')
      if (f.post_id) return err(409, 'FOLDER_HAS_POST')
      const p = { id: String(++id), text: trim(body.text), media_type: body.media_type, image_urls: [], image_small_urls: [], video_url: null, folder: { id: f.id, name: f.name }, published_at: null, created_at: iso(Date.now()), pinned: false, pinned_at: 0, status: body.media_count ? 1 : 5, edit_status: null }
      if (!body.media_count) p.published_at = iso(Date.now())
      f.post_id = p.id
      db.posts.unshift(p)
      p.next = { text: p.text, media_type: p.media_type, urls: Array(body.media_count).fill(null) }
      return json(201, { post: p, uploads: p.next.urls.map((_, n) => upload('post', { p, version: p.next, n }, body.media_type === 2 ? 50 * MB : 20 * MB)) })
    }
    if ((x = path.match(/^\/posts\/(\d+)$/)) && m === 'PUT') {
      const p = db.posts.find(p => p.id === x[1])
      if (!p) return err(404, 'NOT_FOUND')
      if (p.status < 5) return err(409, 'INVALID_STATE')
      const live = p.media_type === 2 ? [p.video_url] : p.image_urls
      const { media_type: type, media_count: count, keep } = body
      if (!type && !trim(body.text)) return err(400, 'INVALID_ARGUMENT', 'text')
      if (count < [0, 1, 1][type] || count > [0, 9, 1][type]) return err(400, 'INVALID_ARGUMENT', 'media_count')
      if (keep.length > count || (keep.length && type !== p.media_type) || keep.some((k, i) => !live[k] || k <= (keep[i - 1] ?? -1))) return err(400, 'INVALID_ARGUMENT', 'keep')
      // The new version waits beside the live one; a second edit takes the place of the first.
      p.next = { text: trim(body.text), media_type: type, urls: [...keep.map(k => live[k]), ...Array(count - keep.length).fill(null)] }
      p.edit_status = count > keep.length ? 1 : null
      if (count === keep.length) publish(p)
      return json(200, { post: p, uploads: p.next ? p.next.urls.flatMap((u, n) => u ? [] : upload('post', { p, version: p.next, n }, type === 2 ? 50 * MB : 20 * MB)) : [] })
    }
    if ((x = path.match(/^\/posts\/(\d+)\/pinned$/))) {
      const p = db.posts.find(p => p.id === x[1])
      if (!p) return err(404, 'NOT_FOUND')
      if (body.pinned !== p.pinned) Object.assign(p, { pinned: body.pinned, pinned_at: body.pinned ? Date.now() : 0 })
      return json(200, p)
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

  const head = async blob => String.fromCharCode(...new Uint8Array(await blob.slice(0, 12).arrayBuffer()))
  async function isImage(blob) {
    const s = await head(blob)
    return s.startsWith('\xff\xd8\xff') || s.startsWith('\x89PNG') || (s.startsWith('RIFF') && s.slice(8, 12) === 'WEBP') ||
      (s.slice(4, 8) === 'ftyp' && ['heic', 'heix', 'mif1'].includes(s.slice(8, 12)))
  }

  // The cover rules of the worker: whitelisted formats only (415), decodable (422), not so thin that the
  // fill would hold more than 50 million pixels (422), then turned upright, scaled to fill 960x540 and
  // centre-cropped. The real worker writes webp; a browser that cannot encode webp gives png here.
  async function makeCover(blob) {
    const s = await head(blob)
    if (!(await isImage(blob))) return { status: 415 }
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
    const { p, version, n } = target
    if (p.next !== version || !db.posts.includes(p)) return 404 // a newer edit, or the post was deleted
    const progress = s => (p.status < 5 ? (p.status = s) : (p.edit_status = s))
    if (version.media_type === 1 && !(await isImage(blob))) {
      progress(3)
      p.next = null
      return 415
    }
    version.urls[n] = version.media_type === 1 ? await dataURL(blob) : URL.createObjectURL(blob)
    if (version.urls.includes(null) || p.next !== version) return
    if (version.media_type === 1) return publish(p)
    progress(2)
    setTimeout(() => p.next === version && db.posts.includes(p) && publish(p), 5000)
  }

  // The new version replaces what readers see, in one step. Other files than before mean a new id.
  function publish(p) {
    const { text, media_type, urls } = p.next
    const live = p.media_type === 2 ? [p.video_url] : p.image_urls
    if (p.status >= 5 && (urls.length !== live.length || urls.some((u, i) => u !== live[i]))) {
      p.id = String(++id)
      db.folders.find(f => f.id === p.folder.id).post_id = p.id
    }
    Object.assign(p, {
      text, media_type, image_urls: media_type === 1 ? urls : [], image_small_urls: media_type === 1 ? urls : [], video_url: media_type === 2 ? urls[0] : null,
      status: 5, published_at: iso(Date.now()), edit_status: null, next: null,
    })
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
    b.style.cssText = 'position:fixed;right:16px;bottom:56px;z-index:9;font-size:12px;padding:4px 10px;opacity:.85'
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
    const show = () => (b.style.display = location.hash.startsWith('#/folders/') ? '' : 'none')
    addEventListener('hashchange', show)
    show()
    document.body.appendChild(b)
  })
})()
