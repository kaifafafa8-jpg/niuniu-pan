// The three kinds of posts. A resource post and a paid one have a folder; the paid one is bought, and its folder holds
// either films or pictures. A plain post has no folder.
export const kinds = { resource: '资源帖', plain: '普通帖', paid: '付费帖' }
export type Kind = keyof typeof kinds
export type Media = 'video' | 'picture' | null // null: no folder

// What is in a folder, in words.
export const thing = (media: Media) => (media === 'picture' ? '图片' : '视频')
export const some = (n: number, media: Media) => `${n} ${media === 'picture' ? '张图片' : '个视频'}`
