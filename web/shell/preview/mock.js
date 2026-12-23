// Preview only, never in the production build: an in-memory stand-in for the drive API, a demo clip
// and a small panel to switch the states the user has to see. build.mjs puts this before the app.
// window.__DEMO_MEDIA__ (set by build.mjs) holds the clip as base64: ts segments for hls.js, mp4 files
// for the iPhone's own player. window.__DEMO_DISCOVER__ is the whole 发现 page, posts.js has its posts.
(function () {
  const media = window.__DEMO_MEDIA__
  const now = Date.now()
  const iso = ms => new Date(ms).toISOString().replace(/\.\d+Z$/, 'Z')
  const blobUrl = (b64, type) => URL.createObjectURL(new Blob([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], { type }))
  const segments = media.segments.map(s => blobUrl(s, 'video/mp2t'))
  const fullMp4 = blobUrl(media.full, 'video/mp4')
  const broken = blobUrl('', 'video/mp2t')
  URL.revokeObjectURL(broken) // a link that fails like an expired CDN signature

  let id = 1000
  const kol = (name) => ({ id: String(++id), name, avatar_url: null })
  // Whether it has a cover; which photo that is, its folder decides.
  const video = (title, duration_sec, covered, ago = 60 * 864e5) => ({ id: String(++id), title, duration_sec, cover_url: covered, ready_at: iso(now - ago) })
  const illustrate = (videos, photos) => videos.map((v, i) => ({ ...v, cover_url: v.cover_url ? photos[i % photos.length] : null }))
  const range = (n, f) => Array.from({ length: n }, (_, i) => f(i + 1))

  const folders = [
    {
      name: '唐朝诡事录 第一季', kol: kol('剧场放映员'), days: 1,
      videos: [
        video('预告片.mp4', 132, true),
        ...range(12, i => video(`唐朝诡事录第${i}集.mp4`, 2600 + ((i * 97) % 300), i % 3 !== 0)),
        video('花絮.mp4', 486, false),
      ],
    },
    {
      name: '（演示）播放的几种情况', kol: kol('牛牛网盘'), days: 0.1,
      videos: [
        video('（演示）正常播放.mp4', 720, true),
        video('（演示）播到 30 秒断网：卡几秒后提示播放失败，点重试从断处继续.mp4', 720, true),
        video('（演示）作者已删除这个视频.mp4', 720, false),
      ],
    },
    { name: '健身入门 30 天', kol: kol('阿杰健身'), days: 3, pinned: true, videos: range(30, i => video(`Day ${i} ${['热身与拉伸', '核心训练', '有氧燃脂', '上肢力量', '下肢力量'][i % 5]}.mp4`, 600 + i * 17, false)) },
    { name: 'Excel 实战技巧', kol: kol('表格老王'), days: 6, videos: range(8, i => video(`第${i}课 ${['快捷键', '数据透视表', 'VLOOKUP', '条件格式', '图表', '宏', '函数嵌套', '打印设置'][i - 1]}.mp4`, 900 + i * 60, i < 4)) },
    { name: '100 部经典电影解说', kol: kol('深夜影院'), days: 9, videos: [video('《肖申克的救赎》解说.mp4', 3725, true), video('《活着》解说.mp4', 2280, true), video('《海上钢琴师》解说.mp4', 1985, false), video('《教父》三部曲合集解说.mp4', 7322, true, 3600e3)] },
    { name: '深海纪录片解说', kol: kol('晨曦的放映室'), days: 14, videos: range(4, i => video(`第${'一二三四'[i - 1]}集 ${['光照不到的地方', '发光的鱼', '鲸落', '热泉'][i - 1]}.mp4`, 1700 + i * 40, true)) },
    {
      name: '一个名字特别特别长的文件夹，用来看一行放不下时末尾的省略效果', kol: kol('测试作者'), days: 20,
      videos: [video('一个特别特别长的视频标题，用来看标题最多显示两行、超出的部分用省略号结束的效果是否正常，以及换行的位置.mp4', 75, false), video('short.mp4', 12, false)],
    },
    { name: '新番预告（作者还没上传视频）', kol: kol('番剧君'), days: 25, videos: [] },
    { name: '（演示）作者已删除的文件夹', kol: kol('已注销作者'), days: 30, videos: range(6, i => video(`第${i}集.mp4`, 1200, false)), gone: true },
  ]
  const { kols, posts } = window.__DEMO_POSTS__
  const db = {
    saves: folders.map((f, i) => {
      const { covers = ['cow12'] } = kols.find(k => k.name === f.kol.name) || {}
      return {
        folder_id: String(500 + i), name: f.name, kol: f.kol, saved_at: iso(now - f.days * 864e5), seen_at: iso(now - f.days * 864e5), gone: f.gone,
        pinned: !!f.pinned,
        videos: illustrate(f.videos, covers.map(key => media.photos[key].url)),
      }
    }),
    playedFlaky: false,
  }
  const cases = db.saves[1]
  const flaky = cases.videos[1].id
  const goneVideo = cases.videos[2].id

  const flags = window.__DEMO_FLAGS__ = { member: true, empty: false, offline: false, limited: false, kicked: false, reset: false, banned: false }

  // The folders behind the posts of 发现: the ones in the drive already, and the rest made up here.
  const drive = db.saves.slice()
  const shared = new Map(posts.map(({ raw, json }) => {
    const kept = raw.saved !== undefined && drive[raw.saved]
    if (kept) kept.kol = json.kol
    const { n, sec, covered } = raw.folder
    return [json.folder.id, kept || {
      folder_id: json.folder.id, name: json.folder.name, kol: json.kol, hidden: raw.hidden, flaky: raw.flaky, pinned: false,
      videos: illustrate(range(n, i => video(`第${i}${raw.unit}.mp4`, sec + ((i * 97) % 400), covered)), raw.covers),
    }]
  }))

  const me = () => ({ id: '10086', is_member: flags.member, member_expires_at: flags.member ? iso(now + 23 * 864e5) : null, member_days_left: flags.member ? 23 : 0, discover_token: 'mock' })
  const json = (status, body) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  const err = (status, code) => json(status, { error: { code, message: code } })
  const updated = f => f.videos.some(v => v.ready_at > f.seen_at)
  const saved = f => ({ folder_id: f.folder_id, name: f.name, kol: f.kol, saved_at: f.saved_at, video_count: f.videos.length, pinned: f.pinned, has_update: updated(f), seen_at: f.seen_at })

  // Plays the same 12 min clip for every video. hls.js gets a playlist of blob segments; the iPhone player
  // (no MediaSource) gets an mp4 instead.
  function playUrl(vid) {
    const first = vid === flaky && !db.playedFlaky
    if (vid === flaky) db.playedFlaky = true
    if (!('MediaSource' in window)) return first ? broken : fullMp4
    const segs = segments.map((u, i) => (first && i === 3 ? broken : u))
    const m3u8 = ['#EXTM3U', '#EXT-X-VERSION:3', '#EXT-X-TARGETDURATION:10', '#EXT-X-PLAYLIST-TYPE:VOD', ...segs.flatMap(u => ['#EXTINF:10.0,', u]), '#EXT-X-ENDLIST'].join('\n')
    return URL.createObjectURL(new Blob([m3u8], { type: 'application/vnd.apple.mpegurl' }))
  }

  const realFetch = window.fetch.bind(window)
  window.fetch = async (input, init = {}) => {
    const url = typeof input === 'string' ? input : input.url
    if (!url.startsWith('/api/v1/')) return realFetch(input, init)
    await new Promise(r => setTimeout(r, 250))
    if (flags.offline) throw new TypeError('Failed to fetch')
    if (flags.limited) return err(429, 'RATE_LIMITED')
    const path = url.slice('/api/v1'.length).split('?')[0]
    const m = init.method || 'GET'
    let x
    if (path === '/users' && m === 'POST') return json(201, { recovery_code: '7K3QM9XD2HTWB4NP', session_token: 'mock-token', me: me() })
    if (path === '/sessions' && m === 'POST') {
      if (flags.banned) return err(403, 'USER_BANNED')
      if (flags.reset) return err(401, 'UNAUTHENTICATED')
      flags.kicked = false
      panel.render()
      return json(200, { session_token: 'mock-token-2', me: me() })
    }
    if (!init.headers || !init.headers.Authorization) return err(401, 'UNAUTHENTICATED')
    if (flags.banned) return err(403, 'USER_BANNED')
    if (flags.kicked || flags.reset) return err(401, 'UNAUTHENTICATED')
    if (path === '/me') return json(200, me())
    if ((x = path.match(/^\/folders\/(\d+)$/))) {
      const f = shared.get(x[1])
      if (f.hidden) return err(404, 'NOT_FOUND')
      return json(200, { kol: f.kol, video_count: f.videos.length, videos: f.videos.slice(0, 20) })
    }
    if (path === '/saves' && m === 'POST') {
      const f = shared.get(JSON.parse(init.body).folder_id)
      if (f.flaky) return (f.flaky = false), err(500, 'INTERNAL')
      const already_saved = db.saves.includes(f)
      if (!already_saved) f.seen_at = iso(Date.now())
      f.saved_at = iso(Date.now())
      db.saves = [f, ...db.saves.filter(g => g !== f)]
      flags.empty = false
      return json(200, { folder_id: f.folder_id, already_saved })
    }
    if (path === '/saves' && m === 'GET') return json(200, { items: flags.empty ? [] : db.saves.map(saved), next_cursor: null })
    if ((x = path.match(/^\/saves\/(\d+)$/)) && m === 'DELETE') {
      db.saves = db.saves.filter(f => f.folder_id !== x[1])
      return json(204)
    }
    if ((x = path.match(/^\/saves\/(\d+)\/pin$/))) {
      const f = db.saves.find(f => f.folder_id === x[1])
      if (!f) return err(404, 'NOT_FOUND')
      f.pinned = m === 'PUT'
      return json(204)
    }
    if ((x = path.match(/^\/saves\/(\d+)\/videos$/))) {
      const f = db.saves.find(f => f.folder_id === x[1])
      if (!f || f.gone) {
        db.saves = db.saves.filter(g => g !== f) // the author's delete reaches the list on its next load
        return err(404, 'NOT_FOUND')
      }
      f.seen_at = iso(Date.now())
      return json(200, { items: f.videos, next_cursor: null })
    }
    if ((x = path.match(/^\/videos\/(\d+)\/play$/))) {
      if (x[1] === goneVideo) {
        cases.videos = cases.videos.filter(v => v.id !== goneVideo)
        return err(404, 'NOT_FOUND')
      }
      if (!flags.member) return err(403, 'MEMBER_REQUIRED')
      return json(200, { url: playUrl(x[1]), expires_at: iso(Date.now() + 6 * 3600e3) })
    }
    return err(404, 'NOT_FOUND')
  }

  // The 发现 page is on another domain in production. Here it is written into the iframe that asks for it,
  // and what the two say to each other arrives with the origins it will have there.
  const write = frame => {
    frame.srcdoc = '<p>'
    frame.addEventListener('load', () => {
      const d = frame.contentDocument
      d.open()
      d.write(window.__DEMO_DISCOVER__)
      d.close()
    }, { once: true })
  }
  const src = Object.getOwnPropertyDescriptor(HTMLIFrameElement.prototype, 'src')
  Object.defineProperty(HTMLIFrameElement.prototype, 'src', {
    ...src, set(url) { url === 'https://discover.demo/' ? write(this) : src.set.call(this, url) },
  })
  const realPost = window.postMessage.bind(window)
  window.postMessage = (m, target) => {
    if (target !== 'https://drive.demo') return realPost(m, target)
    if (m.type === 'cover') panel.classList.toggle('covered', m.on)
    dispatchEvent(new MessageEvent('message', { data: m, origin: 'https://discover.demo', source: document.querySelector('iframe').contentWindow }))
  }

  // A mouse cannot swipe: on a computer, let it drag the rows that run sideways. The phone needs none of this.
  window.__DEMO_DRAG__ = win => {
    let row = null, x = 0, from = 0, moved = false
    win.addEventListener('pointerdown', e => {
      row = e.pointerType === 'mouse' ? e.target.closest('.strip, .shelf, .following') : null
      if (row) [x, from, moved] = [e.clientX, row.scrollLeft, false]
    })
    win.addEventListener('pointermove', e => {
      if (!row || !e.buttons) return
      if (Math.abs(e.clientX - x) > 4) moved = true
      row.scrollLeft = from - (e.clientX - x)
    })
    win.addEventListener('dragstart', e => e.preventDefault())
    win.addEventListener('click', e => {
      if (row && moved) e.stopPropagation(), e.preventDefault()
      row = null
      moved = false
    }, true)
  }
  window.__DEMO_DRAG__(window)

  // The panel: plain DOM, outside the app.
  const toggles = [
    ['member', '会员', '开：点视频直接播放；关：点视频弹出开通会员'],
    ['empty', '网盘为空', '新用户看到的空白页。切到「发现」再切回「网盘」生效。保存一次就不空了'],
    ['offline', '断网', '下一次请求失败。重新打开页面可看启动时的“网络异常”'],
    ['limited', '限流', '下一次请求返回“操作太频繁”'],
  ]
  const actions = [
    ['kicked', '在其他设备登录', '下一次请求（比如切 tab、点文件夹）出现“账号已在其他设备登录”，点【重新登录】可回来'],
    ['reset', '恢复码被管理员重置', '下一次请求后出现“登录已失效”，没有出口，需点下面的重置演示'],
    ['banned', '账号被封禁', '下一次请求后出现“账号不可用”，没有出口，需点下面的重置演示'],
  ]
  const panel = document.createElement('div')
  panel.id = 'demo-panel'
  let open = false
  panel.render = () => {
    panel.innerHTML = ''
    const head = document.createElement('button')
    head.textContent = open ? '收起演示面板' : '演示'
    head.className = 'demo-head'
    head.onclick = () => ((open = !open), panel.render())
    panel.append(head)
    if (!open) return
    const body = document.createElement('div')
    body.className = 'demo-body'
    body.innerHTML = '<p class="demo-note">只在演示版里有。头像、照片和短片都是可以免费使用的真实素材，和内容无关。网盘里所有视频播的是同一段 12 分钟的片段。数据在内存里，刷新页面会恢复。</p>'
    const update = document.createElement('button')
    update.textContent = '作者更新了一个你保存的文件夹'
    update.onclick = () => {
      const f = db.saves.find(f => f.videos.length && !updated(f) && !f.gone)
      if (!f) return
      f.videos = [...f.videos, { ...f.videos.at(-1), id: String(++id), title: '（新）刚更新的一集.mp4', ready_at: iso(Date.now()) }]
      note.textContent = `「${f.name}」多了一个视频。切到别的 tab 再切回「网盘」就能看到红点`
    }
    const note = document.createElement('p')
    note.className = 'demo-hint'
    note.textContent = '网盘里会有一个文件夹出现红点和“有更新”，点进去后消失'
    body.append(update, note)
    for (const [k, label, hint] of toggles) {
      const b = document.createElement('button')
      b.textContent = `${label}：${flags[k] ? '开' : '关'}`
      b.onclick = () => ((flags[k] = !flags[k]), panel.render())
      const p = document.createElement('p')
      p.className = 'demo-hint'
      p.textContent = hint
      body.append(b, p)
    }
    for (const [k, label, hint] of actions) {
      const b = document.createElement('button')
      b.textContent = flags[k] ? `${label}（已生效）` : label
      b.onclick = () => ((flags[k] = true), panel.render())
      const p = document.createElement('p')
      p.className = 'demo-hint'
      p.textContent = hint
      body.append(b, p)
    }
    const reset = document.createElement('button')
    reset.textContent = '重置演示（清除本地数据，像第一次打开）'
    reset.onclick = () => {
      localStorage.clear()
      location.replace(location.pathname)
    }
    body.append(reset)
    const from = document.createElement('details')
    from.className = 'demo-hint'
    from.innerHTML = '<summary>照片和短片的出处</summary>'
    from.append(media.credits)
    body.append(from)
    panel.append(body)
  }
  const style = document.createElement('style')
  style.textContent = `
#demo-panel { position: fixed; bottom: calc(env(safe-area-inset-bottom, 0px) + 66px); right: 10px; display: flex; flex-direction: column-reverse; align-items: flex-end; z-index: 35; max-width: 300px; font: 13px/1.5 -apple-system, 'PingFang SC', system-ui, sans-serif; }
/* The panel would sit on the player's right-hand buttons. */
:fullscreen #demo-panel { display: none; }
@media (orientation: landscape) and (max-height: 480px) { #demo-panel { display: none; } }
#demo-panel.covered { display: none; }
#demo-panel button { font: inherit; cursor: pointer; }
#demo-panel .demo-head { padding: 3px 10px; border: 1px dashed #c6613f; border-radius: 999px; background: #fff8f3; color: #c6613f; }
#demo-panel .demo-body { margin-bottom: 6px; padding: 10px 12px; max-height: 75vh; overflow-y: auto; border: 1px dashed #c6613f; border-radius: 10px; background: #fff; box-shadow: 0 8px 28px rgba(0,0,0,.12); color: #1f1e1d; }
#demo-panel .demo-body button { display: block; width: 100%; margin-top: 8px; padding: 6px 10px; border: 1px solid #e5e2d9; border-radius: 6px; background: #faf9f5; color: #1f1e1d; text-align: left; }
#demo-panel .demo-note, #demo-panel .demo-hint { margin: 2px 0 0; color: #73726c; font-size: 12px; }
`
  document.head.append(style)
  addEventListener('DOMContentLoaded', () => {
    document.body.append(panel)
    panel.render()
  })
})()
