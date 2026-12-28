import { reactive } from 'vue'
import { uploads } from '../shared/upload'
import { latest, lists, type KolPost } from './types'

// What the KOL reads about a post, in the list and on its page. The server says why it cannot be sent in (todo); only this
// page knows whether it is sending the missing files itself.
export type Line = { text: string; bad?: boolean; open?: boolean } // open: what to do about it is in the folder

const sending = (prefix: string) => [...uploads].filter(([key, up]) => key.startsWith(prefix) && !up.error).map(([, up]) => up)
// As it was when the post was read: after an upload has ended, its post looks unfinished until it is read again.
const here = reactive(new Map<string, { media: boolean; videos: number }>())
export const seen = (posts: KolPost[]) => posts.forEach(p =>
  here.set(p.id, { media: sending(`post:${p.version}:`).length > 0, videos: sending(`video:${p.id}:`).length }))

// Its files are on their way: a new version saved now would lose them.
export const busy = (p: KolPost) => p.todo === 'media' && (latest(p).status === 2 || (latest(p).status === 1 && !!here.get(p.id)?.media))

function missing(p: KolPost): Line | null {
  const { status, media_type, image_small_urls } = latest(p), { videos } = p, film = media_type === 2
  if (p.todo === 'media') {
    if (status === 2) return { text: '视频处理中，完成后再编辑' }
    if (busy(p)) {
      const mine = sending(`post:${p.version}:`)
      const percent = mine.length ? mine.reduce((sum, up) => sum + up.percent, 0) / mine.length : 100
      return { text: `${film ? '视频' : '图片'}上传中 ${Math.floor(percent)}%，传完再编辑` }
    }
    // Once one file is refused, the others only get 上传已失效.
    const errors = [...uploads].flatMap(([key, up]) => (key.startsWith(`post:${p.version}:`) && up.error) || [])
    const why = errors.find(e => e !== '上传已失效') ?? errors[0]
    const what = film ? '视频没传好' : `有 ${image_small_urls.filter(url => !url).length} 张图片没传好`
    return { text: `${why ? `${why}。` : ''}${what}。点“编辑”重新选。`, bad: true }
  }
  if (p.todo === 'video_failed') return { text: `${videos.failed} 个视频处理失败。删掉它，才能提交。`, bad: true, open: true }
  if (p.todo === 'video_busy') {
    const lost = videos.uploading - (here.get(p.id)?.videos ?? 0)
    if (lost > 0) return { text: `${lost} 个视频没传完。`, bad: true, open: true }
    return { text: `${videos.uploading + videos.processing} 个视频还在上传或转码，完成后才能提交。` }
  }
  if (p.todo === 'no_video') return { text: videos.refused ? '没有能提交的视频，至少再传 1 个。' : '还没有视频，至少传 1 个。', open: true }
  return null
}

// What the reviewers said about the post, and about the last change of it.
export const refusals = (p: KolPost): Line[] => [
  ...(p.status === 7 ? [{ text: `${p.was_live ? '已下架' : '未通过'}：${p.reason}`, bad: true }] : []),
  ...(p.draft?.reason ? [{ text: `修改没通过：${p.draft.reason}`, bad: true }] : []),
]

export function lines(p: KolPost): Line[] {
  const rest = missing(p), online = p.list === 'published' || p.list === 'hidden', [no] = refusals(p)
  const after = p.list === 'hidden' && p.draft ? '，通过后恢复显示' : ''
  const out: Line[] =
    p.list === 'draft' ? [rest ?? { text: '可以提交' }]
      : p.list === 'waiting' ? [{ text: '待审核' }, ...(p.was_live ? [no] : [])]
        : p.list === 'rejected' ? [no, ...(rest ? [rest] : [])]
          : [{ text: lists[p.list] }]
  if (online && p.sent_at) out.push({ text: `修改待审核${after}` })
  else if (online && no) out.push(no, ...(rest ? [rest] : []))
  else if (online && p.todo !== 'nothing') out.push(rest ? { ...rest, text: `有未提交的修改 · ${rest.text}` } : { text: `有未提交的修改${after}` })
  if (p.videos.refused) out.push({ text: `${p.videos.refused} 个视频没通过。`, bad: true, open: true })
  return out
}

// Whether there is something new that the KOL may send in, now or once nothing is missing.
export const unsent = (p: KolPost) => !p.sent_at && p.todo !== 'nothing'
// Files are on their way or being processed: the page has to read it again to see the end.
export const moving = (p: KolPost) => [1, 2].includes(latest(p).status) || p.videos.uploading + p.videos.processing > 0
