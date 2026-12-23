// Videos in a list play by themselves while they are in sight, one at a time: the one shown most, and
// of two shown whole the upper one. Two at once would double the traffic. The observer has no root on
// purpose: then it also sees the shell move this whole page off the screen for another tab.
const shown = new Map<HTMLVideoElement, number>()

const observer = new IntersectionObserver(entries => {
  for (const e of entries) {
    const v = e.target as HTMLVideoElement
    shown.set(v, e.intersectionRatio)
    if (!e.intersectionRatio) release(v)
  }
  choose()
}, { threshold: [0, 0.6, 0.7, 0.8, 0.9, 1] })

const isAbove = (a: Node, b: Node) => a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING

function choose() {
  let best: HTMLVideoElement | undefined
  let most = 0.6
  if (!document.hidden) for (const [v, part] of shown) if (part > most || (part === most && (!best || isAbove(v, best)))) [best, most] = [v, part]
  for (const v of shown.keys()) {
    if (v !== best) v.pause()
    else if (v.paused) {
      if (v.src !== v.dataset.src) v.src = v.dataset.src!
      // Refused in the iPhone's low power mode: the cover and its play mark stay, a tap still opens it.
      v.play().catch(() => {})
    }
  }
}
document.addEventListener('visibilitychange', choose)

// A video that is only paused goes on downloading, and keeps one of the few players a phone gives to a page.
export function release(v: HTMLVideoElement) {
  v.pause()
  v.removeAttribute('src')
  v.load()
}

export function watchVideo(v: HTMLVideoElement) {
  observer.observe(v)
}
export function unwatchVideo(v: HTMLVideoElement) {
  observer.unobserve(v)
  shown.delete(v)
  release(v)
  // Not before the others of a list that closes are gone too, or each would play for a moment and load.
  queueMicrotask(choose)
}
