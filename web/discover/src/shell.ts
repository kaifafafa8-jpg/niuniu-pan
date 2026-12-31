import { ref } from 'vue'

// This page runs in an iframe of the shell, on another domain. These messages are all that crosses the
// border: the shell gives a token that is good only for follows, and the page never touches the drive API.
// The shell is whoever shows this page: frame-ancestors lets in our own domains only, and they change. There is none
// when the page was opened by itself, or the browser does not tell.
const shell = location.ancestorOrigins?.[0]
const known = !!shell && shell !== 'null'

type Message =
  | { type: 'ready' }
  // The shell opens its save sheet, or the one for paying, for this folder.
  | { type: 'save' | 'buy'; folder_id: string }
  // The shell shows this folder in 网盘: under 已保存, or with a KOL under what was bought from him.
  | { type: 'view'; folder_id: string; kol_id?: string }
  // A page that covers the tab bar is open (KOL page, picture, video), or was closed.
  | { type: 'cover'; on: boolean }
export const send = (m: Message) => { if (known) parent.postMessage(m, shell) }
export const receive = (type: string, then: (data: any) => void) =>
  addEventListener('message', e => known && e.origin === shell && e.source === parent && e.data?.type === type && then(e.data))

// Empty until the shell answers ready. One user for the life of this page: a change of session rebuilds
// the shell's page, and this one with it.
export const token = ref('')
receive('auth', data => (token.value = String(data.discover_token)))

// 获取资源 and 购买资源. The sheet lies over this page; the promise settles when it has closed and the user is still here.
const closed: (() => void)[] = []
export const overlay = (type: 'save' | 'buy', id: string) => new Promise<void>(done => {
  closed.push(done)
  send({ type, folder_id: id })
})
receive('resume', () => closed.splice(0).forEach(done => done()))
