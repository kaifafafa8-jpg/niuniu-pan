// hls.js ships types for its full build only. The light build has the same API without subtitles,
// alternate audio and DRM, none of which the player uses, and is 70KB smaller after gzip.
declare module 'hls.js/light' {
  export * from 'hls.js'
  export { default } from 'hls.js'
}
