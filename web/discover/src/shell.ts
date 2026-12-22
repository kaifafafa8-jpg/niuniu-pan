import { ref } from 'vue'

// This page runs in an iframe of the shell, on another domain. These messages are all that crosses the
// border: the shell gives a token that can only follow, and the page never touches the drive API.
const SHELL: string = import.meta.env.VITE_SHELL_ORIGIN

type Message =
  | { type: 'ready' }
  // The shell opens its save sheet for this folder.
  | { type: 'save'; folder_id: string }
  // A page that covers the tab bar is open (KOL page, picture, video), or was closed.
  | { type: 'cover'; on: boolean }
export const send = (m: Message) => parent.postMessage(m, SHELL)

// Empty until the shell answers ready. It can come again with another user's token.
export const token = ref('')
addEventListener('message', e => {
  if (e.origin === SHELL && e.source === parent && e.data?.type === 'auth') token.value = String(e.data.discover_token)
})
