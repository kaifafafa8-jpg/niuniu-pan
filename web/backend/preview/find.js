// Preview only: runs in the frame of the 发现 page, before its app: the feed as anybody sees it who is not logged in.
(function () {
  const W = parent.__WORLD__
  if (window.__DEMO_AT__) history.replaceState(null, '', '#' + window.__DEMO_AT__)
  const realFetch = window.fetch.bind(window)
  window.fetch = async (input, init = {}) => {
    if (/^(blob|data):/.test(input)) return realFetch(input, init) // a picture
    const { status, body } = await W.answer('find', 'GET', String(input).replace('/api/v1', ''))
    return new Response(body, { status, headers: { 'Content-Type': 'application/json' } })
  }
  window.postMessage = () => {} // 获得资源 belongs to the shell, which is not here
  const real = parent.postMessage.bind(parent)
  parent.postMessage = (m, target, ...rest) => (target === 'https://drive.demo' ? undefined : real(m, target, ...rest))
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
