// Preview only: the pages of the demo share one browser tab, and with it one history: 返回 on the phone would undo what was
// done last in a back office. So every page gets a history of its own here. The address stays the real one; the entries
// before it are kept in this list, and the states too: WebKit forgets them when the page around adds an entry of its own.
// group: the pages that share a history, like the shell and 发现 on a phone. pushed: called when there is a new entry.
// depth: how often 返回 can be pressed.
window.__DEMO_HISTORY__ = function (pushed) {
  const entries = [] // {win, state, url}
  let at = -1
  const current = (win, end = at) => entries.slice(0, end + 1).findLast(e => e.win === win)
  function go(n) {
    const to = at + n
    const wins = new Set(entries.map(e => e.win))
    // Not below the first entries, one of each page.
    if (to < wins.size - 1 || to >= entries.length) return
    const before = new Map([...wins].map(w => [w, current(w)]))
    at = to
    for (const win of wins) {
      const e = current(win)
      if (!e || e === before.get(win) || !win.document?.defaultView) continue
      win.__replace(e.state, e.url)
      win.dispatchEvent(new win.PopStateEvent('popstate', { state: e.state }))
    }
  }
  return {
    join(win) {
      for (let i = entries.length - 1; i >= 0; i--) if (entries[i].win === win || !entries[i].win.document?.defaultView) entries.splice(i, 1), at -= i <= at
      const real = win.History.prototype.replaceState
      win.__replace = (state, url) => real.call(win.history, state, '', url)
      const first = { win, state: win.history.state, url: win.location.hash || '#/' }
      Object.defineProperty(win.history, 'state', { get: () => current(win).state, configurable: true })
      const own = (method, act) => Object.defineProperty(win.history, method, { value: act, configurable: true })
      own('replaceState', (state, _, url) => {
        win.__replace(state, url)
        Object.assign(current(win), { state, url: url ?? current(win).url })
      })
      own('pushState', (state, _, url) => {
        win.__replace(state, url)
        entries.splice(at + 1)
        entries.push({ win, state, url })
        at++
        pushed?.()
      })
      own('go', n => win.setTimeout(() => go(n)))
      own('back', () => win.history.go(-1))
      own('forward', () => win.history.go(1))
      // Its first entry lies below whatever is open: a page that was loaded is nothing to go back from.
      entries.unshift(first)
      at++
    },
    go,
    depth: () => at + 1 - new Set(entries.map(e => e.win)).size,
  }
}
