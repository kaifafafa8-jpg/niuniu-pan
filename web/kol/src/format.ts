export const videoStatus: Record<number, string> = { 1: '上传中', 2: '转码中', 3: '可播放', 4: '失败' }
export const postStatus: Record<number, string> = { 1: '上传中', 2: '处理中', 3: '失败', 5: '已发布', 6: '已隐藏' }

export const time = (iso: string | null) => (iso ? new Date(iso).toLocaleString('zh-CN', { hour12: false }) : '')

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
