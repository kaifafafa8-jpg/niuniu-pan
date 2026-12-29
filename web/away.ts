// The shell and the 发现 page stay in the background of a phone for days, with yesterday's posts and dots in them
// (docs/contract.md, 回来自动刷新). LONG is a first guess, to be tuned after the launch.
const LONG = 30 * 60 * 1000

// Calls then when the user is back after a long time. It goes by the clock and not by the event of leaving: an iPhone may
// stop a page before that event, which then comes with the return (webkit.org/b/207256).
export function onReturn(then: () => void) {
  let seen = Date.now()
  const look = () => {
    if (document.hidden) return
    const now = Date.now()
    if (now - seen >= LONG) then()
    seen = now
  }
  setInterval(look, 10_000)
  document.addEventListener('visibilitychange', look)
}
