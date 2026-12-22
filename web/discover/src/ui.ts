import { ref } from 'vue'

export const notice = ref('')
let timer = 0
export function notify(text: string) {
  notice.value = text
  clearTimeout(timer)
  timer = window.setTimeout(() => (notice.value = ''), 3000)
}

export function ago(iso: string): string {
  const then = new Date(iso)
  const min = Math.floor((Date.now() - then.getTime()) / 60000)
  if (min < 1) return '刚刚'
  if (min < 60) return `${min}分钟`
  if (min < 24 * 60) return `${Math.floor(min / 60)}小时`
  if (min < 7 * 24 * 60) return `${Math.floor(min / 60 / 24)}天`
  const day = `${then.getMonth() + 1}月${then.getDate()}日`
  return then.getFullYear() === new Date().getFullYear() ? day : `${then.getFullYear()}年${day}`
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
