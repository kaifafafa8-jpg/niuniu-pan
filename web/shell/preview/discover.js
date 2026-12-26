// Preview only: the discover API for the page in the iframe, and the border between the two domains, which
// one HTML file does not have. Runs in the iframe before the app.
(function () {
  const { kols, posts, followed } = parent.__DEMO_POSTS__
  const brief = ({ id, name, avatar_url }) => ({ id, name, avatar_url })
  const flags = parent.__DEMO_FLAGS__
  const json = (status, body) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  const realFetch = window.fetch.bind(window)
  window.fetch = async (input, init = {}) => {
    if (/^(blob|data):/.test(input)) return realFetch(input, init) // a picture
    const url = new URL(input, 'https://discover.demo')
    const path = url.pathname.replace('/api/v1', '')
    await new Promise(r => setTimeout(r, 300))
    if (flags.offline) throw new TypeError('Failed to fetch')
    let x
    if (path === '/follows') return json(200, { items: followed.map(brief) })
    if (path === '/feed') {
      const id = url.searchParams.get('kol_id')
      const from = Number(url.searchParams.get('cursor') || 0)
      const all = posts.filter(p => {
        const kol = kols.find(k => k.id === p.json.kol.id)
        return id ? kol.id === id : url.searchParams.has('following') ? followed.includes(kol) : true
      })
      // The pinned ones first, the last one pinned on top (posts.js counts them in that order).
      if (id) all.sort((a, b) => (b.raw.pinned || 0) - (a.raw.pinned || 0))
      return json(200, { items: all.slice(from, from + 20).map(p => p.json), next_cursor: from + 20 < all.length ? String(from + 20) : null })
    }
    const kol = (x = path.match(/^\/kols\/(\d+)(\/follow)?$/)) && kols.find(k => k.id === x[1])
    if (!kol) return json(404, { error: { code: 'NOT_FOUND', message: '' } })
    if (!x[2]) return json(200, { ...brief(kol), bio: kol.bio, fans: kol.fans + Number(followed.includes(kol)), followed: followed.includes(kol) })
    if (followed.includes(kol)) followed.splice(followed.indexOf(kol), 1)
    if (init.method === 'PUT') followed.unshift(kol)
    return json(204)
  }

  // Messages arrive with the origins they will have in production; the app checks them as it would there.
  const real = window.postMessage.bind(window)
  window.postMessage = (m, target) =>
    target === 'https://discover.demo' ? dispatchEvent(new MessageEvent('message', { data: m, origin: 'https://drive.demo', source: parent })) : real(m, target)
  parent.__DEMO_DRAG__(window)
})()
