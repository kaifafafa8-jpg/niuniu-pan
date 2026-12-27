// A Vite plugin for the previews of web/backend and web/shell. Their pictures are inside the file, as they are: nothing to
// decrypt, everything else is the real picture.ts.
export default {
  name: 'preview-picture', enforce: 'pre',
  transform(code, id) {
    if (!id.endsWith('/web/picture.ts')) return
    return code.replace('export async function decrypted', 'async function _')
      + 'export const decrypted = async (url: string, _?: AbortSignal) => URL.createObjectURL(await (await fetch(url)).blob())'
  },
}
