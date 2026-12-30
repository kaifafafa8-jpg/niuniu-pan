import { gradeName } from '../shared/grades'
import { some, thing } from '../shared/kinds'
import { uploads } from '../shared/upload'
import { latest, lists, tabs, type KolPost, type KolVideo, type Tab } from './types'

// What the KOL reads about a post, made from what the server says of it. Red (err): refused or broken. Blue (todo): waits for
// a click on 提交审核. Green (wait): sent in. Black: nothing to do.
type Tone = 'err' | 'todo' | 'wait'
export type Line = { text: string; tone?: Tone }

export const online = (p: KolPost) => p.list === 'published' || p.list === 'hidden'
// Sent in, and no reviewer has it: something is still being processed, or nothing is left to judge and the system is about to
// take the post back.
const underway = (p: KolPost) => !!p.sent_at && (p.processing || p.own_failed || p.nothing)
// 顶级 and so on, for as long as it means anything.
export const gradeOf = (p: KolPost) => (online(p) && p.grade ? gradeName(p.grade) : '')
const own = (p: KolPost) => (latest(p).media_type === 2 ? '短片' : '图片')

// The column 状态 speaks of the post alone.
export function ofPost(p: KolPost): Line[] {
  const out: Line[] = p.list === 'rejected' ? [] : [{ text: lists[p.list], tone: p.list === 'waiting' ? 'wait' : undefined }]
  if (p.down_reason) out.push({ text: `已下架：${p.down_reason}`, tone: 'err' })
  if (p.sent_at) return [...out, { text: underway(p) ? '处理中' : online(p) ? '修改待审核' : '排队中', tone: 'wait' }]
  if (p.reason) out.push({ text: `${online(p) ? '修改' : ''}未通过：${p.reason}`, tone: 'err' })
  if (p.own_failed) out.push({ text: `${own(p)}处理失败`, tone: 'err' })
  if (online(p) && p.draft && !p.reason && !p.own_failed) out.push({ text: '有未提交的修改', tone: 'todo' })
  return out
}

// The column 文件夹 speaks of the files alone. tab: where on the page of the post they are.
export const tones: Record<Tab, Tone | undefined> = { live: undefined, todo: 'todo', waiting: 'wait', refused: 'err', failed: 'err' }
export function ofVideos(p: KolPost): (Line & { tab: Tab })[] {
  const { uploading, processing, fresh, live, refused, failed } = p.videos
  const n = { live, [p.sent_at ? 'waiting' : 'todo']: uploading + processing + fresh, refused, failed } as Partial<Record<Tab, number>>
  return (Object.keys(tabs) as Tab[]).filter(tab => n[tab]).map(tab => ({ tab, text: `${tabs[tab]} ${n[tab]}`, tone: tones[tab] }))
}
export const tabOf = (v: KolVideo, p: KolPost): Tab =>
  ({ 3: 'live', 4: 'failed', 6: 'refused' } as Record<number, Tab>)[v.status] ?? (p.sent_at ? 'waiting' : 'todo')

// Only this page knows what it is uploading itself.
const sending = (prefix: string) => [...uploads].filter(([key, up]) => key.startsWith(prefix) && !up.error).map(([, up]) => up.percent)
// The files of the post are on their way, or its film is being processed: a version saved now would lose them.
export const busy = (p: KolPost) => latest(p).status === 2 || sending(`post:${p.version}:`).length > 0

// Why it cannot be sent in yet, '' when it can.
export function lacks(p: KolPost): string {
  const files = `post:${p.version}:`, mine = sending(files)
  if (mine.length) return `${own(p)}上传中 ${Math.floor(mine.reduce((a, b) => a + b) / mine.length)}%，传完才能编辑和提交。`
  const { status, image_small_urls } = latest(p)
  if (status === 1 || status === 3) {
    const error = [...uploads].find(([key]) => key.startsWith(files))?.[1].error
    const lost = own(p) === '短片' ? '短片' : `${image_small_urls.filter(url => !url).length} 张图片`
    return `${error ? `${error}。` : ''}${lost}没传${status === 1 ? '完' : '好'}，点“编辑”重新选。`
  }
  if (p.uploading) return `有${thing(p.media)}还没传完：传完它，或者删掉它，才能提交。`
  return p.nothing ? `至少要有 ${some(1, p.media)}（红色的不算）。` : ''
}
// There is something that he may send in, now or once nothing is missing. A post that was online once needs a change for it.
export const unsent = (p: KolPost) => !p.sent_at && (!p.live || !p.nothing || p.uploading)
// Next to a grey button.
export const why = (p: KolPost) => (unsent(p) ? lacks(p) : '') + (!p.sent_at && latest(p).status === 2 ? '短片处理好以后才能编辑。' : '')
// Something changes without the KOL: the page has to read it again to see it.
export const moving = (p: KolPost) => p.uploading || p.processing || underway(p)
