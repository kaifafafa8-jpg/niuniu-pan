// What a reviewer judges in one go: a folder, that is its post and its videos, as the KOL sent it in last. What is different
// from the last time it was judged says change; it is null where there was no last time.
export type Item = {
  id: string // of the folder: an edit gives the post another one
  version: string // of the content. A verdict names it, and is refused when the KOL has changed something meanwhile.
  // Nothing waits for a verdict: null. new; new again: deleted and posted once more with the same folder; an edit of a post
  // that is online; nothing but new videos in the folder of one; turned down or taken down before, and sent in again.
  kind: 'new' | 'repost' | 'edit' | 'videos' | 'again' | null
  kol: { id: string; name: string; avatar_url: string | null }
  waiting_since: string | null
  publish_at: string | null // not online: the publish time it has once all of it passes
  status: number | null // of the post that has this folder, as in the table posts; 7: turned down, null: there is none
  live: { published_at: string; grade: number } | null // what users see now
  hidden: 'kol' | 'stopped' | null // online and yet not shown: by the KOL, or because the KOL was stopped with all posts
  saves: number // users who have the folder in their drive
  rejected: { reason: string; at: string; by: string } | null // the last verdict, if it was a no
  again: boolean // what was turned down last can be put back into the queue as it is
  text: string | null // null as status is
  text_before: string | null // only if it is different
  pictures: Picture[]
  pictures_gone: number // of the last time, no longer there
  film: Film | null
  folder: string
  videos: Video[]
  videos_gone: string[] // titles of those the KOL has deleted since the last verdict
}
type Change = 'new' | 'same' | null
export type Picture = { small_url: string; url: string; change: Change }
type Film = { url: string; poster_url: string | null; change: Change }
export type Video = {
  id: string; title: string; duration_sec: number; cover_url: string | null; change: Change
  reason: string | null // turned down, and why
}

export const kinds = { new: '新帖', repost: '删掉重发', edit: '编辑', videos: '加视频', again: '重新提交' }

// grade 0 turns it down. videos: those turned down on their own, or (null) allowed again.
export type Verdict = { grade: number; reason?: string; videos: Record<string, string | null> }

// Keys 1 to 5; 6 is for words of one's own. The KOL reads them as they stand here.
export const reasons = ['侵权', '色情低俗', '有广告或联系方式', '内容和标题不符', '画质太差或放不出来']
