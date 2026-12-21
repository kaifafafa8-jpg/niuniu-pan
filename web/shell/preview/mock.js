// Preview only, never in the production build: an in-memory stand-in for the drive API, a demo clip
// and a small panel to switch the states the user has to see. build.mjs puts this before the app.
// window.__DEMO_MEDIA__ (set by build.mjs) holds the clip as base64: ts segments for hls.js, mp4 files
// for the iPhone's own player.
(function () {
  const media = window.__DEMO_MEDIA__
  const now = Date.now()
  const iso = ms => new Date(ms).toISOString().replace(/\.\d+Z$/, 'Z')
  const blobUrl = (b64, type) => URL.createObjectURL(new Blob([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], { type }))
  const segments = media.segments.map(s => blobUrl(s, 'video/mp2t'))
  const fullMp4 = blobUrl(media.full, 'video/mp4')
  const previewMp4 = blobUrl(media.preview, 'video/mp4')
  const broken = blobUrl('', 'video/mp2t')
  URL.revokeObjectURL(broken) // a link that fails like an expired CDN signature

  const cover = (a, b, k) =>
    'data:image/svg+xml,' +
    encodeURIComponent(
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 160 90"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="${a}"/><stop offset="1" stop-color="${b}"/></linearGradient></defs><rect width="160" height="90" fill="url(#g)"/><circle cx="${30 + ((k * 37) % 100)}" cy="${25 + ((k * 23) % 40)}" r="${14 + (k % 4) * 6}" fill="#fff" fill-opacity=".18"/><rect x="0" y="64" width="160" height="26" fill="#000" fill-opacity=".12"/></svg>`,
    )
  const palettes = [['#5b3a29', '#c08a5b'], ['#20384a', '#6f9bb3'], ['#3e4a2f', '#a3b07a'], ['#4a2f43', '#b98aa6']]

  let id = 1000
  const kol = (name) => ({ id: String(++id), name, avatar_url: null })
  const video = (title, sec, withCover) => {
    const k = ++id
    const p = palettes[k % palettes.length]
    return { id: String(k), title, duration_sec: sec, cover_url: withCover ? cover(p[0], p[1], k) : null }
  }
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
        video('（演示）完整播放或试看：用右上角面板切换会员.mp4', 30, true),
        video('（演示）播到 28 秒断网：卡几秒后提示播放失败，点重试从断处继续.mp4', 30, true),
        video('（演示）作者已删除这个视频.mp4', 30, false),
      ],
    },
    { name: '健身入门 30 天', kol: kol('阿杰健身'), days: 3, videos: range(30, i => video(`Day ${i} ${['热身与拉伸', '核心训练', '有氧燃脂', '上肢力量', '下肢力量'][i % 5]}.mp4`, 600 + i * 17, false)) },
    { name: 'Excel 实战技巧', kol: kol('表格老王'), days: 6, videos: range(8, i => video(`第${i}课 ${['快捷键', '数据透视表', 'VLOOKUP', '条件格式', '图表', '宏', '函数嵌套', '打印设置'][i - 1]}.mp4`, 900 + i * 60, i < 4)) },
    { name: '100 部经典电影解说', kol: kol('深夜影院'), days: 9, videos: [video('《肖申克的救赎》解说.mp4', 3725, true), video('《活着》解说.mp4', 2280, true), video('《海上钢琴师》解说.mp4', 1985, false), video('《教父》三部曲合集解说.mp4', 7322, true)] },
    { name: '深海纪录片解说', kol: kol('晨曦的放映室'), days: 14, videos: range(4, i => video(`第${'一二三四'[i - 1]}集 ${['光照不到的地方', '发光的鱼', '鲸落', '热泉'][i - 1]}.mp4`, 1700 + i * 40, true)) },
    {
      name: '一个名字特别特别长的文件夹，用来看一行放不下时末尾的省略效果', kol: kol('测试作者'), days: 20,
      videos: [video('一个特别特别长的视频标题，用来看标题最多显示两行、超出的部分用省略号结束的效果是否正常，以及换行的位置.mp4', 75, false), video('short.mp4', 12, false)],
    },
    { name: '新番预告（作者还没上传视频）', kol: kol('番剧君'), days: 25, videos: [] },
    { name: '（演示）作者已删除的文件夹', kol: kol('已注销作者'), days: 30, videos: range(6, i => video(`第${i}集.mp4`, 1200, false)), gone: true },
  ]
  const db = {
    saves: folders.map((f, i) => ({
      folder_id: String(500 + i), name: f.name, kol: f.kol, saved_at: iso(now - f.days * 864e5), videos: f.videos, gone: f.gone,
    })),
    playedFlaky: false,
  }
  const flaky = db.saves[1].videos[1].id
  const goneVideo = db.saves[1].videos[2].id

  const flags = { member: true, empty: false, offline: false, limited: false, kicked: false, reset: false, banned: false }
  const me = () => ({ id: '10086', is_member: flags.member, member_expires_at: flags.member ? iso(now + 23 * 864e5) : null, member_days_left: flags.member ? 23 : 0, discover_token: 'mock' })
  const json = (status, body) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  const err = (status, code) => json(status, { error: { code, message: code } })
  const saved = f => ({ folder_id: f.folder_id, name: f.name, kol: f.kol, saved_at: f.saved_at, video_count: f.videos.length })

  // Plays the same 30 s clip for every video. hls.js gets a playlist of blob segments, cut at 10 s for a
  // preview the way the server cuts it; the iPhone player (no MediaSource) gets an mp4 instead.
  function playUrl(vid, mode) {
    const first = vid === flaky && !db.playedFlaky
    if (vid === flaky) db.playedFlaky = true
    if (!('MediaSource' in window)) return first ? broken : mode === 'full' ? fullMp4 : previewMp4
    const segs = segments.slice(0, mode === 'full' ? segments.length : 5).map((u, i) => (first && i === 14 ? broken : u))
    const m3u8 = ['#EXTM3U', '#EXT-X-VERSION:3', '#EXT-X-TARGETDURATION:2', '#EXT-X-PLAYLIST-TYPE:VOD', ...segs.flatMap(u => ['#EXTINF:2.0,', u]), '#EXT-X-ENDLIST'].join('\n')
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
    if (path === '/saves' && m === 'GET') return json(200, { items: flags.empty ? [] : db.saves.map(saved), next_cursor: null })
    if ((x = path.match(/^\/saves\/(\d+)$/)) && m === 'DELETE') {
      db.saves = db.saves.filter(f => f.folder_id !== x[1])
      return json(204)
    }
    if ((x = path.match(/^\/saves\/(\d+)\/videos$/))) {
      const f = db.saves.find(f => f.folder_id === x[1])
      if (!f || f.gone) {
        db.saves = db.saves.filter(g => g !== f) // the author's delete reaches the list on its next load
        return err(404, 'NOT_FOUND')
      }
      return json(200, { items: f.videos, next_cursor: null })
    }
    if ((x = path.match(/^\/videos\/(\d+)\/play$/))) {
      if (x[1] === goneVideo) {
        db.saves[1].videos = db.saves[1].videos.filter(v => v.id !== goneVideo)
        return err(404, 'NOT_FOUND')
      }
      const mode = flags.member ? 'full' : 'preview'
      return json(200, { mode, url: playUrl(x[1], mode), expires_at: iso(Date.now() + 6 * 3600e3) })
    }
    return err(404, 'NOT_FOUND')
  }

  // The panel: plain DOM, outside the app.
  const toggles = [
    ['member', '会员', '开：完整播放；关：只播前 10 秒，然后显示“试看结束”'],
    ['empty', '网盘为空', '新用户看到的空白页。切到「发现」再切回「网盘」生效'],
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
    body.innerHTML = '<p class="demo-note">只在演示版里有。所有数据在内存里，刷新页面会恢复。</p>'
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
    panel.append(body)
  }
  const style = document.createElement('style')
  style.textContent = `
#demo-panel { position: fixed; bottom: calc(env(safe-area-inset-bottom, 0px) + 66px); right: 10px; display: flex; flex-direction: column-reverse; align-items: flex-end; z-index: 1000; max-width: 300px; font: 13px/1.5 -apple-system, 'PingFang SC', system-ui, sans-serif; }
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
