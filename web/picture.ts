// The pictures of all three web apps. The CDN holds every one of them encrypted (docs/contract.md, 图片加密), so an
// <img> cannot fetch it by itself: this downloads it, decrypts it and shows it.

// Takes an address of our API, `https://…/….bin#<key>`, and gives one this page can show, until URL.revokeObjectURL.
export async function decrypted(address: string, signal?: AbortSignal) {
  // The key stays here: only what stands before the # is asked for.
  const [file, key] = address.split('#')
  const res = await fetch(file, { signal })
  if (!res.ok) throw new Error(`picture: ${res.status}`)
  const sealed = await res.arrayBuffer()
  const bytes = Uint8Array.from(key.match(/../g)!, hex => parseInt(hex, 16))
  const aes = await crypto.subtle.importKey('raw', bytes, 'AES-GCM', false, ['decrypt'])
  const webp = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: sealed.slice(0, 12) }, aes, sealed.slice(12))
  return URL.createObjectURL(new Blob([webp], { type: 'image/webp' }))
}

// Stands in while there is no picture: an <img> without one shows the mark of a broken picture.
const nothing = URL.createObjectURL(new Blob(['<svg xmlns="http://www.w3.org/2000/svg"/>'], { type: 'image/svg+xml' }))

type Shown = HTMLImageElement | HTMLVideoElement
type Binding = { value?: string | null; oldValue?: string | null }

// The directive v-picture="address", for an <img> and for the poster of a <video>. A picture is downloaded once it is
// less than a screen away and let go once it is further: a list has no end, and what is decrypted stays in memory.
// scroller: what scrolls on these pages. Where a picture has none around it, that is the page itself.
export function pictures(scroller: string) {
  const watched = new WeakMap<Shown, () => void>()

  function watch(el: Shown, { value: address }: Binding) {
    if (!address) return
    const attribute = el instanceof HTMLVideoElement ? 'poster' : 'src'
    let loading = new AbortController()
    let url = ''
    const drop = () => {
      loading.abort()
      el.setAttribute(attribute, nothing)
      URL.revokeObjectURL(url)
      url = ''
    }
    drop()
    const observer = new IntersectionObserver(async changes => {
      drop()
      if (!changes.pop()!.isIntersecting) return
      const { signal } = (loading = new AbortController())
      // One that fails leaves its place empty, and is asked for again the next time it comes near.
      const loaded = await decrypted(address, signal).catch(() => '')
      if (signal.aborted) return URL.revokeObjectURL(loaded)
      if (loaded) el.setAttribute(attribute, (url = loaded))
    }, {
      root: el.closest(scroller),
      rootMargin: '100% 0px',
      // For the rows inside that scroll sideways. Older browsers and WebKit take no notice of it: there a picture of
      // a row is downloaded when its edge comes into sight.
      scrollMargin: '0px 100%',
    })
    observer.observe(el)
    watched.set(el, () => {
      observer.disconnect()
      observer.takeRecords() // WebKit still delivers what it has seen by now, which would start a download
      drop()
    })
  }
  const unwatch = (el: Shown) => watched.get(el)?.()

  return {
    mounted: watch,
    updated(el: Shown, binding: Binding) {
      if (binding.value === binding.oldValue) return
      unwatch(el)
      watch(el, binding)
    },
    unmounted: unwatch,
  }
}
