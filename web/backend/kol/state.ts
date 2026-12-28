import { reactive } from 'vue'
import { uploads } from '../shared/upload'
import { latest, lists, type KolPost, type KolVideo, type Tab } from './types'

// What the KOL reads about a post, in the list and on its page. One column speaks of the post, the other of its videos.
// The server says why it cannot be sent in (todo); only this page knows whether it is sending the missing files itself.
// Red (err): turned down or broken. Blue (todo): waits for a click on 提交审核. Green (wait): sent in, waits for a reviewer.
// Black: nothing to do, or not yet.
export type Line = { text: string; tone?: 'err' | 'todo' | 'wait' }

const sending = (prefix: string) => [...uploads].filter(([key, up]) => key.startsWith(prefix) && !up.error).map(([, up]) => up)
// As it was when the post was read: after an upload has ended, its post looks unfinished until it is read again.
const here = reactive(new Map<string, { media: boolean; videos: number }>())
export const seen = (posts: KolPost[]) => posts.forEach(p =>
  here.set(p.id, { media: sending(`post:${p.version}:`).length > 0, videos: sending(`video:${p.id}:`).length }))

// The files of the post itself are on their way or being processed: a version saved now would lose them.
export const busy = (p: KolPost) => latest(p).status === 2 || (latest(p).status === 1 && !!here.get(p.id)?.media)

function files(p: KolPost): Line | null {
  const { status, media_type, image_small_urls } = latest(p), film = media_type === 2
  if (status === 2) return p.sent_at ? { text: '帖子的视频处理中，转好后开始审核', tone: 'wait' } : { text: '帖子的视频处理中，转好后才能编辑' }
  if (p.todo !== 'media') return null
  if (busy(p)) {
    const mine = sending(`post:${p.version}:`)
    const percent = mine.length ? mine.reduce((sum, up) => sum + up.percent, 0) / mine.length : 100
    return { text: `${film ? '视频' : '图片'}上传中 ${Math.floor(percent)}%，传完再编辑` }
  }
  // Once one file is refused, the others only get 上传已失效.
  const errors = [...uploads].flatMap(([key, up]) => (key.startsWith(`post:${p.version}:`) && up.error) || [])
  const why = errors.find(e => e !== '上传已失效') ?? errors[0]
  const what = film ? '视频没传好' : `有 ${image_small_urls.filter(url => !url).length} 张图片没传好`
  return { text: `${why ? `${why}。` : ''}${what}。点“编辑”重新选。`, tone: 'err' }
}

// What the reviewers said about the post, and about the last change of it.
export const refusals = (p: KolPost): Line[] => [
  ...(p.status === 7 ? [{ text: `${p.was_live ? '已下架' : '未通过'}：${p.reason}`, tone: 'err' as const }] : []),
  ...(p.draft?.reason ? [{ text: `修改没通过：${p.draft.reason}`, tone: 'err' as const }] : []),
]

// Of the post alone: new videos are no change of it.
export function ofPost(p: KolPost): Line[] {
  const [no] = refusals(p), own = files(p), after = p.list === 'hidden' ? '，通过后恢复显示' : ''
  const out: Line[] = p.list === 'rejected' ? [no] : [{ text: lists[p.list], tone: p.list === 'waiting' ? 'wait' : undefined }]
  if (p.list === 'waiting' && p.was_live) out.push(no)
  if (p.published_at && p.draft) out.push(p.sent_at ? { text: `修改待审核${after}`, tone: 'wait' } : no ?? { text: `有未提交的修改${after}`, tone: 'todo' })
  if (own) out.push(own)
  return out
}

// Of the videos: what they lack, or what the reviewers wait for.
export function lacking(p: KolPost): Line | null {
  const { uploading, processing, failed, refused } = p.videos
  if (p.sent_at) return processing ? { text: `${processing} 个视频处理中，转好后开始审核`, tone: 'wait' } : null
  if (p.todo === 'video_uploading') {
    const lost = uploading - (here.get(p.id)?.videos ?? 0)
    return lost > 0 ? { text: `${lost} 个视频没传完，续传或删除后才能提交。`, tone: 'err' } : { text: `${uploading} 个视频还在上传，传完就能提交。` }
  }
  if (p.todo === 'no_video') return { text: refused + failed ? '没有能提交的视频，至少再传 1 个。' : '还没有视频，至少传 1 个。' }
  return null
}

// tab: where on the page of the folder these videos are.
export function ofVideos(p: KolPost): (Line & { tab: Tab })[] {
  const { processing, fresh, failed, refused } = p.videos, n = processing + fresh, tab = p.sent_at ? 'waiting' : 'todo', rest = lacking(p)
  return [
    ...(n ? [p.sent_at ? { text: `有 ${n} 个视频待审核`, tone: 'wait', tab } as const : { text: `有 ${n} 个视频待提交审核`, tone: 'todo', tab } as const] : []),
    ...(rest ? [{ ...rest, tab } as const] : []),
    ...(failed ? [{ text: `${failed} 个视频处理失败，需要重新上传`, tone: 'err', tab: 'failed' } as const] : []),
    ...(refused ? [{ text: `有 ${refused} 个未通过视频`, tone: 'err', tab: 'refused' } as const] : []),
  ]
}

export const tabOf = (v: KolVideo, p?: KolPost): Tab =>
  v.status === 3 ? 'live' : v.status === 6 ? 'refused' : v.status === 4 ? 'failed' : p?.sent_at && [2, 5].includes(v.status) ? 'waiting' : 'todo'

export const count = (p: KolPost) => Object.values(p.videos).reduce((sum, n) => sum + n)

// Whether there is something new that the KOL may send in, now or once nothing is missing.
export const unsent = (p: KolPost) => !p.sent_at && p.todo !== 'nothing'
// Files are on their way or being processed: the page has to read it again to see the end.
export const moving = (p: KolPost) => [1, 2].includes(latest(p).status) || p.videos.uploading + p.videos.processing > 0
