import PhotoSwipe from 'photoswipe'
import 'photoswipe/style.css'
import { shallowRef, watch, watchEffect } from 'vue'
import { decrypted } from '../../picture'
import { router } from './router'
import { action } from './action'
import type { Post } from './api'

// A picture or a video over the whole screen. Each is one history entry: the phone's back key, the
// swipe back and ✕ all close it and leave the feed where it was.
const isOpen = () => router.currentRoute.value.query.view !== undefined
const open = () => router.push({ query: { view: 1 } })
export const close = () => isOpen() && router.back()

// own: on the page of the KOL.
export const video = shallowRef<{ post: Post; at: number; own?: boolean } | null>(null)
export function openVideo(post: Post, at: number, own?: boolean) {
  video.value = { post, at, own }
  open()
}

// PhotoSwipe does the gestures: swipe, pinch, double tap, pull down to close.
let pictures: PhotoSwipe | null = null
export function openImages(post: Post, index: number, strip: HTMLElement, own?: boolean) {
  const button = () => action(post, own)
  const thumb = (i: number) => strip.children[i] as HTMLImageElement
  const p = (pictures = new PhotoSwipe({
    dataSource: post.media_sizes.map(({ width, height }) => ({ type: 'image', width, height })),
    index,
    bgOpacity: 1,
    zoom: false,
    tapAction: 'close',
    // The ground under the button, kept free of the picture. Not on a phone held sideways, where it would take a quarter of
    // the height.
    paddingFn: ({ y }) => ({ top: 0, bottom: y > 480 && button() ? 92 : 0, left: 0, right: 0 }),
    // A long screenshot opens at the width of the screen and scrolls; whole, it would be a thin line.
    initialZoomLevel: z => (z.elementSize!.y / z.elementSize!.x > 2.6 ? z.fill : z.fit),
    closeSVG: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18" /></svg>',
    closeTitle: '关闭', arrowPrevTitle: '上一张', arrowNextTitle: '下一张', errorMsg: '图片加载失败',
  }))
  p.addFilter('thumbEl', (_, __, i) => thumb(i))
  // It opens out of the small picture in the feed.
  p.addFilter('placeholderSrc', (_, { index }) => thumb(index).src)
  // Every slide shows its small picture until the large one is there. Most small ones come from the browser's cache.
  p.on('contentLoadImage', e => {
    e.preventDefault()
    const { content } = e, { index } = content, img = content.element as HTMLImageElement
    let done = false
    const show = (url: string) => {
      img.src = url
      // Of a small one that the large one overtook too: this then runs for both. And not img.onload, which PhotoSwipe
      // takes away when it closes.
      img.addEventListener('load', () => {
        URL.revokeObjectURL(url)
        if (done) content.onLoaded()
      }, { once: true })
    }
    content.state = 'loading'
    img.alt = ''
    img.src = thumb(index).src
    const small = decrypted(post.image_small_urls[index]).then(url => (done ? URL.revokeObjectURL(url) : show(url), true), () => false)
    decrypted(post.image_urls[index]).then(url => (done = true, show(url)),
      // A small picture is better than none.
      async () => ((await small) ? content.onLoaded() : content.onError()))
  })
  p.on('uiRegister', () => button() && p.ui!.registerElement({
    name: 'get', appendTo: 'root', isButton: true, onClick: () => void button()!.go(),
    // It may be saved or bought while it is open here.
    onInit: el => p.on('destroy', watchEffect(() => {
      const { text, look } = button()!
      el.textContent = text
      el.dataset.look = look
    })),
  }))
  p.on('initialZoomPan', ({ slide }) => {
    if (slide.bounds.center.y < 0) slide.pan.y = slide.bounds.min.y
  })
  p.on('close', () => {
    // It shrinks back into the feed, so the picture being looked at has to be in sight there.
    thumb(p.currIndex).scrollIntoView({ block: 'nearest', inline: 'center' })
    pictures = null
    close()
  })
  // While it is opening PhotoSwipe does not listen to close(), and the back key may have come by then.
  p.on('openingAnimationEnd', () => isOpen() || p.close())
  // The page of the history first: with the phone's animations off, opening ends inside init().
  open().then(() => p.init())
}

watch(() => router.currentRoute.value.query.view, () => {
  if (isOpen()) {
    // Reached with the forward key: nothing is open any more to show.
    if (!video.value && !pictures) router.back()
    return
  }
  video.value = null
  pictures?.close()
})
