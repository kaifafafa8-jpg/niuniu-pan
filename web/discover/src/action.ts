import { isOwned, type Post } from './api'
import { openKol } from './router'
import { overlay, send } from './shell'

// The button of a post, the same under it in the list and in both viewers. Its look says what a tap does: get gives the
// user something, pay asks for money, and go only leads to another page. The promise settles when the user is back from
// what it opened. own: on the KOL's own page, where a plain post has nowhere to lead.
export type Action = { text: string; look: 'get' | 'pay' | 'go'; go: () => Promise<void> }
export function action(post: Post, own?: boolean): Action | null {
  if (post.kind === 'plain') return own ? null : { text: '进入主页', look: 'go', go: async () => openKol(post.kol) }
  const paid = post.kind === 'paid'
  if (isOwned(post)) return { text: '查看资源', look: 'go', go: async () => send({ type: 'view', folder_id: post.id, kol_id: paid ? post.kol.id : undefined }) }
  return paid ? { text: '购买资源', look: 'pay', go: () => overlay('buy', post.id) } : { text: '获取资源', look: 'get', go: () => overlay('save', post.id) }
}
