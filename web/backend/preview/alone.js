// Preview only: the page around the phone when it is opened on a phone: the app fills the screen. The back key of the phone,
// or the swipe from the edge, works in the app: each step in there stands in the real history too.
(function () {
  const get = id => document.getElementById(id)
  const panel = get('panel'), came = get('came')
  let steps = 0, timer
  const phone = window.__DEMO_PHONE__(get('phone'), get('acts'), text => {
    panel.hidden = true
    came.textContent = text
    came.hidden = false
    clearTimeout(timer)
    timer = setTimeout(() => (came.hidden = true), 7000)
  }, () => {
    // Pushed by a tap, at once: browsers pass over the steps a page adds by itself.
    if (phone.history.depth() > steps) history.pushState({ steps: ++steps }, '')
  })
  addEventListener('popstate', e => {
    steps = e.state?.steps ?? 0
    panel.hidden = true
    const depth = phone.history.depth()
    if (depth > steps) phone.history.go(steps - depth)
    // The app went back by its own buttons, which left steps over: skip them.
    else if (steps) history.go(Math.max(depth - 1, 0) - steps)
  })
  get('open').onclick = () => (panel.hidden = false)
  get('shut').onclick = () => (panel.hidden = true)
  panel.onclick = e => e.target === panel && (panel.hidden = true)
  came.onclick = () => (came.hidden = true)
})()
