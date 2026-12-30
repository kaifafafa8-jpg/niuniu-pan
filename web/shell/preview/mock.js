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
        video('（演示）这个视频已下架.mp4', 720, false),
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
    { name: '（演示）刚被下架的文件夹', kol: kol('测试作者'), days: 30, videos: range(6, i => video(`第${i}集.mp4`, 1200, false)), gone: true },
  ]
  const { kols, posts } = window.__DEMO_POSTS__
  const drives = {
    10086: folders.map((f, i) => {
      const { covers = ['cow12'] } = kols.find(k => k.name === f.kol.name) || {}
      return {
        folder_id: String(500 + i), name: f.name, kol: f.kol, saved_at: iso(now - f.days * 864e5), seen_at: iso(now - f.days * 864e5), gone: f.gone,
        pinned: !!f.pinned,
        videos: illustrate(f.videos, covers.map(key => media.photos[key].url)),
      }
    }),
    10247: folders.slice(3, 6).map((f, i) => ({
      folder_id: String(600 + i), name: f.name, kol: f.kol, saved_at: iso(now - f.days * 864e5), seen_at: iso(now - f.days * 864e5), pinned: false,
      videos: illustrate(f.videos.map(v => ({ ...v, id: String(++id) })), ['cow12', 'coffee4', 'jelly8'].map(key => media.photos[key].url)),
    })),
  }
  const db = {
    get saves() { return drives[bank.user] },
    set saves(all) { drives[bank.user] = all },
    playedFlaky: false,
  }
  const cases = drives[10086][1]
  const flaky = cases.videos[1].id
  const goneVideo = cases.videos[2].id

  const flags = window.__DEMO_FLAGS__ = { empty: false, offline: false, limited: false }

  // Accounts and orders outlive a restart of the app, as they do on the server. The panel can start all over.
  const BANK = 'demo_bank'
  if (!localStorage.getItem(BANK)) localStorage.clear() // left by an older demo
  const bank = JSON.parse(localStorage.getItem(BANK)) || {
    user: '10086', // the account this device is in
    logins: 0,
    users: {
      10086: { code: '7K3QM9XD2HTWB4NP', until: 0 },
      10247: { code: media.other.code, until: now + 23 * 864e5 },
      10311: { code: 'H6ZV0QJ8M3SA7YEG', until: 0, banned: true },
    },
    orders: [],
  }
  const keep = () => localStorage.setItem(BANK, JSON.stringify(bank))
  const mine = () => bank.users[bank.user]
  const login = user => {
    bank.user = user
    mine().token = `demo-${++bank.logins}`
    keep()
    return { session_token: mine().token, me: me() }
  }

  // Orders. arrives: when the payment company tells our server, or answers its question. Each order adds its
  // days once, also after it has run out.
  const DAY = 864e5
  function settle() {
    for (const o of bank.orders) {
      if (o.paid || o.mismatch || !o.arrives || o.arrives > Date.now()) continue
      const u = bank.users[o.user]
      u.until = Math.max(Date.now(), u.until) + o.months * 30 * DAY
      o.paid = true
    }
    keep()
  }
  const statusOf = o => o.paid ? 'paid' : o.mismatch ? 'mismatch' : Date.now() > o.ends ? 'closed' : 'pending'

  // The folders behind the posts of 发现: the ones in the drive already, and the rest made up here.
  const drive = drives[10086].slice()
  const shared = new Map(posts.map(({ raw, json }) => {
    const kept = raw.saved !== undefined && drive[raw.saved]
    if (kept) kept.kol = json.kol
    const { n, sec, covered } = raw.folder
    return [json.id, kept || {
      folder_id: json.id, name: json.folder_name, kol: json.kol, hidden: raw.hidden, flaky: raw.flaky, pinned: false,
      videos: illustrate(range(n, i => video(`第${i}${raw.unit}.mp4`, sec + ((i * 97) % 400), covered)), raw.covers),
    }]
  }))

  const me = () => {
    const left = Math.max(0, mine().until - Date.now())
    return { id: bank.user, is_member: left > 0, member_expires_at: left ? iso(mine().until) : null, member_days_left: Math.ceil(left / DAY), discover_token: 'mock' }
  }
  const json = (status, body) => new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  const err = (status, code) => json(status, { error: { code, message: code } })
  // What a user has seen of a folder is the time of its newest video, 1970 when there is none.
  const newest = f => Math.max(0, ...f.videos.map(v => Date.parse(v.ready_at)))
  const updated = f => newest(f) > Date.parse(f.seen_at)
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

  // A file has no domain of its own: its origin is the word "null", which the app must be able to take for an address.
  const RealURL = URL
  window.URL = class extends RealURL {
    constructor(url, base) { super(url === 'null' ? 'https://drive.demo' : url, base) }
  }

  const realFetch = window.fetch.bind(window)
  window.fetch = async (input, init = {}) => {
    const asked = typeof input === 'string' ? input : input.url
    const url = asked.startsWith(`${location.origin}/api/`) ? asked.slice(location.origin.length) : asked
    if (!url.startsWith('/api/v1/')) return realFetch(input, init)
    await new Promise(r => setTimeout(r, 250))
    if (flags.offline) throw new TypeError('Failed to fetch')
    if (flags.limited) return err(429, 'RATE_LIMITED')
    const path = url.slice('/api/v1'.length).split('?')[0]
    const m = init.method || 'GET'
    let x
    settle()
    // One domain, and no list to go to another with.
    if (path === '/domains') return json(200, { list: '', key: '', find: 'https://discover.demo' })
    if (path === '/users' && m === 'POST') return json(201, { recovery_code: mine().code.match(/.{4}/g).join('-'), ...login(bank.user) })
    if (path === '/sessions' && m === 'POST') {
      const code = JSON.parse(init.body).recovery_code.replace(/-/g, '')
      const user = Object.keys(bank.users).find(id => bank.users[id].code === code)
      if (!user) return err(401, 'UNAUTHENTICATED')
      if (bank.users[user].banned) return err(403, 'USER_BANNED')
      const answer = login(user)
      panel.render()
      return json(200, answer)
    }
    if (!init.headers || init.headers.Authorization !== `Bearer ${mine().token}`) return err(401, 'UNAUTHENTICATED')
    if (mine().banned) return err(403, 'USER_BANNED')
    if (path === '/me') return json(200, me())
    if (path === '/orders' && m === 'POST') {
      const order = { id: String(bank.orders.length + 1), user: bank.user, ...JSON.parse(init.body), ends: Date.now() + 30 * 60e3 }
      bank.orders.push(order)
      keep()
      return json(201, { id: order.id, pay_url: `javascript:void __DEMO_PAY__('${order.id}')` })
    }
    if ((x = path.match(/^\/orders\/(\d+)$/))) {
      const order = bank.orders.find(o => o.id === x[1] && o.user === bank.user)
      return order ? json(200, { status: statusOf(order) }) : err(404, 'NOT_FOUND')
    }
    if ((x = path.match(/^\/folders\/(\d+)$/))) {
      const f = shared.get(x[1])
      if (f.hidden) return err(404, 'NOT_FOUND')
      return json(200, { kol: f.kol, name: f.name, count: f.videos.length, videos: f.videos.slice(0, 20), price: null, bought: false })
    }
    if (path === '/saves' && m === 'POST') {
      const f = shared.get(JSON.parse(init.body).folder_id)
      if (f.flaky) return (f.flaky = false), err(500, 'INTERNAL')
      if (!db.saves.includes(f)) f.seen_at = iso(newest(f))
      f.saved_at = iso(Date.now())
      db.saves = [f, ...db.saves.filter(g => g !== f)]
      flags.empty = false
      return json(204)
    }
    if (path === '/purchases') return json(200, { items: [], next_cursor: null }) // paid posts: web/backend/preview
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
      if (!f) return err(404, 'NOT_FOUND')
      if (f.gone) {
        db.saves = db.saves.filter(g => g !== f) // taken down: nothing to see any more, and the list drops it on its next load
        return json(200, { items: [], next_cursor: null })
      }
      f.seen_at = iso(newest(f))
      return json(200, { items: f.videos, next_cursor: null })
    }
    if ((x = path.match(/^\/videos\/(\d+)\/play$/))) {
      if (x[1] === goneVideo) {
        cases.videos = cases.videos.filter(v => v.id !== goneVideo)
        return err(404, 'NOT_FOUND')
      }
      if (!me().is_member) return err(403, 'MEMBER_REQUIRED')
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
    ...src, set(url) { url === 'https://discover.demo' ? write(this) : src.set.call(this, url) },
  })
  const realPost = window.postMessage.bind(window)
  window.postMessage = (m, target) => {
    if (target !== 'https://drive.demo') return realPost(m, target)
    if (m.type === 'cover') panel.classList.toggle('covered', m.on)
    dispatchEvent(new MessageEvent('message', { data: m, origin: 'https://discover.demo', source: document.querySelector('iframe').contentWindow }))
  }

  // Stands for WeChat, Alipay and the payment company: covers the app as they would, and lets the user pick what
  // happens there. Coming back is a visibilitychange, as on a phone; or a restart, when the phone has stopped the app.
  const coldStart = () => location.replace(location.pathname)
  window.__DEMO_PAY__ = id => {
    const order = bank.orders.find(o => o.id === id)
    const price = { 1: 100, 3: 200, 6: 300 }[order.months]
    const at = sec => (order.arrives = Date.now() + sec * 1000)
    const over = document.createElement('div')
    over.id = 'demo-pay'
    const back = () => (keep(), over.remove(), document.dispatchEvent(new Event('visibilitychange')))
    const ways = [
      ['付款成功', '回来后自动变成“支付成功”', () => (at(0), back())],
      ['付款成功，但 20 秒后才到账', '回来先等着。可以试：①不管它；②关掉弹窗，钱到了会自动弹出“支付成功”；③马上【重新支付】再付一笔，两笔都会加天数，也都会告诉你；④点【重新支付】后停在选支付方式那一步，20 秒后自动变成“支付成功”，不会让你付第二次', () => (at(20), back())],
      ['没付款，直接回来', '点【刷新支付结果】会说还没收到；点【重新支付】换一种方式', back],
      ['付款成功，但 App 被系统关掉了', 'iPhone 上很常见。App 会从头打开，自动接着等结果', () => (at(3), keep(), coldStart())],
      ['付款成功，但回来后断网 10 秒', '断网时点【刷新支付结果】会提示网络异常，恢复后自动变成支付成功', () => {
        at(0)
        flags.offline = true
        setTimeout(() => ((flags.offline = false), panel.render()), 10000)
        back()
      }],
      ['订单超时，之后钱才到', '正式是 30 分钟，这里缩成 5 秒。先提示超时，再过 10 秒切到别的 tab 再切回【我的】，天数已经加上', () => ((order.ends = Date.now() + 5000), at(15), back())],
      ['到账金额和订单不符', '不开通，让用户找管理员', () => ((order.mismatch = true), back())],
      ['iPhone：付完停在了 Safari', '看一眼用户会看到的那个网页，再回到 App', () => {
        at(0)
        keep()
        over.innerHTML = '<div class="demo-safari"><p>请回到牛牛网盘查看支付结果</p></div>'
        const home = document.createElement('button')
        home.innerHTML = '<b>（演示）回到牛牛网盘</b>正式的网页上只有上面那一句话，不放链接：从这里打开 App，会变成一个新的空账号'
        home.onclick = back
        over.append(home)
      }],
    ]
    over.innerHTML = `<p class="demo-title">演示：这里会跳到${order.method === 'alipay' ? '支付宝' : '微信'}付 ¥${price}</p><p>第三方支付还没接入。选一种情况，看回到 App 之后会怎样：</p>`
    for (const [title, hint, go] of ways) {
      const b = document.createElement('button')
      const t = document.createElement('b')
      t.textContent = title
      b.append(t, hint)
      b.onclick = go
      over.append(b)
    }
    document.body.append(over)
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
    ['offline', '断网', '下一次请求失败'],
    ['limited', '限流', '下一次请求返回“操作太频繁”'],
    ['empty', '网盘为空', '新用户看到的空白页。切到「发现」再切回「网盘」生效。保存一次就不空了'],
  ]
  // The answer to a reset is a new code, which an admin hands to the user.
  const RESET = 'D5RX1WKT9CPB2NQ4'
  const actions = [
    ['在其他设备登录', '下一次请求（比如切到【我的】、点文件夹）出现“账号已在其他设备登录”，点【重新登录】可回来。付款等结果的时候也可以试', () => (mine().token = 'elsewhere')],
    ['恢复码被管理员重置', `下一次请求出现“账号已在其他设备登录”，【重新登录】后变成“登录已失效”。点【切换账号】，输入管理员给的新恢复码 ${RESET.match(/.{4}/g).join('-')} 就能回来`, () => Object.assign(mine(), { code: RESET, token: 'elsewhere' })],
    ['账号被封禁', '下一次请求出现“账号不可用”，可以切换到别的账号', () => (mine().banned = true)],
  ]
  const panel = document.createElement('div')
  panel.id = 'demo-panel'
  let open = false
  const opened = new Set()
  let news = '网盘里会有一个文件夹出现红点和“有更新”，点进去后消失'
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
    body.innerHTML = '<p class="demo-note">只在演示版里有，数据都是假的。头像、照片和短片是可以免费使用的真实素材，和内容无关。</p>'
    const add = (into, label, hint, act) => {
      const b = document.createElement('button')
      b.textContent = label
      b.onclick = () => (act(), keep(), panel.render())
      const p = document.createElement('p')
      p.className = 'demo-hint'
      p.textContent = hint
      into.append(b, p)
    }
    const group = title => {
      const d = document.createElement('details')
      d.innerHTML = `<summary>${title}</summary>`
      d.open = opened.has(title)
      d.ontoggle = () => opened[d.open ? 'add' : 'delete'](title)
      body.append(d)
      return d
    }
    add(body, '重新打开 App（冷启动）', '账号和会员都还在。第一次切到【我的】会自动弹出账号信息', coldStart)
    const member = me().is_member
    add(body, `当前账号：${member ? '会员' : '非会员'}`, member ? '点一下变成非会员，切到别的 tab 再切回【我的】生效' : '点一下变成还剩 12 天的会员，切到别的 tab 再切回【我的】生效', () => (mine().until = member ? 0 : Date.now() + 12 * DAY))

    const others = group('切换账号用的测试账号')
    const code = c => c.match(/.{4}/g).join('-')
    others.insertAdjacentHTML('beforeend', `<p class="demo-hint">账号 B（会员，网盘里有 3 个文件夹）：<br><span class="demo-code">${code(bank.users[10247].code)}</span></p>
      <img src="${media.other.qr}" alt="" /><p class="demo-hint">B 的二维码。截屏，或者<a href="${media.other.qr}" download="账号B的二维码.gif">下载图片</a>，再用【从相册选二维码】导入</p>
      <p class="demo-hint">账号 C（已封禁，切不过去）：<br><span class="demo-code">${code(bank.users[10311].code)}</span></p>
      <p class="demo-hint">原来的账号 A：<br><span class="demo-code">${code(bank.users[10086].code)}</span></p>`)

    const states = group('断网、被踢、封禁')
    for (const [k, label, hint] of toggles) add(states, `${label}：${flags[k] ? '开' : '关'}`, hint, () => (flags[k] = !flags[k]))
    for (const [label, hint, act] of actions) add(states, label, hint, act)
    add(states, '作者更新了一个你保存的文件夹', news, () => {
      const f = db.saves.find(f => f.videos.length && !updated(f) && !f.gone)
      if (!f) return
      f.videos = [...f.videos, { ...f.videos.at(-1), id: String(++id), title: '（新）刚更新的一集.mp4', ready_at: iso(Date.now()) }]
      news = `「${f.name}」多了一个视频。切到别的 tab 再切回「网盘」就能看到红点`
    })

    const reset = document.createElement('button')
    reset.textContent = '重置演示（清除本地数据，像第一次打开）'
    reset.onclick = () => {
      localStorage.clear()
      coldStart()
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
/* At the top and over the sheets: some states only matter while a sheet is open. */
#demo-panel { position: fixed; top: calc(env(safe-area-inset-top, 0px) + 22px); right: 10px; display: flex; flex-direction: column; align-items: flex-end; z-index: 45; max-width: 300px; font: 13px/1.5 -apple-system, 'PingFang SC', system-ui, sans-serif; }
/* The panel would sit on the player's right-hand buttons. */
:fullscreen #demo-panel { display: none; }
@media (orientation: landscape) and (max-height: 480px) { #demo-panel { display: none; } }
#demo-panel.covered { display: none; }
#demo-panel button { font: inherit; cursor: pointer; }
#demo-panel .demo-head { padding: 3px 10px; border: 1px dashed #c6613f; border-radius: 999px; background: #fff8f3; color: #c6613f; }
#demo-panel .demo-body { margin-top: 6px; padding: 10px 12px; max-height: 75vh; overflow-y: auto; border: 1px dashed #c6613f; border-radius: 10px; background: #fff; box-shadow: 0 8px 28px rgba(0,0,0,.12); color: #1f1e1d; }
#demo-panel .demo-body button { display: block; width: 100%; margin-top: 8px; padding: 6px 10px; border: 1px solid #e5e2d9; border-radius: 6px; background: #faf9f5; color: #1f1e1d; text-align: left; }
#demo-panel details { margin-top: 10px; }
#demo-panel summary { cursor: pointer; }
#demo-panel img { display: block; width: 150px; height: 150px; margin-top: 6px; image-rendering: pixelated; }
#demo-panel .demo-code { font-size: 14px; color: #1f1e1d; -webkit-user-select: all; user-select: all; }
#demo-pay { position: fixed; inset: 0; z-index: 200; overflow-y: auto; margin: 0 auto; max-width: 480px; padding: calc(env(safe-area-inset-top, 0px) + 20px) 20px 24px; border: 2px dashed #c6613f; background: #fff8f3; font: 13px/1.6 -apple-system, 'PingFang SC', system-ui, sans-serif; color: #73726c; }
#demo-pay .demo-title { color: #c6613f; font-size: 17px; font-weight: 600; }
#demo-pay button { display: block; width: 100%; margin-top: 10px; padding: 10px 14px; border: 1px solid #e5e2d9; border-radius: 8px; background: #fff; color: inherit; font: inherit; text-align: left; white-space: normal; cursor: pointer; }
#demo-pay button b { display: block; color: #1f1e1d; font-size: 15px; }
#demo-pay .demo-safari { display: flex; align-items: center; justify-content: center; height: 50vh; border: 1px solid #e5e2d9; border-radius: 8px; background: #fff; color: #1f1e1d; font-size: 17px; }
#demo-panel .demo-note, #demo-panel .demo-hint { margin: 2px 0 0; color: #73726c; font-size: 12px; }
`
  document.head.append(style)
  addEventListener('DOMContentLoaded', () => {
    document.body.append(panel)
    panel.render()
  })
})()
