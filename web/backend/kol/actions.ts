import { onMounted, onUnmounted, ref } from 'vue'
import { ApiError, api, errorText } from '../shared/client'
import type { KolPost } from './types'

// What the KOL does with a post, in the list and on its page, and the line at the top that says what came of it. load:
// reads the page again, also after a failure, which often means that what is on the screen is out of date.
export function actions(load: () => Promise<unknown>) {
  const said = ref('')
  const error = ref('')
  const busy = ref(false) // no second click goes through until the page shows what the first one did
  // invalid: what to say when the post is no longer in the state that the button was for.
  async function act(what: () => Promise<unknown>, done = '', invalid = '') {
    said.value = error.value = ''
    busy.value = true
    let failed = ''
    try {
      await what()
      said.value = done
    } catch (e) {
      failed = invalid && e instanceof ApiError && e.code === 'INVALID_STATE' ? invalid : errorText(e)
    }
    await load()
    error.value ||= failed
    busy.value = false
  }
  const submit = (p: KolPost) => act(() => api('PUT', `/posts/${p.id}/sent`, { sent: true, from: p.version }), '已提交审核。', '没有提交：这条帖子刚有变化，请看一眼再提交。')
  const cancel = (p: KolPost) => act(() => api('PUT', `/posts/${p.id}/sent`, { sent: false }), '已取消送审。', '这条已经不在等审核了。')

  // Nobody tells a KOL about a verdict: it is there when he comes back to this page.
  const back = () => document.hidden || load()
  onMounted(() => document.addEventListener('visibilitychange', back))
  onUnmounted(() => document.removeEventListener('visibilitychange', back))
  return { said, error, busy, act, submit, cancel }
}
