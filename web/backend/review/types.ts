// What a reviewer judges in one go: a post with the folder behind it, as the KOL sent it in last. change says what is
// different from the last time it was judged; it is null where there was no last time.
export type Item = {
  id: string
  version: string // of the content. A verdict names it, and is refused when the KOL has changed the post meanwhile.
  // new; new again: deleted and posted once more with the same folder; an edit of a post that is online; nothing but new
  // videos in the folder of one; turned down or taken down before, and sent in again.
  kind: 'new' | 'repost' | 'edit' | 'videos' | 'again'
  kol: { id: string; name: string; avatar_url: string | null }
  waiting_since: string
  publish_at: string | null // while it waits: the publish time it has once all of it passes
  live: { published_at: string; grade: number } | null // what users see now
  hidden: 'kol' | 'stopped' | null // online and yet not shown: by the KOL, or because the KOL was stopped with all posts
  saves: number // users who have the folder in their drive
  // The last verdict, if it was a no. undo: its id, as long as nothing has happened since and it can be taken back.
  rejected: { reason: string; at: string; by: string; undo: string | null } | null
  text: string
  text_before: string | null // only if it is different
  pictures: Picture[]
  film: Film | null
  folder: string
  videos: Video[]
  videos_gone: string[] // titles of those the KOL has deleted since the last verdict
}
export type Picture = { small_url: string; url: string; change: 'new' | 'gone' | 'same' | null }
export type Film = { url: string; poster_url: string | null; change: 'new' | 'same' | null }
export type Video = {
  id: string; title: string; duration_sec: number; cover_url: string | null; url: string
  change: 'new' | 'same' | null
  reason: string | null // turned down, and why
}

export const kinds = { new: '新帖', repost: '删掉重发', edit: '编辑', videos: '加视频', again: '重新提交' }

// grade 0 turns it down. videos: those turned down on their own, or (null) allowed again.
export type Verdict = { grade: number; reason?: string; videos: Record<string, string | null> }

// Keys 1 to 5; 6 is for words of one's own. The KOL reads them as they stand here.
export const reasons = ['侵权', '色情低俗', '有广告或联系方式', '内容和标题不符', '画质太差或放不出来']
