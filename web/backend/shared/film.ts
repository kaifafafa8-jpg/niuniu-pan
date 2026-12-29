import { getToken } from './client'

// Plays a video of a folder, whose playlist is on our own API, or the film of a post, which is one file on the CDN.
// Answers how to stop: a film that is only taken off the page goes on downloading.
export function play(video: HTMLVideoElement, url: string, broken: () => void) {
  let gone = false
  let stop = () => (video.removeAttribute('src'), video.load())
  // With the sound on, a browser may refuse to start by itself: then it waits for a click.
  const start = () => void video.play().catch(() => {})
  if (url.startsWith('/')) {
    // Fetched when the first video is played: it is larger than all the rest of a back office.
    import('hls.js/light').then(({ default: Hls }) => {
      if (gone) return
      const hls = new Hls({
        // The playlist and the key are for whoever is logged in. The segments are on the CDN, which must never see the token.
        xhrSetup(xhr, address) {
          if (new URL(address, location.href).origin === location.origin) xhr.setRequestHeader('Authorization', `Bearer ${getToken()}`)
        },
      })
      stop = () => hls.destroy()
      hls.on(Hls.Events.ERROR, (_, e) => e.fatal && broken())
      hls.loadSource(url)
      hls.attachMedia(video)
      start()
    }, broken)
  } else {
    video.src = url
    start()
  }
  return () => {
    gone = true
    stop()
  }
}
