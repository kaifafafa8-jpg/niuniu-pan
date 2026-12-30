import type { Kind, Media } from '../shared/kinds'

export type Me = {
  id: string; account: string; name: string; bio: string; avatar_url: string | null; fans_base: number; fans: number
  find: string // where 发现 is now, https://find.example
}

// One file of a folder. picture_url: it is a picture and no video. status: 1 uploading, 2 processing, 3 passed, 4 failed,
// 5 not judged yet, 6 refused by a reviewer, and reason says why.
export type KolVideo = {
  id: string; title: string; duration_sec: number | null; cover_url: string | null; picture_url: string | null; status: number; size_bytes: number
  created_at: string; reason: string | null
}

export const lists = { draft: '草稿', waiting: '待审核', rejected: '未通过', published: '已发布', hidden: '已隐藏' }
export type List = keyof typeof lists
export type Counts = Record<List, { count: number; red: boolean }>
// The files of a post, on its page.
export const tabs = { live: '已通过', todo: '待提交', waiting: '待审核', refused: '未通过', failed: '处理失败' }
export type Tab = keyof typeof tabs

// What the KOL wrote, as saved once. status: 1 its files are being uploaded, 2 processed, 3 one is broken, 4 all there.
// null in the place of a file: it has not arrived.
export type Version = {
  status: number; text: string; media_type: number
  image_urls: (string | null)[]; image_small_urls: (string | null)[]; video_url: string | null
}
// A post with its folder. folder_name: '' for a plain post. cover_url: what stands for the folder in 网盘 now, whoever chose it. price: whole yuan, of a paid post.
export type KolPost = {
  id: string; kind: Kind; media: Media; folder_name: string; cover_url: string | null; price: number | null; list: List
  grade: number | null // null: never online
  live: Version | null // null: never online
  draft: Version | null // saved since, or the first one
  version: string // of what was saved last. Saving and sending in name it: nobody sends in what is not on the screen
  reason: string | null; down_reason: string | null
  sent_at: string | null // waits for a reviewer since then
  // The server's four answers to: can it be sent in, and can it be judged.
  uploading: boolean; own_failed: boolean; processing: boolean; nothing: boolean
  hidden: boolean; pinned: boolean; saved_at: string; published_at: string | null
  videos: { uploading: number; processing: number; failed: number; fresh: number; live: number; refused: number }
}
export const latest = (p: KolPost) => (p.draft ?? p.live)!

// What a price may be: the end of it guards against a slip of the finger.
export const isPrice = (text: string) => /^[1-9]\d{0,3}$/.test(text.trim())
export const PRICE_RULE = '金额是 1 到 9999 的整数'
