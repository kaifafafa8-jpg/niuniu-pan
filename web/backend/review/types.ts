import type { Kind, Media } from '../shared/kinds'

// A post and its folder, as a reviewer sees them. Both have the one id.
export type Item = {
  id: string
  kind: Kind; media: Media
  price: number | null // whole yuan, of a paid post
  day: { date: string; n: Tally } | null // what the KOL has posted on the day of this post. null: a draft, on no day yet
  kol: { id: string; name: string; avatar_url: string | null }
  folder: string
  cover_url: string | null // of the folder, in 网盘
  online: boolean
  grade: number | null // null: was never online
  published_at: string | null
  down_reason: string | null
  hidden: 'kol' | 'stopped' | null // by the KOL himself, or because he was stopped with all his posts
  saves: number // users who have the folder in their drive: saved, or bought
  waiting_since: string | null // sent in then, and waits for a verdict
  text: string
  pictures: Picture[]
  film: Film | null
  videos: Video[]
  // At the desk only, where all of it is what the KOL sent in, compared with the last verdict.
  stamp: string | null // of what was sent in. A verdict names it, and is refused when something has changed meanwhile.
  label: keyof typeof labels | null
  rejected: Refusal | null // the last verdict, if it was a no
  text_before: string | null // only if it is different
  pictures_gone: number // of the last time, no longer there
  films_gone: number
  videos_gone: string[] // titles of those the KOL has deleted since
  // Elsewhere only, where all of it is what passed last: the last verdict from the desk, if it was a no, and whether it can
  // be taken back.
  refusal: (Refusal & { id: string; undo: 'yes' | keyof typeof noUndo }) | null
}
// Of each kind how many posts, and of these how many were refused, 顶级, 人上人 and NPC. What waits for its verdict is in the
// first number only.
export type Tally = Record<Kind, number[]>
type Refusal = { reason: string; at: string; by: string }
type Change = 'new' | 'same' | null // null: there is nothing to compare it with
export type Picture = { small_url: string | null; url: string | null; change: Change }
type Film = { url: string; poster_url: string | null; change: Change }
export type Video = {
  id: string; title: string
  status: 3 | 5 | 6 // passed, not judged yet, refused
  duration_sec: number; cover_url: string | null; change: Change
  picture_url: string | null // it is a picture, and no video
  reason: string | null // refused, and why
}

export const labels = { new: '新帖', again: '重新提交', change: '修改' }
export const noUndo = { undone: '已撤回过', waiting: '已重新提交，在队列里', changed: 'KOL 已改动内容，或已下架/恢复' }

// grade 0 refuses it. videos: those refused on their own, whatever becomes of the post.
export type Verdict = { grade: number; reason?: string; videos: Record<string, string> }

// Keys 1 to 5; 6 is for words of one's own. The KOL reads them as they stand here.
export const reasons = ['侵权', '色情低俗', '有广告或联系方式', '内容和标题不符', '画质太差或放不出来']
