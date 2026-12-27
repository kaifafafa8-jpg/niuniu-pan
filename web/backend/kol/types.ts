export type Me = {
  id: string; account: string; name: string; bio: string; avatar_url: string | null; fans_base: number; fans: number
}

export type Folder = { id: string; name: string; post_id: string | null; created_at: string }

// reason: why a reviewer turned it down, only in status 6.
export type KolVideo = {
  id: string; title: string; duration_sec: number | null; cover_url: string | null; status: number; size_bytes: number
  created_at: string; reason: string | null
}
export const videoStatus: Record<number, string> = { 1: '上传中', 2: '转码中', 3: '可播放', 4: '失败', 5: '待审核', 6: '不通过' }

export type KolPost = {
  id: string; text: string; media_type: number; image_small_urls: string[]; video_url: string | null
  folder: { id: string; name: string }; published_at: string | null; pinned: boolean; status: number
  // The last edit, while its new files are uploaded (1), processed (2) or reviewed (4), or after they failed (3) or were
  // turned down (7). Until it has passed, everything above is the version readers still see.
  edit_status: number | null
  // Why a reviewer turned down the post (status 7) or its last edit (edit_status 7).
  reason: string | null
}
// 2 lasts until the videos of the folder are transcoded too: a post is reviewed together with them.
export const postStatus: Record<number, string> = { 1: '上传中', 2: '处理中', 3: '失败', 4: '待审核', 5: '已发布', 6: '已隐藏', 7: '不通过' }
