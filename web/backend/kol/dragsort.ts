import { onUnmounted, ref, type Ref } from 'vue'

// dragSort lets the KOL drag rows of list (each row carries data-id) by a handle: pointer events, so
// mouse, touch and pen behave alike. items is reordered live while dragging; drop runs once the item is
// released somewhere new, with the order from before. The window scrolls when the pointer nears its top or bottom edge, so an item
// can travel the whole of a long folder. Only the pointer that grabbed the item moves it (a second finger
// is ignored); if the browser cancels that pointer, the order goes back to where the drag began.
//
// No drag library: Vue renders the list, and a library that moves the DOM itself fights Vue's patching.
// The move and up listeners sit on window, not on the handle, because Vue moves the dragged row's element
// when it re-renders the list, and a moved element may lose pointer capture.
export function dragSort<T extends { id: string }>(items: Ref<T[]>, list: Ref<HTMLElement | null>, drop: (before: T[]) => void) {
  const dragging = ref<string | null>(null)
  let pointer = -1
  let y = 0
  let frame = 0
  let before: T[] = []

  // place puts the dragged item after every other row whose middle is above the pointer. Positions are
  // read from the DOM; if Vue has not re-rendered the last move yet, the next event corrects it.
  function place() {
    if (!list.value) return // the list is gone (the page is leaving); its rows say nothing
    const rows = [...list.value.children] as HTMLElement[]
    const to = rows.filter(r => {
      if (r.dataset.id === dragging.value) return false
      const b = r.getBoundingClientRect()
      return b.top + b.height / 2 < y
    }).length
    const from = items.value.findIndex(v => v.id === dragging.value)
    if (from < 0 || from === to) return
    const next = [...items.value]
    next.splice(to, 0, ...next.splice(from, 1))
    items.value = next
  }

  function scroll() {
    const edge = 64
    const bottom = window.innerHeight - edge
    const dy = y < edge ? y - edge : y > bottom ? y - bottom : 0
    if (dy) {
      window.scrollBy(0, dy / 4)
      place()
    }
    frame = requestAnimationFrame(scroll)
  }

  function move(ev: PointerEvent) {
    if (ev.pointerId !== pointer) return
    y = ev.clientY
    place()
  }

  function stop() {
    cancelAnimationFrame(frame)
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', up)
    window.removeEventListener('pointercancel', cancel)
    dragging.value = null
  }

  function up(ev: PointerEvent) {
    if (ev.pointerId !== pointer) return
    stop()
    if (items.value.map(v => v.id).join() !== before.map(v => v.id).join()) drop(before)
  }

  function cancel(ev: PointerEvent) {
    if (ev.pointerId !== pointer) return
    stop()
    items.value = before
  }

  function grab(ev: PointerEvent, id: string) {
    if (dragging.value !== null || ev.button !== 0) return
    ev.preventDefault() // no text selection while dragging
    dragging.value = id
    pointer = ev.pointerId
    before = items.value
    y = ev.clientY
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    window.addEventListener('pointercancel', cancel)
    frame = requestAnimationFrame(scroll)
  }

  onUnmounted(() => {
    if (dragging.value !== null) stop()
  })
  return { dragging, grab }
}
