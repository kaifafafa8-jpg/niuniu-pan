import { ref } from 'vue'
import { onReturn } from '../../away'

export const notice = ref('')
let timer = 0
export function notify(text: string) {
  notice.value = text
  clearTimeout(timer)
  timer = window.setTimeout(() => (notice.value = ''), 3000)
}

// How often the user has come back after a long time. Each list loads anew when it is next looked at.
export const returns = ref(0)
onReturn(() => returns.value++)

// This page stays open for days in the background: what was 今天 is 昨天 when the user is back.
const today = ref('')
document.addEventListener('visibilitychange', () => (today.value = new Date().toDateString()))

// 今天 14:30, 昨天 14:30, 2025/09/10 14:30, by the clock of this phone.
export function when(iso: string): string {
  void today.value // drawn anew when it changes
  const t = new Date(iso)
  const now = new Date()
  const two = (n: number) => String(n).padStart(2, '0')
  const back = (days: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() - days).toDateString() === t.toDateString()
  const day = back(0) ? '今天' : back(1) ? '昨天' : `${t.getFullYear()}/${two(t.getMonth() + 1)}/${two(t.getDate())}`
  return `${day} ${two(t.getHours())}:${two(t.getMinutes())}`
}

// 9999, 1.2万, 23万: cut, never rounded up.
export function count(n: number): string {
  if (n < 10000) return String(n)
  const w = Math.floor(n / 1000) / 10
  return `${w < 10 ? w : Math.floor(w)}万`
}

export function clock(sec: number): string {
  const s = Math.floor(sec)
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}
