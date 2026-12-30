// Preview only: runs in the frame of one back office, before its app. The API, the uploads, localStorage and the 发现 page
// come from the page around it (world.js, stage.js).
(function () {
  const W = (window.__WORLD__ = parent.__WORLD__)
  const FIND = (window.__DEMO_FIND__ = parent.__DEMO_FIND__)
  parent.__DEMO_HISTORY__().join(window)

  // Its own, and kept by the page around it: a file opened from disk shares one localStorage with every other such file.
  const store = parent.__STORES__[OFFICE]
  Object.defineProperty(window, 'localStorage', {
    value: new Proxy({ getItem: k => store[k] ?? null, setItem: (k, v) => void (store[k] = String(v)), removeItem: k => (delete store[k], parent.__DEMO_OUT__(OFFICE)) },
      { ownKeys: () => Object.keys(store), getOwnPropertyDescriptor: (_, k) => (k in store ? { value: store[k], enumerable: true, configurable: true } : undefined) }),
  })

  if (OFFICE === 'kol' && !location.hash) history.replaceState(null, '', '#/posts') // what the demo is about

  // Behind another tab of the demo it is out of sight, as behind another tab of the browser.
  Object.defineProperty(document, 'hidden', { get: () => parent.document.hidden || frameElement.hidden })

  const realFetch = window.fetch.bind(window)
  window.fetch = async (input, init = {}) => {
    const prefix = `/api/v1/${OFFICE}`
    if (!String(input).startsWith(prefix)) return realFetch(input, init)
    const { status, body } = await W.answer(OFFICE, init.method ?? 'GET', input.slice(prefix.length), init.body ? JSON.parse(init.body) : {}, (init.headers?.Authorization ?? '').slice(7))
    return new Response(body, { status, headers: { 'Content-Type': 'application/json' } })
  }

  // The 发现 page is on another domain in production. Here it is written into the frame that asks for it.
  const src = Object.getOwnPropertyDescriptor(HTMLIFrameElement.prototype, 'src')
  const show = (frame, url) => {
    if (!url.startsWith('https:')) return src.set.call(frame, url)
    frame.srcdoc = '<p>'
    frame.addEventListener('load', () => {
      const d = frame.contentDocument
      d.open()
      frame.contentWindow.__DEMO_AT__ = url.split('#')[1]
      frame.contentWindow.__DEMO_USER__ = OFFICE !== 'kol'
      d.write(FIND)
      d.close()
    }, { once: true })
  }
  Object.defineProperty(HTMLIFrameElement.prototype, 'src', { ...src, set(url) { show(this, url) } })
  const setAttribute = HTMLIFrameElement.prototype.setAttribute
  HTMLIFrameElement.prototype.setAttribute = function (name, value) {
    name === 'src' ? show(this, value) : setAttribute.call(this, name, value)
  }

  // What is sent of a file keeps its name: the server of the demo goes by it.
  File.prototype.slice = function (...range) {
    return Object.assign(Blob.prototype.slice.apply(this, range), { name: this.name })
  }

  // A minimal tus server behind XMLHttpRequest, slowed down so that the progress can be seen.
  const files = {} // tus id -> {length, offset, token}
  const RealXHR = window.XMLHttpRequest
  window.XMLHttpRequest = function () {
    const x = { status: 0, responseText: '', headers: {}, resp: {}, upload: {} }
    let method, url
    x.open = (m, u, ...rest) => {
      method = m
      url = u
      if (u.startsWith('https://upload.demo/')) return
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
        const target = W.uploads[meta.token]
        if (!target) return done(403)
        const length = +x.headers['upload-length']
        if (length > target.max) return done(413)
        const tid = 'u' + W.id()
        files[tid] = { length, offset: 0, token: meta.token }
        return done(201, { location: 'https://upload.demo/files/' + tid, 'tus-resumable': '1.0.0' })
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
        Promise.resolve(f.offset === f.length ? W.arrived(f.token, body) : undefined)
          .then(status => done(status || 204, status ? {} : { 'upload-offset': String(f.offset), 'tus-resumable': '1.0.0' }))
      }, 100)
    }
    return new Proxy(x, {
      get: (o, k) => (o.real ? (typeof o.real[k] === 'function' ? o.real[k].bind(o.real) : o.real[k]) : o[k]),
      set: (o, k, v) => ((o.real && k !== 'real' ? (o.real[k] = v) : (o[k] = v)), true),
    })
  }
})()
