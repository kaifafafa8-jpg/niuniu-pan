// Preview only: what readers see of this KOL, beside the back office, so that the effect of editing and
// pinning can be watched. A plain copy of the look and the order of the KOL page of the 发现 tab, not that app.
addEventListener('DOMContentLoaded', () => {
  const css = `
    #home-toggle { position: fixed; right: 16px; bottom: 16px; z-index: 9; font-size: 12px; padding: 4px 10px; }
    #home { position: fixed; top: 16px; right: 16px; bottom: 56px; width: 360px; z-index: 8; overflow-y: auto; border: 1px solid var(--line); border-radius: 20px; background: var(--paper); box-shadow: 0 6px 24px rgba(31, 30, 29, .12); font-size: 15px; line-height: 1.5; }
    #home[hidden] { display: none; }
    @media (min-width: 1200px) { body.home { padding-right: 376px; } body.home .shell { zoom: .8; } } /* room for the table's buttons */
    @media (max-width: 720px) { #home { left: 0; right: 0; top: 0; width: auto; border-radius: 0; } }
    #home p { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
    #home .who { display: flex; gap: 12px; align-items: center; }
    #home .who img { width: 40px; height: 40px; border-radius: 50%; object-fit: cover; }
    #home .who b, #home .who small { display: block; }
    #home small { color: var(--muted); font-size: 13px; }
    #home .top { padding: 20px 16px 16px; border-bottom: 1px solid var(--line); display: grid; gap: 12px; }
    #home .top .who img { width: 72px; height: 72px; }
    #home .top .who b { font: 600 20px/1.3 var(--serif); }
    #home article { padding: 16px; border-bottom: 1px solid var(--line); display: grid; gap: 10px; }
    #home article > * { min-width: 0; }
    #home .strip { display: flex; gap: 8px; margin: 0 -16px; padding: 0 16px 6px; overflow-x: auto; scrollbar-width: thin; }
    #home .strip img { height: 200px; border-radius: 10px; }
    #home video { max-width: 100%; max-height: 260px; border-radius: 10px; }
    #home .wide { padding: 8px; border-radius: 8px; background: var(--ink); color: var(--paper); text-align: center; }
    #home .pinned { justify-self: start; }
    #home details { padding: 16px; color: var(--muted); font-size: 12px; }`
  // Builds one element; texts are set as text, never as HTML.
  const el = (tag, props = {}, ...children) => {
    const e = Object.assign(document.createElement(tag), props)
    e.append(...children)
    return e
  }
  const two = n => String(n).padStart(2, '0')
  function when(iso) {
    const t = new Date(iso), today = new Date().setHours(0, 0, 0, 0)
    const days = Math.round((today - new Date(iso).setHours(0, 0, 0, 0)) / 864e5)
    const day = ['今天', '昨天'][days] ?? `${t.getFullYear()}/${two(t.getMonth() + 1)}/${two(t.getDate())}`
    return `${day} ${two(t.getHours())}:${two(t.getMinutes())}`
  }
  const who = (me, line) => el('div', { className: 'who' }, el('img', { src: me.avatar_url, alt: '' }), el('div', {}, el('b', {}, me.name), el('small', {}, line)))

  const home = el('div', { id: 'home', hidden: true })
  const toggle = el('button', { id: 'home-toggle' })
  const label = () => (toggle.textContent = home.hidden ? '演示：看用户端的主页' : '收起用户端的主页')
  toggle.onclick = () => {
    home.hidden = !home.hidden
    document.body.classList.toggle('home', !home.hidden)
    label()
  }
  label()

  let shown = ''
  function draw() {
    const { me, posts } = window.__DEMO_DB__
    const out = posts.filter(p => p.status === 5).sort((a, b) => b.pinned_at - a.pinned_at || b.published_at.localeCompare(a.published_at) || b.id - a.id)
    const now = JSON.stringify([me.name, me.bio, me.avatar_url.length, out.map(p => [p.id, p.pinned_at, p.published_at])]) // every edit changes the time
    if (now === shown) return
    shown = now
    home.replaceChildren(
      el('div', { className: 'top' }, who(me, `${(me.fans / 1e4).toFixed(1)}万 粉丝`), el('p', {}, me.bio), el('div', { className: 'wide' }, '关注')),
      ...out.map(p => el('article', {},
        ...(p.pinned ? [el('span', { className: 'tag pin pinned' }, '置顶')] : []),
        who(me, when(p.published_at)),
        ...(p.text ? [el('p', {}, p.text)] : []),
        ...(p.media_type === 1 ? [el('div', { className: 'strip' }, ...p.image_urls.map(src => el('img', { src, alt: '' })))] : []),
        ...(p.media_type === 2 ? [el('video', { src: p.video_url, muted: true, loop: true, autoplay: true, playsInline: true })] : []),
        el('div', { className: 'wide' }, '获得资源'))),
      el('details', {}, el('summary', {}, '照片出处（CC BY 2.0，有裁切和缩小）'),
        ...window.__DEMO_CREDITS__.map(c => el('div', {}, el('a', { href: c.page, target: '_blank', rel: 'noreferrer' }, c.author)))))
  }
  draw()
  setInterval(draw, 300)
  document.head.append(el('style', {}, css))
  document.body.append(home, toggle)
})
