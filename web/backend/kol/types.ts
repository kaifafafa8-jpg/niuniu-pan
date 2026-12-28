export type Me = {
  id: string; account: string; name: string; bio: string; avatar_url: string | null; fans_base: number; fans: number
  find: string // where 发现 is now, https://find.example
}

// reason: why a reviewer turned it down, only in status 6.
export type KolVideo = {
  id: string; title: string; duration_sec: number | null; cover_url: string | null; status: number; size_bytes: number
  created_at: string; reason: string | null
}

export const lists = { draft: '草稿', waiting: '待审核', rejected: '未通过', published: '已发布', hidden: '已隐藏' }
export type List = keyof typeof lists
export type Counts = Record<List, number> & { draft_alert: boolean; waiting_alert: boolean; published_alert: boolean; hidden_alert: boolean }
// The videos of a folder, on its page.
export const tabs = { live: '已发布', todo: '待提交', waiting: '待审核', refused: '未通过', failed: '处理失败' }
export type Tab = keyof typeof tabs

// One content of a post. status: 1 its files are being uploaded, 2 processed, 3 failed, 4 all there, 5 online, 6 online
// and hidden, 7 turned down, and why. null in the place of a file: it has not arrived.
type Content = {
  status: number; reason: string | null; text: string; media_type: number
  image_urls: (string | null)[]; image_small_urls: (string | null)[]; video_url: string | null
}
// A post with its folder. What stands in Content is what a reviewer judged last, which is what users see of a post that is
// online; draft is what the KOL has saved since.
export type KolPost = Content & {
  id: string // of the folder: every save gives the post another one
  folder_name: string
  list: List
  version: string // of what was saved last. Saving and sending in name it: nobody sends in what is not on the screen.
  draft: Content | null
  sent_at: string | null // waits for a reviewer since then. null when it does not: never sent in, judged, or nothing left to judge.
  saved_at: string
  published_at: string | null
  pinned: boolean
  was_live: boolean // online at some time, now or before
  videos: { uploading: number; processing: number; failed: number; fresh: number; live: number; refused: number }
  // Why it cannot be sent in; null: it can.
  todo: 'media' | 'video_uploading' | 'nothing' | 'no_video' | null
}
export const latest = (p: KolPost): Content => p.draft ?? p
