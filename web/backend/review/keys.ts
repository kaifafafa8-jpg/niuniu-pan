import { onMounted, onUnmounted } from 'vue'

// keys binds keys of the keyboard, by their place on it (KeyboardEvent.code), so that a Chinese input method changes
// nothing. One press is one act: a key held down does not repeat, and nothing happens while the user writes.
export function keys(acts: Record<string, () => void>) {
  function press(e: KeyboardEvent) {
    if (e.repeat || e.ctrlKey || e.metaKey || e.altKey || (e.target as Element).matches('input, textarea, select')) return
    const act = acts[e.code.replace('Numpad', 'Digit')]
    if (!act) return
    e.preventDefault() // the page must not scroll, nor the button clicked last be pressed again
    act()
  }
  onMounted(() => addEventListener('keydown', press))
  onUnmounted(() => removeEventListener('keydown', press))
}
