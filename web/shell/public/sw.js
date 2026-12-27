// Keeps the shell on the phone (contract: 离线网页): the page and the files it is made of, never an answer of the API.
// A blocked domain often neither answers nor refuses, so the kept page comes first and the network is asked behind it.
// What it brings is for the next time.
const CACHE = 'shell'

async function refresh() {
  const page = await fetch('/', { redirect: 'error' }) // a browser does not open a kept page that was redirected
  const files = Array.from((await page.clone().text()).matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g), m => m[1])
  if (!page.ok || !files.length) throw new Error('not the shell')
  const cache = await caches.open(CACHE)
  // The page goes in last: it is never here without its files.
  await Promise.all(files.map(async f => (await cache.match(f)) ?? cache.add(f)))
  await cache.put('/', page)
  for (const { url } of await cache.keys()) if (!['/', ...files].includes(new URL(url).pathname)) await cache.delete(url)
}

// One after the other. Two at a time, on either side of a deployment, would clear away each other's files.
let last = Promise.resolve()
const next = () => (last = last.then(refresh, refresh))

addEventListener('install', e => e.waitUntil(next()))
addEventListener('fetch', e => {
  const { origin, pathname } = new URL(e.request.url)
  const page = e.request.mode === 'navigate' && pathname === '/'
  if (origin !== location.origin || !(page || pathname.startsWith('/assets/'))) return
  e.respondWith(caches.match(pathname).then(kept => kept ?? fetch(e.request)))
  if (page) e.waitUntil(next().catch(() => {}))
})
