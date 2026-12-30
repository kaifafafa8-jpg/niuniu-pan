import { onMounted, onUnmounted, ref, watch } from 'vue'
import { sure } from '../shared/Ask.vue'
import { ApiError, api, errorText, remove as del } from '../shared/client'
import { some } from '../shared/kinds'
import { cancel as stop } from '../shared/upload'
import type { KolPost } from './types'

// Nobody tells a KOL about a verdict: it is there when he comes back to this page.
export function onBack(load: () => unknown) {
  const back = () => document.hidden || load()
  onMounted(() => document.addEventListener('visibilitychange', back))
  onUnmounted(() => document.removeEventListener('visibilitychange', back))
}

// What the KOL does with a post, in the list and on its page, and the line at the top that says what came of it. load:
// reads the page again, also after a failure, which often means that what is on the screen is out of date. sent: once this is
// different, by a verdict or because the only new video could not be processed, 已提交审核 is no longer so.
export function actions(load: () => Promise<unknown>, sent: () => unknown) {
  const said = ref('')
  const error = ref('')
  watch(sent, () => (said.value = ''), { flush: 'sync' })
  const busy = ref(false) // no second click goes through until the page shows what the first one did
  // invalid: what to say when the post is no longer in the state that the button was for. after: what to do once it is done.
  async function act(what: () => Promise<unknown>, done = '', invalid = '', after: () => unknown = load) {
    said.value = error.value = ''
    busy.value = true
    let failed = ''
    try {
      await what()
    } catch (e) {
      failed = invalid && e instanceof ApiError && e.code === 'INVALID_STATE' ? invalid : errorText(e)
    }
    await (failed ? load : after)()
    if (failed) error.value = failed
    else said.value = done // now that the page shows it, see sent
    busy.value = false
  }
  const submit = (p: KolPost) => act(() => api('PUT', `/posts/${p.id}/sent`, { sent: true, from: p.version }), '已提交审核。', '没有提交：这条帖子刚有变化，请看一眼再提交。')
  const cancel = (p: KolPost) => act(() => api('PUT', `/posts/${p.id}/sent`, { sent: false }), '这条帖子不在等审核了。') // cancelled, or judged a moment before
  const setHidden = (p: KolPost, hidden: boolean) => act(() => api('PUT', `/posts/${p.id}/hidden`, { hidden }))
  const setPinned = (p: KolPost, pinned: boolean) => act(() => api('PUT', `/posts/${p.id}/pinned`, { pinned }))
  async function remove(p: KolPost, after?: () => unknown) {
    const n = Object.values(p.videos).reduce((sum, n) => sum + n)
    const with_it = p.media ? `文件夹“${p.folder_name}”${n ? `和里面的 ${some(n, p.media)}` : ''}会一起删除，` : ''
    if (!(await sure('删除这条帖子？', `${with_it}不能恢复。`, '删除', true))) return
    await act(() => {
      stop(`post:${p.version}:`) // first: the answer to the delete may get lost
      stop(`video:${p.id}:`)
      return del(`/posts/${p.id}`)
    }, '已删除。', '没有删除：这条帖子刚有变化。', after)
  }

  onBack(load)
  return { said, error, busy, act, submit, cancel, setHidden, setPinned, remove }
}
