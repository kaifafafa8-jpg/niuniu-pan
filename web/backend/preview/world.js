// Preview only, never in a production build: one server in memory behind the three back offices and the 发现 page, so that
// what a KOL sends in appears at the review desk, and what passes there in 推荐. It follows the rules the demo is about
// (what is reviewed when, what a verdict does, who may log in); other checks are simplified. Runs in the outer page.
window.__WORLD__ = (function () {
  const HOUR = 3600e3, DAY = 24 * HOUR, now = Date.now()
  const iso = ms => new Date(ms).toISOString()
  const midnight = ms => new Date(ms).setHours(0, 0, 0, 0)
  const { photos, clips } = window.__DEMO_MEDIA__
  const { fresh, changed, back, more } = window.__SAMPLES__
  const films = Object.fromEntries(Object.entries(window.__DEMO_FILMS__).map(([key, [sec, data]]) =>
    [key, { sec, url: URL.createObjectURL(new Blob([Uint8Array.from(atob(data), c => c.charCodeAt(0))], { type: 'video/mp4' })) }]))
  let next = 20000
  const id = () => String(++next)
  // The same numbers every time the page is opened.
  let seed = 7
  const random = n => ((seed = (seed * 48271) % 2147483647), seed % n)
  const fail = (status, code, field) => { throw { status, body: { error: { code, message: code, field } } } }
  const need = (thing, code = 'NOT_FOUND') => thing ?? fail(404, code)

  // ---- accounts

  const admins = [{ id: 'a1', account: 'fangzhou', name: '方舟', state: 2, last_login_at: iso(now - 0.3 * HOUR) }]
  const reviewers = [
    { id: 'r1', account: 'linxiao', name: '林晓', state: 2, last_login_at: iso(now - 1.1 * HOUR) },
    { id: 'r2', account: 'chenmo', name: '陈默', state: 2, last_login_at: iso(now - 5 * HOUR) },
    { id: 'r3', account: 'zhouning', name: '周宁', state: 1, last_login_at: null },
    { id: 'r4', account: 'wutong', name: '吴桐', state: 3, last_login_at: iso(now - 26 * DAY) },
  ]
  const logins = { show: 'juchang', travel: 'xiaoman', cook: 'laozhou', cat: 'guanzhang', fit: 'ajie', excel: 'laowang', film: 'shenye', sea: 'chenxi', photo: 'ayuan', vinyl: 'heijiao', anime: 'fanju', long: 'jilupian' }
  const { kols: people, posts: online } = window.__DEMO_POSTS__
  const kols = Object.keys(logins).map(key => {
    const i = online.find(p => p.raw.kol === key).json.kol.id
    const k = people.find(p => p.id === i)
    const follows = Math.floor(k.fans * (random(30) + 4) / 100)
    return { id: i, key, account: logins[key], name: k.name, bio: k.bio, avatar_url: k.avatar_url, unit: k.unit, covers: k.covers, fans_base: k.fans - follows, follows, state: 2, posts_hidden: false, last_login_at: iso(now - (1 + random(40)) * HOUR) }
  })
  kols.push(
    { id: '21', key: 'new', account: 'jietou', name: '街头食堂', bio: '', avatar_url: null, unit: '集', fans_base: 3000, follows: 0, state: 1, posts_hidden: false, last_login_at: null },
    { id: '22', key: 'old', account: 'jiushutan', name: '旧书摊', bio: '收旧书，讲旧事。', avatar_url: null, unit: '期', fans_base: 5000, follows: 212, state: 3, posts_hidden: true, last_login_at: iso(now - 19 * DAY) },
  )
  const { covers } = kols[0]
  kols.forEach(k => (k.covers ??= covers))
  const byKey = Object.fromEntries(kols.map(k => [k.key, k]))
  const sites = { admin: 'https://admin.houtai.example', review: 'https://review.houtai.example', kol: 'https://kol.houtai.example' }
  const who = office => ({ admin: admins, review: [...reviewers, ...admins], kol: kols })[office]

  const tickets = {} // ticket -> {office, person, step, password}
  const sessions = {} // token -> {office, person}
  const LETTERS = 'ABCDEFGHJKMNPQRSTUVWXYZ23456789'
  const letters = (n, from = LETTERS) => Array.from({ length: n }, () => from[Math.floor(Math.random() * from.length)]).join('')
  function enter(office, person) {
    // One place at a time: a login elsewhere ends the one before.
    for (const t of Object.keys(sessions)) if (sessions[t].person === person && sessions[t].office === office) delete sessions[t]
    const token = `${office}-${person.id}-${letters(6)}`
    sessions[token] = { office, person }
    return token
  }
  // Also out of a login that is half done.
  const leave = person => [sessions, tickets].forEach(all => Object.keys(all).forEach(t => all[t].person === person && delete all[t]))
  function login(office, path, body) {
    if (path === '/login') {
      const person = who(office).find(p => p.account === body.account.trim())
      // The accounts of the sample have no password, any will do.
      if (!person || (person.temporary ?? person.password ?? body.password) !== body.password) fail(401, 'LOGIN_FAILED')
      if (person.state === 3) fail(403, 'ACCOUNT_DISABLED')
      // Until the phone is bound the account stays new: whoever leaves half way starts again with the temporary password.
      const ticket = letters(12), step = person.state === 1 ? 'password' : 'code'
      tickets[ticket] = { office, person, step }
      return { step, ticket }
    }
    const t = tickets[body.ticket]
    if (t?.office !== office || (path === '/login/password') !== (t.step === 'password')) fail(401, 'UNAUTHENTICATED')
    const { person } = t
    if (path === '/login/password') {
      Object.assign(t, { step: 'bind', password: body.password })
      const secret = letters(32, 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567')
      return { step: 'bind', ticket: body.ticket, otpauth_url: `otpauth://totp/${encodeURIComponent('牛牛网盘')}:${person.account}?secret=${secret}&issuer=${encodeURIComponent('牛牛网盘')}` }
    }
    if (!/^\d{6}$/.test(body.code) || body.code === '000000') fail(401, 'CODE_WRONG')
    if (t.step === 'bind') Object.assign(person, { temporary: null, password: t.password })
    Object.assign(person, { state: 2, last_login_at: iso(Date.now()) })
    delete tickets[body.ticket]
    return { token: enter(office, person) }
  }
  function reset(office, person) {
    if (person.state === 3) fail(409, 'INVALID_STATE')
    person.temporary = `${letters(4)}-${letters(4)}-${letters(4)}`
    person.state = 1
    leave(person)
    const made = { url: sites[office], account: person.account, password: person.temporary }
    window.__DEMO_LOGIN__?.(office, person, made)
    return made
  }
  function stop(person, stopped) {
    person.state = stopped ? 3 : person.last_login_at && !person.temporary ? 2 : 1
    if (stopped) leave(person)
  }

  // ---- posts, folders, videos

  const folders = [], posts = [], verdicts = [], log = []
  const note = (person, what, at = Date.now()) => log.push({ id: id(), at, who: person, what })
  const photo = key => ({ small: photos[key].url, url: photos[key].url, size: photos[key].size })
  const version = (at, text, images, clip) => ({
    at, ready: true, text, type: clip ? 2 : images ? 1 : 0, pictures: images ? images.split(' ').map(photo) : [],
    film: clip ? { url: clips[clip].url, poster: clips[clip].poster, size: clips[clip].size } : null,
  })
  function video(folder, title, covered, at, more) {
    const { kol } = folder, film = films[kol.key] ?? films.show
    const cover = photos[kol.covers[folder.videos.length % kol.covers.length]]
    // 1 uploading, 2 being transcoded, 3 ready, 4 failed. review: waiting, ok, no. seen: was there at an earlier verdict.
    // sent: when its upload was complete.
    folder.videos.push({ id: id(), title, duration_sec: film.sec, url: film.url, cover_url: covered ? cover.url : null, status: 3, review: 'waiting', reason: null, seen: false, size_bytes: film.sec * 21e4 + random(9) * 1e6, created_at: at, sent: at, ...more })
    return folder.videos.at(-1)
  }
  function folder(kol, name, at, titles = [], covers = 0, more) {
    const f = { id: id(), kol, name, created_at: at, videos: [], no: null, before: null, gone: [], first: null }
    titles.forEach((title, i) => video(f, title, i < covers, at, more))
    folders.push(f)
    return f
  }
  // folder.no: the last verdict, if it was a no. folder.before: what was judged last, of a post that has been deleted.
  // folder.gone: judged videos that the KOL has deleted since the last verdict.
  // live: what users see. next: sent in and not judged, or on its way there. seen: what was judged last. first: when it was
  // first sent in. since: the oldest thing in it that waits. stamp: changes with every change.
  function post(kol, folder, first, more) {
    const p = { id: id(), kol, folder, live: null, next: null, seen: null, grade: null, reason: null, hidden: false, pinned: 0, first, since: first, top: 0, saves: 0, stamp: 1, ...more }
    posts.push(p)
    return p
  }
  const touch = p => (p.stamp++, p.undo = null)
  const postOf = f => posts.find(p => p.folder === f)

  const fresh_videos = p => p.folder.videos.filter(v => v.status === 3 && v.review === 'waiting')
  // A post waits as long as something in it has not been judged, all its videos are transcoded (else it would come back
  // once for each of them) and its KOL is not stopped. Nothing is written down: it is worked out every time.
  const pending = p => (p.next ? p.next.ready : !!p.live && fresh_videos(p).length > 0)
  const waits = p => p.kol.state !== 3 && !p.folder.videos.some(v => v.status === 2) && pending(p)
  const queue = () => posts.filter(waits).sort((a, b) => a.since - b.since)
  const kind = p => (!p.live ? (p.seen ? 'again' : p.folder.before ? 'repost' : 'new') : p.next ? 'edit' : 'videos')

  const HOURS = [0, 48, 24, 12, 0]
  const shown = p => p.live && !p.hidden && !(p.kol.state === 3 && p.kol.posts_hidden)
  // The publish time of a post is the upload time of the newest video that users can see. A review only decides what they can
  // see. folder.first: when the post that first passed was sent in; no publish time is before that. It belongs to the folder:
  // neither an edit nor deleting the post and posting the folder again makes a new one.
  const newest = (from, videos) => Math.max(from, ...videos.map(v => v.sent))
  const published = p => newest(p.folder.first, p.folder.videos.filter(v => v.review === 'ok'))
  const rank = p => published(p) + HOURS[p.grade] * HOUR
  const feed = () => posts.filter(shown).sort((a, b) => rank(b) - rank(a))

  const brief = k => ({ id: k.id, name: k.name, avatar_url: k.avatar_url })
  const title = p => `「${((p.live ?? p.next ?? p.seen).text.trim() || p.folder.name).split('\n')[0].slice(0, 18)}」`

  // What a reviewer gets: waiting for the desk, else the post as it stands.
  function item(p, waiting) {
    const what = waiting ? kind(p) : null
    const v = waiting ? p.next ?? p.live : p.live ?? p.seen ?? fail(404, 'NOT_FOUND')
    const before = waiting && p.next ? p.seen ?? p.folder.before : null
    const old = what === 'videos' ? 'same' : null
    const had = before ? new Set(before.pictures.map(i => i.url)) : null
    const pictures = v.pictures.map(i => ({ small_url: i.small, url: i.url, change: had ? (had.has(i.url) ? 'same' : 'new') : old }))
    const gone = (before?.pictures ?? []).filter(i => !v.pictures.some(j => j.url === i.url)).map(i => ({ small_url: i.small, url: i.url, change: 'gone' }))
    return {
      id: p.id, version: String(p.stamp), kind: what ?? 'new', kol: brief(p.kol), waiting_since: iso(p.since), publish_at: waiting ? iso(newest(p.folder.first ?? p.next.at, p.folder.videos.filter(v => v.status === 3 && v.review !== 'no'))) : null,
      live: p.live ? { published_at: iso(published(p)), grade: p.grade } : null, saves: p.saves,
      hidden: !p.live || shown(p) ? null : p.hidden ? 'kol' : 'stopped',
      rejected: p.folder.no && { ...p.folder.no, at: iso(p.folder.no.at), undo: p.undo?.stamp === p.stamp ? p.undo.row.id : null },
      text: v.text, text_before: before && before.text !== v.text ? before.text : null, pictures: [...pictures, ...gone],
      film: v.film && { url: v.film.url, poster_url: v.film.poster, change: before ? (before.film?.url === v.film.url ? 'same' : 'new') : old },
      folder: p.folder.name, videos_gone: waiting ? p.folder.gone : [],
      videos: p.folder.videos.filter(f => f.status === 3).map(f => ({ id: f.id, title: f.title, duration_sec: f.duration_sec, cover_url: f.cover_url, url: f.url, change: what && (f.seen ? 'same' : what === 'new' ? null : 'new'), reason: f.reason })),
    }
  }

  // ---- verdicts

  const kindOf = p => ({ kind: kind(p), text: (p.next ?? p.live).text, folder: p.folder.name, kol: p.kol.name })
  const grade_name = g => ['', '夯', '顶级', '人上人', 'NPC'][g]
  const FIELDS = ['live', 'next', 'seen', 'grade', 'reason', 'hidden', 'since', 'top', 'stamp']
  function setGrade(p, grade, at) {
    // Counts for the day it became 夯: an edit that keeps it does not take another place of that day.
    if (grade === 1 && !(p.live && p.grade === 1)) p.top = at
    p.grade = grade
  }
  function judge(p, { grade, reason, videos = {} }, by, at = Date.now()) {
    const row = { id: id(), post: p, at, by: by.name, by_id: by.id, ...kindOf(p), grade, reason: grade ? null : reason, undone: false }
    const before = { post: Object.fromEntries(FIELDS.map(f => [f, p[f]])), folder: { no: p.folder.no, gone: p.folder.gone, first: p.folder.first }, videos: p.folder.videos.map(v => [v, { review: v.review, reason: v.reason, seen: v.seen }]) }
    const wasLive = !!p.live, version = p.next ?? p.live
    for (const v of p.folder.videos.filter(v => v.status === 3)) {
      if (v.id in videos) Object.assign(v, videos[v.id] ? { review: 'no', reason: videos[v.id] } : { review: 'ok', reason: null })
      // With the whole of a post that is not online its videos wait on: they come back together.
      else if (v.review === 'waiting' && (grade || wasLive)) Object.assign(v, grade ? { review: 'ok' } : { review: 'no', reason })
      v.seen = true
    }
    if (grade) {
      setGrade(p, grade, at)
      if (p.next) Object.assign(p, { live: p.next, hidden: false })
      p.folder.first ??= p.live.at
    }
    if (p.next) Object.assign(p, { next: null, reason: grade ? null : reason })
    p.seen = version
    Object.assign(p.folder, { no: grade ? null : { reason, at, by: by.name }, gone: [] })
    p.stamp++
    p.undo = { before, stamp: p.stamp, row }
    verdicts.push(row)
    const single = Object.values(videos).filter(Boolean).length
    note(by.name, `审核 ${p.kol.name} 的${title(p)}：${grade ? grade_name(grade) : `不通过（${reason}）`}${single ? `，其中 ${single} 个视频不通过` : ''}`, at)
    return { id: row.id }
  }
  // Whoever asks: everything is as before this verdict, as long as nothing has happened since.
  function undo(row, by) {
    const p = row.post
    if (p.undo?.row !== row || p.undo.stamp !== p.stamp) fail(409, 'INVALID_STATE')
    const { before } = p.undo
    Object.assign(p, before.post, { undo: null })
    Object.assign(p.folder, before.folder)
    before.videos.forEach(([v, was]) => Object.assign(v, was))
    row.undone = true
    note(by.name, `撤销对 ${p.kol.name} 的${title(p)}的审核`)
  }
  // Later, on a post as it stands.
  function change(p, { grade, reason }, by) {
    const at = Date.now()
    if (grade) {
      setGrade(p, grade, at)
      if (!p.live) {
        Object.assign(p, { live: p.seen, reason: null })
        p.folder.videos.forEach(v => v.review === 'waiting' && v.seen && (v.review = 'ok'))
        p.folder.first ??= p.live.at
        p.folder.no = null
      }
    } else {
      Object.assign(p, { seen: p.live, live: null, reason })
      // Nobody sees anything of the folder, whoever has saved it included, until the post passes again.
      p.folder.videos.forEach(v => v.review === 'ok' && (v.review = 'waiting'))
      p.folder.no = { reason, at, by: by.name }
    }
    touch(p)
    verdicts.push({ id: id(), post: p, at, by: by.name, by_id: by.id, ...kindOf({ ...p, next: null, live: p.live ?? p.seen }), kind: 'change', grade, reason: grade ? null : reason, undone: false })
    note(by.name, grade ? `把 ${p.kol.name} 的${title(p)}改为 ${grade_name(grade)}` : `下架 ${p.kol.name} 的${title(p)}（${reason}）`)
  }

  // ---- figures

  // Days before today are made up: no post of the demo is that old. Today and the posts of the demo are counted.
  const START = 200, OUT = { long: 2, vinyl: 2, excel: 3 }
  const tops = Array(START).fill(0)
  const past = {}
  for (const k of kols) {
    if (k.state === 1) continue
    past[k.key] = Array.from({ length: START }, (_, d) => {
      if (k.state === 3 && d < 19) return null
      const n = Math.max(0, (OUT[k.key] ?? 4) + random(3) - 1)
      const rejected = random(3) === 0 ? 1 : 0
      const grades = [0, 0, 0, 0]
      for (let i = 0; i < n - Math.min(n, rejected); i++) {
        const g = [0, 1, 1, 2, 2, 2, 3, 3, 3, 3, 3, 3][random(12)]
        grades[g === 0 && tops[d]++ >= 3 ? 1 : g]++ // three 夯 a day, from all of them
      }
      const size = 3 + Math.log10(k.follows + 10) * 6
      return { posts: n, rejected: Math.min(n, rejected), grades, fans: Math.floor(size * (random(80) + 30) / 60), saves: n * Math.floor(size * (random(60) + 40) / 30) }
    })
  }
  const none = () => ({ posts: 0, passed: 0, rejected: 0, grades: [0, 0, 0, 0], fans: 0, saves: 0 })
  const gone = [] // judged posts that a KOL has deleted go on counting
  function figures(kol, from, to) {
    const f = none()
    for (let d = Math.max(from, midnight(now) - START * DAY); d < Math.min(to, now); d = midnight(d + 1.5 * DAY)) {
      const back = Math.round((midnight(now) - d) / DAY), p = back > 0 && past[kol.key]?.[back - 1]
      if (back === 0 && kol.state === 2 && past[kol.key]) Object.assign(f, { fans: f.fans + 3 + kol.follows % 17, saves: f.saves + 11 + kol.follows % 43 })
      if (!p) continue
      f.posts += p.posts, f.rejected += p.rejected, f.passed += p.posts - p.rejected, f.fans += p.fans, f.saves += p.saves
      p.grades.forEach((n, i) => (f.grades[i] += n))
    }
    for (const p of [...posts, ...gone]) {
      if (p.kol !== kol || p.old || p.first < from || p.first >= to || (!p.seen && !p.next.ready)) continue
      f.posts++
      if (p.live) f.passed++, f.grades[p.grade - 1]++
      else if (p.deleted || !p.next) f.rejected++
    }
    return f
  }
  function period(by, back) {
    const d = new Date(midnight(Date.now()))
    if (by === 'day') d.setDate(d.getDate() - back)
    if (by === 'week') d.setDate(d.getDate() - ((d.getDay() + 6) % 7) - 7 * back)
    if (by === 'month') d.setMonth(d.getMonth() - back, 1)
    const end = new Date(d)
    by === 'month' ? end.setMonth(end.getMonth() + 1) : end.setDate(end.getDate() + (by === 'day' ? 1 : 7))
    const two = n => String(n).padStart(2, '0')
    return { name: `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`, from: +d, to: +end }
  }
  function trend(kol, by) {
    const all = Array.from({ length: { day: 14, week: 12, month: 12 }[by] }, (_, i) => period(by, i)).filter(p => p.to > now - START * DAY)
    return { name: kol.name, items: all.map(p => ({ from: p.name, ...figures(kol, p.from, p.to) })) }
  }

  // ---- how it all stands when the demo is opened

  const [me, other] = reviewers
  const GRADES = [2, 1, 3, 4, 2, 3, 4, 3, 2, 4, 3, 1, 4, 4, 3, 2, 4, 3]
  online.filter(p => p.raw.kol !== 'demo').forEach(({ raw, json }, i) => {
    // Nobody edits a post before it is out.
    const kol = byKey[raw.kol], at = Math.min(Date.parse(json.published_at), changed.some(c => c.folder === raw.folder.title) ? now - 26 * HOUR : now)
    const { title: name, n, covered } = raw.folder
    const f = folder(kol, name, at - HOUR, Array.from({ length: n }, (_, v) => `${name.replace(/ 第.季$|（.*）/, '')} 第${v + 1}${kol.unit}`), covered ? n : 0)
    const p = post(kol, f, at, { next: version(at, raw.text, raw.images?.join(' '), raw.clip), saves: 40 + random(900), old: at < midnight(now) })
    judge(p, { grade: raw.folder.title === '一百张必听的唱片' || raw.folder.title === '馆长的猫 第一年' ? 1 : GRADES[i % GRADES.length] }, i % 3 ? me : other, Math.min(at + (20 + random(70)) * 60e3, now - 60e3 * (i + 1)))
    p.pinned = raw.pinned ?? 0
  })
  const named = name => postOf(folders.find(f => f.name === name))
  // One of the past: turned down for good reason, with another try or without.
  const send = (s, at) => {
    const kol = byKey[s.kol], f = folder(kol, s.folder, at - HOUR, s.titles, s.covers)
    return post(kol, f, at, { next: version(at, s.text, s.images, s.clip) })
  }
  for (const s of fresh) send(s, now - s.hours * HOUR)
  for (const s of changed) {
    const p = named(s.folder), at = now - s.hours * HOUR
    if (s.text !== undefined) p.next = { ...(s.images ? version(at, s.text, s.images) : { ...p.live, text: s.text }), at }
    s.titles?.forEach(t => video(p.folder, t, true, at))
    p.since = at
    touch(p)
  }
  for (const s of back) {
    const at = now - s.hours * HOUR, first = at - 21 * HOUR
    const p = send({ ...s, text: s.before }, first)
    judge(p, { grade: 0, reason: s.reason }, other, first + 2 * HOUR)
    if (s.fresh) p.folder.videos.slice(-s.fresh).forEach(v => (v.seen = false))
    if (s.repost) {
      remove(p)
      post(p.kol, p.folder, at, { next: version(at, s.text, s.images, s.clip) })
    } else Object.assign(p, { next: version(at, s.text, s.images, s.clip), reason: null, since: at, stamp: p.stamp + 1 })
  }
  // The KOL whose back office the demo opens: one post in every state.
  const sea = byKey.sea
  judge(send({ kol: 'sea', folder: '高原徒步全记录', titles: ['徒步 Day1', '徒步 Day2'], covers: 2, text: '海拔 4700 米的垭口，风大到站不住。\n想一起走的，加群 88231907。', images: 'snow9 mountain7' }, now - 30 * HOUR), { grade: 0, reason: '有广告或联系方式' }, me, now - 27 * HOUR)
  const turtle = named('海龟的一生')
  Object.assign(turtle, { next: version(now - 50 * HOUR, '一千只小海龟，只有一只能长大。\n全网最全海龟资料，独家首发！', 'turtle11 reef10 reef13'), since: now - 50 * HOUR })
  judge(turtle, { grade: 0, reason: '内容和标题不符' }, me, now - 48 * HOUR)
  const old = byKey.old, books = send({ kol: 'old', folder: '旧书里的信', titles: ['第一封', '第二封'], covers: 0, text: '在旧书里找到的信，念给你听。' }, now - 20 * DAY)
  old.state = 2
  judge(books, { grade: 4 }, other, now - 19.9 * DAY)
  books.old = true
  old.state = 3
  folder(sea, '城市夜航', now - 2 * DAY)
  for (const [days, by, what] of [
    [0.02, '方舟', '创建 KOL 街头食堂（jietou）'], [0.9, '方舟', '把 晨曦的放映室 的冷启动粉丝数从 30,000 改为 35,000'], [1.2, '方舟', '创建审核员 周宁（zhouning）'],
    [6, '方舟', '重置审核员 陈默 的密码和二步验证'], [11, '方舟', '把 图片 域名从 tupian-0.example 换成 tupian-1.example'], [19, '方舟', '停用 KOL 旧书摊，帖子一起隐藏'], [26, '方舟', '停用审核员 吴桐'],
  ]) note(by, what, now - days * DAY)

  const settings = [
    { key: 'drive', now: 'wangpan-1.example', spare: ['wangpan-2.example', 'wangpan-9.example'] },
    { key: 'find', now: 'faxian-1.example', spare: ['faxian-2.example'] },
    { key: 'static', now: 'tupian-1.example', spare: null },
    { key: 'video', now: 'bofang-1.example', spare: null },
    { key: 'mail', now: 'qiuzhu@youxiang.example', spare: ['qiuzhu2@youxiang.example'] },
  ]
  const setting_name = { drive: '网盘 域名', find: '发现 域名', static: '图片 域名', video: '播放 域名', mail: '求助邮箱' }

  // ---- the APIs

  const page = (items, query, map = x => x) => {
    const limit = Math.min(100, +(query.get('limit') || 20)), from = +(query.get('cursor') || 0)
    return { items: items.slice(from, from + limit).map(map), next_cursor: from + limit < items.length ? String(from + limit) : null }
  }
  const trim = s => (s ?? '').trim()
  const uploads = {} // upload token -> {kind, target, max}
  function upload(kind, target, max) {
    const token = `up-${id()}`
    uploads[token] = { kind, target, max }
    return { url: 'https://upload.demo/files/', token, max_bytes: max, expires_at: iso(Date.now() + DAY) }
  }
  const MB = 1024 ** 2

  function review(m, path, query, body, me) {
    let x
    if (path === '/queue') {
      const today = midnight(Date.now())
      return {
        name: me.name, items: queue().map(p => ({ id: p.id, version: String(p.stamp) })), top: posts.filter(p => p.live && p.grade === 1 && p.top >= today).length,
      }
    }
    if ((x = path.match(/^\/queue\/(\d+)$/))) {
      const p = need(posts.find(p => p.id === x[1]))
      if (!waits(p)) fail(404, 'NOT_FOUND')
      if (m === 'GET') return item(p, true)
      if (body.version !== String(p.stamp)) fail(409, 'INVALID_STATE')
      return judge(p, body, me)
    }
    if ((x = path.match(/^\/posts\/(\d+)(\/verdict)?$/))) {
      const p = need(posts.find(p => p.id === x[1]))
      if (!x[2]) return item(p, false)
      if (body.version !== String(p.stamp)) fail(409, 'INVALID_STATE')
      return change(p, body, me)
    }
    if ((x = path.match(/^\/videos\/(\d+)\/verdict$/))) {
      const p = need(posts.find(p => p.folder.videos.some(v => v.id === x[1])))
      if (!p.live) fail(409, 'INVALID_STATE')
      const v = p.folder.videos.find(v => v.id === x[1])
      Object.assign(v, body.reason ? { review: 'no', reason: body.reason } : { review: 'ok', reason: null })
      touch(p)
      return note(me.name, body.reason ? `${p.kol.name} 的视频「${v.title}」改为不通过（${body.reason}）` : `恢复 ${p.kol.name} 的视频「${v.title}」`)
    }
    if (path === '/live') return page(feed(), query, p => ({ id: p.id, kol: p.kol.name, text: p.live.text, folder: p.folder.name, published_at: iso(published(p)), grade: p.grade, saves: p.saves }))
    if ((x = path.match(/^\/verdicts\/(\d+)$/))) return undo(need(verdicts.find(v => v.id === x[1])), me)
    if (path === '/verdicts') {
      const q = trim(query.get('q')), grade = query.get('grade')
      const found = verdicts.filter(v => (!q || [v.kol, v.text, v.folder, v.by].some(t => t.includes(q))) && (!grade || String(v.grade) === grade)).sort((a, b) => b.at - a.at)
      return page(found, query, v => ({ id: v.id, post_id: v.post.deleted ? null : v.post.id, at: iso(v.at), by: v.by, kol: v.kol, text: v.text, folder: v.folder, kind: v.kind, grade: v.grade, reason: v.reason, undone: v.undone }))
    }
  }

  const account = p => ({ id: p.id, account: p.account, name: p.name, state: p.state, last_login_at: p.last_login_at })
  function make(list, body) {
    if (!trim(body.name)) fail(400, 'INVALID_ARGUMENT', 'name')
    if ([...admins, ...reviewers, ...kols].some(p => p.account === body.account)) fail(409, 'ACCOUNT_TAKEN')
    const person = { id: id(), account: body.account, name: trim(body.name), state: 1, last_login_at: null }
    list.unshift(person)
    return person
  }
  function admin(m, path, query, body, me) {
    const kol = k => ({ ...account(k), avatar_url: k.avatar_url, bio: k.bio, fans_base: k.fans_base, follows: k.follows, posts: posts.filter(p => p.kol === k).length, posts_hidden: k.state === 3 && k.posts_hidden })
    let x
    if (path === '/kols' && m === 'GET') {
      const q = trim(query.get('q'))
      return page(kols.filter(k => !q || k.name.includes(q) || k.account.includes(q)), query, kol)
    }
    if (path === '/kols') {
      const k = Object.assign(make(kols, body), { key: id(), bio: '', avatar_url: null, unit: '集', covers, fans_base: body.fans_base, follows: 0, posts_hidden: false })
      note(me.name, `创建 KOL ${k.name}（${k.account}）`)
      return reset('kol', k)
    }
    if ((x = path.match(/^\/kols\/(\d+)(\/\S+)?$/))) {
      const k = need(kols.find(k => k.id === x[1]))
      if (x[2] === '/avatar-upload') return { upload: upload('avatar', { k, by: me }, 2 * MB) }
      if (x[2] === '/stats') return trend(k, query.get('by'))
      if (x[2] === '/reset') return note(me.name, `重置 KOL ${k.name} 的密码和二步验证`), reset('kol', k)
      if (x[2] === '/stopped') {
        stop(k, body.stopped)
        k.posts_hidden = body.hide_posts
        return note(me.name, body.stopped ? `停用 KOL ${k.name}，帖子${body.hide_posts ? '一起隐藏' : '照常显示'}` : `恢复 KOL ${k.name}`)
      }
      if (m === 'PATCH') {
        const { fans_base } = body, name = trim(body.name), bio = trim(body.bio)
        if (!name) fail(400, 'INVALID_ARGUMENT', 'name')
        if (!Number.isInteger(fans_base) || fans_base < 0) fail(400, 'INVALID_ARGUMENT', 'fans_base')
        const what = [name !== k.name && `名字改为 ${name}`, bio !== k.bio && '改了简介', fans_base !== k.fans_base && `冷启动粉丝数从 ${k.fans_base.toLocaleString()} 改为 ${fans_base.toLocaleString()}`].filter(Boolean)
        if (what.length) note(me.name, `修改 KOL ${k.name}：${what.join('，')}`)
        Object.assign(k, { name, bio, fans_base })
      }
      return kol(k)
    }
    if (path === '/reviewers' && m === 'GET') return page(reviewers, query, account)
    if (path === '/reviewers') {
      const r = make(reviewers, body)
      note(me.name, `创建审核员 ${r.name}（${r.account}）`)
      return reset('review', r)
    }
    if ((x = path.match(/^\/reviewers\/(\w+)\/(reset|stopped)$/))) {
      const r = need(reviewers.find(r => r.id === x[1]))
      if (x[2] === 'reset') return note(me.name, `重置审核员 ${r.name} 的密码和二步验证`), reset('review', r)
      stop(r, body.stopped)
      return note(me.name, `${body.stopped ? '停用' : '恢复'}审核员 ${r.name}`)
    }
    if (path === '/stats') {
      const p = period(query.get('by'), +query.get('back'))
      return { from: p.name, items: kols.filter(k => past[k.key] || k.last_login_at).map(k => ({ id: k.id, name: k.name, ...figures(k, p.from, p.to) })) }
    }
    if (path === '/domains') window.__DEMO_SAY__('演示：域名里带 9 的都打不开，用它看切换失败的样子。')
    if (path === '/domains') return { items: settings.map(s => ({ ...s, spare: s.spare && [...s.spare] })) }
    if ((x = path.match(/^\/domains\/(\w+)$/))) {
      const s = need(settings.find(s => s.key === x[1]))
      if (s.spare && !s.spare.includes(body.to)) fail(400, 'INVALID_ARGUMENT')
      // The demo cannot look: an address with a 9 in it does not answer.
      if (!/^[a-z0-9-]+(\.[a-z0-9-]+)+$|@/.test(body.to) || body.to.includes('9')) fail(409, 'NOT_REACHABLE')
      note(me.name, `把 ${setting_name[s.key]}从 ${s.now} 换成 ${body.to}`)
      return void ([s.spare, s.now] = [s.spare && [...s.spare.filter(d => d !== body.to), s.now], body.to])
    }
    if (path === '/log') {
      const q = trim(query.get('q'))
      return page(log.filter(l => !q || l.who.includes(q) || l.what.includes(q)).sort((a, b) => b.at - a.at), query, l => ({ ...l, at: iso(l.at) }))
    }
  }

  // ---- the back office of a KOL

  // 5 also while its post has not been sent in, or was turned down: what has not passed is visible to nobody.
  const videoStatus = v => (v.status !== 3 ? v.status : { ok: 3, waiting: 5, no: 6 }[v.review])
  const kolVideo = v => ({ id: v.id, title: v.title, duration_sec: v.status === 3 ? v.duration_sec : null, cover_url: v.cover_url, status: videoStatus(v), size_bytes: v.size_bytes, created_at: iso(v.created_at), reason: v.reason })
  const progress = p => (!p.next.ready ? p.next.state : p.folder.videos.some(v => v.status === 2) ? 2 : 4)
  function kolPost(p) {
    const v = p.live ?? p.next ?? p.seen
    return {
      id: p.id, text: v.text, media_type: v.type, image_small_urls: v.pictures.map(i => i?.small ?? ''), video_url: v.film?.url ?? null, folder: { id: p.folder.id, name: p.folder.name },
      published_at: p.live ? iso(published(p)) : null, pinned: !!p.pinned, status: p.live ? (p.hidden ? 6 : 5) : p.next ? progress(p) : 7,
      edit_status: !p.live ? null : p.next ? progress(p) : p.reason ? 7 : null, reason: p.reason,
    }
  }
  // A new version, whose missing files (null) are on their way.
  function draft(body, kept) {
    const { media_type: type, media_count: count } = body
    if (!type && !trim(body.text)) fail(400, 'INVALID_ARGUMENT', 'text')
    if (count < [0, 1, 1][type] || count > [0, 9, 1][type]) fail(400, 'INVALID_ARGUMENT', 'media_count')
    const media = [...kept, ...Array(count - kept.length).fill(null)]
    return { at: Date.now(), ready: count === kept.length, state: 1, text: trim(body.text), type, pictures: type === 1 ? media : [], film: type === 2 ? media[0] : null }
  }
  const files = (p, v) => (v.type === 2 ? [v.film] : v.pictures).flatMap((f, n) => (f ? [] : upload('post', { p, v, n }, (v.type === 2 ? 50 : 20) * MB)))
  function kol(m, path, query, body, me) {
    const mine = folders.filter(f => f.kol === me)
    const findVideo = vid => { const f = need(mine.find(f => f.videos.some(v => v.id === vid))); return [f, f.videos.find(v => v.id === vid)] }
    const changedFolder = f => {
      const p = postOf(f)
      if (!p) return
      if (!pending(p)) p.since = Date.now() // else it has waited longer already
      touch(p)
    }
    let x
    if (path === '/me' && m === 'PATCH') {
      if (!trim(body.name)) fail(400, 'INVALID_ARGUMENT', 'name')
      Object.assign(me, { name: trim(body.name), bio: trim(body.bio) })
    }
    if (path === '/me') return { id: me.id, account: me.account, name: me.name, bio: me.bio, avatar_url: me.avatar_url, fans_base: me.fans_base, fans: me.fans_base + me.follows }
    if (path === '/me/avatar-upload') return { upload: upload('avatar', { k: me }, 2 * MB) }
    if (path === '/stats') {
      const t = trend(me, query.get('by'))
      return { ...t, items: t.items.map(({ grades, ...f }) => f) } // a KOL is not told
    }
    if (path === '/folders' && m === 'GET') return page([...mine].sort((a, b) => b.created_at - a.created_at), query, f => ({ id: f.id, name: f.name, post_id: postOf(f)?.id ?? null, created_at: iso(f.created_at) }))
    if (path === '/folders') {
      if (!trim(body.name)) fail(400, 'INVALID_ARGUMENT', 'name')
      const f = folder(me, trim(body.name), Date.now())
      return { id: f.id, name: f.name }
    }
    if ((x = path.match(/^\/folders\/(\d+)$/))) {
      const f = need(mine.find(f => f.id === x[1]))
      if (m === 'PATCH') {
        if (!trim(body.name)) fail(400, 'INVALID_ARGUMENT', 'name')
        f.name = trim(body.name)
        return { id: f.id, name: f.name }
      }
      if (postOf(f)) fail(409, 'FOLDER_HAS_POST')
      return void folders.splice(folders.indexOf(f), 1)
    }
    if ((x = path.match(/^\/folders\/(\d+)\/(videos|video-order)$/))) {
      const f = need(mine.find(f => f.id === x[1]))
      if (x[2] === 'video-order') {
        if (body.video_ids.length !== f.videos.length || body.video_ids.some(v => !f.videos.some(w => w.id === v))) fail(409, 'INVALID_STATE')
        return void f.videos.sort((a, b) => body.video_ids.indexOf(a.id) - body.video_ids.indexOf(b.id))
      }
      if (m === 'GET') return page(f.videos, query, kolVideo)
      if (!trim(body.title)) fail(400, 'INVALID_ARGUMENT', 'title')
      const v = video(f, trim(body.title), false, Date.now(), { status: 1, size_bytes: body.size_bytes })
      return { video: kolVideo(v), upload: upload('video', { f, v, changedFolder }, body.size_bytes) }
    }
    if ((x = path.match(/^\/videos\/(\d+)(\/cover-upload)?$/))) {
      const [f, v] = findVideo(x[1])
      if (x[2]) return { upload: upload('cover', v, 20 * MB) }
      if (m === 'PATCH') {
        if (!trim(body.title)) fail(400, 'INVALID_ARGUMENT', 'title')
        v.title = trim(body.title)
        return kolVideo(v)
      }
      f.videos.splice(f.videos.indexOf(v), 1)
      if (v.seen) f.gone = [...f.gone, v.title]
      const p = postOf(f)
      return void (p && touch(p))
    }
    if (path === '/posts' && m === 'GET') return page(posts.filter(p => p.kol === me).sort((a, b) => (b.next ?? b.seen).at - (a.next ?? a.seen).at), query, kolPost)
    if (path === '/posts') {
      const f = need(mine.find(f => f.id === body.folder_id))
      if (postOf(f)) fail(409, 'FOLDER_HAS_POST')
      const v = draft(body, []), p = post(me, f, Date.now(), { next: v })
      return { post: kolPost(p), uploads: files(p, v) }
    }
    if ((x = path.match(/^\/posts\/(\d+)(\/hidden|\/pinned)?$/))) {
      const p = need(posts.find(p => p.id === x[1] && p.kol === me))
      if (x[2] === '/pinned') return void (p.pinned = body.pinned ? Date.now() : 0)
      if (x[2] === '/hidden') return p.live ? void Object.assign(p, { hidden: body.hidden, undo: null }) : fail(409, 'INVALID_STATE') // an undo must not show it again
      if (m === 'DELETE') return remove(p)
      const from = p.live ?? p.next ?? p.seen
      const v = draft(body, body.keep.map(k => (from.type === 2 ? from.film : from.pictures[k])))
      if (!pending(p)) p.since = Date.now()
      Object.assign(p, { next: v, reason: null })
      touch(p)
      return { post: kolPost(p), uploads: files(p, v) }
    }
  }
  function remove(p) {
    posts.splice(posts.indexOf(p), 1)
    p.deleted = true
    if (!p.seen) return
    gone.push(p)
    p.folder.before = p.seen
  }

  // What the worker does with a file that has arrived. Answers an error status, or nothing.
  const isImage = async blob => {
    const s = String.fromCharCode(...new Uint8Array(await blob.slice(0, 12).arrayBuffer()))
    return s.startsWith('\xff\xd8\xff') || s.startsWith('\x89PNG') || (s.startsWith('RIFF') && s.slice(8, 12) === 'WEBP')
  }
  async function arrived(token, blob) {
    const { kind, target } = uploads[token]
    if (kind === 'video') {
      const { f, v, changedFolder } = target
      Object.assign(v, { status: 2, sent: Date.now() })
      changedFolder(f)
      return void setTimeout(() => ((v.status = 3), changedFolder(f)), 8000)
    }
    const picture = kind !== 'post' || target.v.type === 1
    if (picture && !(await isImage(blob))) {
      if (kind === 'post') target.v.state = 3
      return 415
    }
    const url = URL.createObjectURL(blob)
    if (kind === 'avatar') {
      target.k.avatar_url = url
      return void (target.by && note(target.by.name, `更换 KOL ${target.k.name} 的头像`))
    }
    if (kind === 'cover') return void (target.cover_url = url)
    const { p, v, n } = target
    if (p.next !== v) return 404 // a newer edit has taken its place, or the post is gone
    if (picture) {
      const { width, height } = await createImageBitmap(blob)
      v.pictures[n] = { small: url, url, size: [width, height] }
      v.ready = !v.pictures.includes(null)
    } else {
      v.state = 2
      v.film = { url, poster: null, size: [640, 360] }
      setTimeout(() => ((v.ready = true), touch(p)), 5000)
    }
    touch(p)
  }

  // ---- the 发现 page: nobody is logged in there

  function find(path, query) {
    const kol = path.match(/^\/kols\/(\d+)$/)
    if (kol) {
      const k = need(kols.find(k => k.id === kol[1]))
      return { ...brief(k), bio: k.bio, fans: k.fans_base + k.follows, followed: false }
    }
    if (path !== '/feed') fail(401, 'UNAUTHENTICATED')
    const of = query.get('kol_id')
    const list = of ? feed().filter(p => p.kol.id === of).sort((a, b) => b.pinned - a.pinned || published(b) - published(a)) : feed()
    return page(list, query, p => {
      const { live: v } = p, urls = v.pictures.map(i => i.url)
      return {
        id: p.id, kol: brief(p.kol), text: v.text, media_type: v.type, image_urls: urls, image_small_urls: urls, video_url: v.film?.url ?? null, video_poster_url: v.film?.poster ?? null,
        media_sizes: (v.film ? [v.film] : v.pictures).map(({ size: [width, height] }) => ({ width, height })), folder: { id: p.folder.id, name: p.folder.name }, pinned: !!p.pinned, published_at: iso(published(p)),
      }
    })
  }

  async function answer(office, method, path, body, token) {
    await new Promise(r => setTimeout(r, 120))
    const [route, q] = path.split('?'), query = new URLSearchParams(q)
    try {
      let out
      if (office === 'find') out = find(route, query)
      else if (route.startsWith('/login')) out = login(office, route, body)
      else {
        const session = sessions[token]
        if (!session || session.office !== office) fail(401, 'UNAUTHENTICATED')
        out = { review, admin, kol }[office](method, route, query, body, session.person)
      }
      // As over a network: nobody holds the server's own objects.
      return { status: out === undefined ? 204 : 200, body: out === undefined ? null : JSON.stringify(out) }
    } catch (e) {
      if (!e.status) throw e
      return { status: e.status, body: JSON.stringify(e.body) }
    }
  }

  // What the bar of the demo can make happen, to the post with this id or to nobody's in particular.
  let sent = 0
  const act = {
    more() {
      const s = more[sent++ % more.length]
      send({ ...s, folder: sent > more.length ? `${s.folder} ${sent}` : s.folder }, Date.now())
      return `${byKey[s.kol].name} 刚发了一条，排在待审核的最后面。`
    },
    edit(pid) {
      const p = posts.find(p => p.id === pid)
      const from = p.next ?? p.live
      p.next = { ...from, text: `${from.text}\n（刚刚补充：第三集的声音已经修好了）`.trim(), at: Date.now() }
      touch(p)
      return 'KOL 改了正文。最多 5 秒，审核台会自己换成新的内容；在那之前按 1–5，结果不会生效。'
    },
    remove(pid) {
      remove(posts.find(p => p.id === pid))
      return 'KOL 删了这条。最多 5 秒，审核台会自己换下一条。'
    },
    other(pid) {
      judge(posts.find(p => p.id === pid), { grade: 3 }, other)
      return '陈默 先审完了这条，定为人上人。先提交的算数，你这边会自己换下一条。'
    },
  }
  return { answer, arrived, uploads, act, id, enter, first: { review: me, admin: admins[0], kol: sea } }
})()
