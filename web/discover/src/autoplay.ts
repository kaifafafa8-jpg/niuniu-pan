// Videos in a list play by themselves while they are in sight, one at a time: the one shown most, and
// of two shown whole the upper one. Two at once would double the traffic. The observer has no root on
// purpose: then it also sees the shell move this whole page off the screen for another tab.
const shown = new Map<HTMLVideoElement, number>()

const observer = new IntersectionObserver(entries => {
  for (const e of entries) shown.set(e.target as HTMLVideoElement, e.intersectionRatio)
  choose()
}, { threshold: [0, 0.6, 0.7, 0.8, 0.9, 1] })

function choose() {
  let best: HTMLVideoElement | null = null
  if (!document.hidden) for (const [v, part] of shown) if (part >= 0.6 && part > (best ? shown.get(best)! : 0)) best = v
  for (const v of shown.keys()) {
    if (v !== best) v.pause()
    // Refused in the iPhone's low power mode: the cover and its play mark stay, a tap still opens it.
    else if (v.paused) v.play().catch(() => {})
  }
}
document.addEventListener('visibilitychange', choose)

export function watchVideo(v: HTMLVideoElement) {
  observer.observe(v)
}
export function unwatchVideo(v: HTMLVideoElement) {
  observer.unobserve(v)
  shown.delete(v)
  v.pause()
  // Not before the others of a list that closes are gone too, or each would play for a moment and load.
  queueMicrotask(choose)
}
