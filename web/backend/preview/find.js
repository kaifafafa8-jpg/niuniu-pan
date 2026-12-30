// Preview only: runs in the frame of the 发现 page, before its app: on the phone inside the shell, in a back office alone.
(function () {
  const W = parent.__WORLD__
  if (window.__DEMO_SHELL__) {
    parent.parent.__PHONE__.history.join(window)
    // Messages arrive with the origins they will have in production; the app checks them as it would there.
    const real = window.postMessage.bind(window)
    window.postMessage = (m, target) =>
      target === 'https://discover.demo' ? dispatchEvent(new MessageEvent('message', { data: m, origin: 'https://drive.demo', source: parent })) : real(m, target)
  } else parent.parent.__DEMO_HISTORY__().join(window)
  if (window.__DEMO_AT__) history.replaceState(null, '', '#' + window.__DEMO_AT__)
  const realFetch = window.fetch.bind(window)
  window.fetch = async (input, init = {}) => {
    if (/^(blob|data):/.test(input)) return realFetch(input, init) // a picture
    if (window.__DEMO_SHELL__ && W.phone.offline) throw new TypeError('Failed to fetch')
    const { status, body } = await W.answer('find', init.method ?? 'GET', String(input).replace('/api/v1', ''), null, init.headers.Authorization?.slice(7))
    return new Response(status === 204 ? null : body, { status, headers: { 'Content-Type': 'application/json' } })
  }
  // A mouse cannot swipe: let it drag the rows of pictures.
  let row = null, x = 0, from = 0, moved = false
  addEventListener('pointerdown', e => {
    row = e.pointerType === 'mouse' ? e.target.closest('.strip, .shelf') : null
    if (row) [x, from, moved] = [e.clientX, row.scrollLeft, false]
  })
  addEventListener('pointermove', e => {
    if (!row || !e.buttons) return
    if (Math.abs(e.clientX - x) > 4) moved = true
    row.scrollLeft = from - (e.clientX - x)
  })
  addEventListener('dragstart', e => e.preventDefault())
  addEventListener('click', e => {
    if (row && moved) e.stopPropagation(), e.preventDefault()
    row = null
    moved = false
  }, true)
})()
