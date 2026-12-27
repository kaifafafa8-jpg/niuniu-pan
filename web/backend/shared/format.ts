export const time = (iso: string | null) => (iso ? new Date(iso).toLocaleString('zh-CN', { hour12: false }) : '')

// 今天 09:12, 昨天 09:12, 12-25 09:12: for what is read at a glance.
export function when(iso: string): string {
  const t = new Date(iso)
  const now = new Date()
  const two = (n: number) => String(n).padStart(2, '0')
  const back = (days: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() - days).toDateString() === t.toDateString()
  return `${back(0) ? '今天' : back(1) ? '昨天' : `${two(t.getMonth() + 1)}-${two(t.getDate())}`} ${two(t.getHours())}:${two(t.getMinutes())}`
}

export function bytes(n: number): string {
  const units = ['B', 'KB', 'MB', 'GB']
  let i = 0
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024
    i++
  }
  return `${n.toFixed(i ? 1 : 0)} ${units[i]}`
}

export function duration(sec: number | null): string {
  if (sec === null) return ''
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60
  const mm = String(m).padStart(2, '0'), ss = String(s).padStart(2, '0')
  return h ? `${h}:${mm}:${ss}` : `${m}:${ss}`
}
