import { bought, type Post } from './api'
import { openKol } from './router'
import { overlay, send } from './shell'

export const isBought = (post: Post) => post.bought || bought.value.has(post.id)

// The button of a post, the same under it in the list and in both viewers. The promise settles when the user is back from
// what it opened. own: on the KOL's own page, where a plain post has nowhere to lead.
export function action(post: Post, own?: boolean): { text: string; go: () => Promise<void> } | null {
  if (post.kind === 'resource') return { text: '获得资源', go: () => overlay('save', post.id) }
  if (post.kind === 'plain') return own ? null : { text: '进入主页', go: async () => openKol(post.kol) }
  if (!isBought(post)) return { text: '购买资源', go: () => overlay('buy', post.id) }
  return { text: '查看资源', go: async () => send({ type: 'view', folder_id: post.id, kol_id: post.kol.id }) }
}
