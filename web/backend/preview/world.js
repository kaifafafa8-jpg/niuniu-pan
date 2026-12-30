// Preview only, never in a production build: one server in memory behind the user's phone (the shell with the 发现 page in
// it) and the three back offices, so that what a KOL sends in appears at the review desk, what passes there in 推荐, and
// what is bought there in 网盘. Posts and reviews follow the chapter "发帖、审核、用户看到什么" of docs/contract.md, K1, R1, V1
// and the like are its numbers. Orders, which the server does not take yet, are as in its M6. Other checks are simplified.
// Runs in the outer page.
window.__WORLD__ = (function () {
  const HOUR = 3600e3, DAY = 24 * HOUR, now = Date.now()
  const iso = ms => new Date(ms).toISOString()
  const midnight = ms => new Date(ms).setHours(0, 0, 0, 0)
  const { photos, clips } = window.__DEMO_MEDIA__
  const { out: ready, fresh, changed, back, more } = window.__SAMPLES__
  const blob = (data, type) => URL.createObjectURL(new Blob([Uint8Array.from(atob(data), c => c.charCodeAt(0))], { type }))
  const films = Object.fromEntries(Object.entries(window.__DEMO_FILMS__).map(([key, [sec, data, still]]) =>
    [key, { sec, url: blob(data, 'video/mp4'), still: blob(still, 'image/webp') }]))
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
  const { kols: people, posts: samples } = window.__DEMO_POSTS__
  const kols = Object.keys(logins).map(key => {
    const i = samples.find(p => p.raw.kol === key).json.kol.id
    const k = people.find(p => p.id === i)
    const follows = Math.floor(k.fans * (random(30) + 4) / 100)
    return { id: i, key, account: logins[key], name: k.name, bio: k.bio, avatar_url: k.avatar_url, unit: k.unit, covers: k.covers, fans_base: k.fans - follows, follows, state: 2, hide_posts: false, last_login_at: iso(now - (1 + random(40)) * HOUR) }
  })
  kols.push(
    { id: '21', key: 'new', account: 'jietou', name: '街头食堂', bio: '', avatar_url: null, unit: '集', fans_base: 3000, follows: 0, state: 1, hide_posts: false, last_login_at: null },
    { id: '22', key: 'old', account: 'jiushutan', name: '旧书摊', bio: '收旧书，讲旧事。', avatar_url: null, unit: '期', fans_base: 5000, follows: 212, state: 2, hide_posts: false, last_login_at: iso(now - 19 * DAY) },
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
      if (body.password === person.temporary) fail(400, 'INVALID_ARGUMENT', 'password')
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

  // ---- posts with their folders

  const posts = [], verdicts = [], log = []
  // What is ready when the demo is opened was written at another time than now, by the same writes.
  let past_time = null
  const time = () => past_time ?? Date.now()
  function on(at, act) {
    past_time = at
    const made = act()
    past_time = null
    return made
  }
  const note = (person, what) => log.push({ id: id(), at: time(), who: person.name, what })
  const demand = ok => ok || fail(409, 'INVALID_STATE')

  // What a KOL wrote, as saved once. files: null where one is still to come. status: 1 uploading, 2 processed, 3 failed,
  // 4 complete.
  const version = (text, type, files) => ({ id: id(), at: time(), status: files.includes(null) ? 1 : 4, text, type, files })
  const picture = key => ({ key, small: photos[key].url, url: photos[key].url, size: photos[key].size })
  const short = key => ({ key, url: clips[key].url, poster: clips[key].poster, size: clips[key].size })
  const words = (text, images, clip) => (clip ? version(text, 2, [short(clip)]) : images ? version(text, 1, images.split(' ').map(picture)) : version(text, 0, []))

  // The four questions, and what follows from them.
  const W = p => p.draft ?? p.live
  const online = p => !!p.live && p.down_reason === null
  const count = (p, ...statuses) => p.videos.filter(v => statuses.includes(v.status)).length
  const submission = p => ({
    uploading: W(p).status === 1 || count(p, 1) > 0,
    own_failed: W(p).status === 3,
    processing: W(p).status === 2 || count(p, 2) > 0,
    nothing: p.live ? !p.draft && p.down_reason === null && !count(p, 2, 5) : p.kind !== 'plain' && !count(p, 2, 3, 5),
  })
  function canSend(p) {
    const s = submission(p)
    return !p.sent && !s.uploading && !s.own_failed && !s.nothing
  }
  function canJudge(p) {
    const s = submission(p)
    return !!p.sent && p.kol.state !== 3 && !s.processing && !s.own_failed && !s.nothing
  }
  function dead(p) {
    const s = submission(p)
    return !!p.sent && !s.processing && (s.own_failed || s.nothing)
  }
  const listOf = p => (online(p) ? (p.hidden ? 'hidden' : 'published') : p.sent ? 'waiting' : p.reason !== null || p.down_reason !== null ? 'rejected' : 'draft')
  const red = p => count(p, 4, 6) > 0 || W(p).status === 3 || p.down_reason !== null || (!p.sent && p.reason !== null)
  const stamp = (p, sent = p.sent) => [sent, p.live?.id, p.draft?.id, p.down_reason, ...p.videos.filter(v => v.status !== 4).map(v => v.id).sort()].join('|')

  // Every write ends with this.
  function settle(p) {
    if (!online(p)) return p
    p.videos.forEach(v => v.status === 3 && (v.ready_at ??= time()))
    if (!p.draft && !count(p, 1, 2, 4, 5)) p.reason = null
    return p
  }

  // ---- the writes of a KOL

  // kind: resource, plain (without a folder) or paid. media: what the folder holds, video or picture. shelf: the place in
  // 付费精品, the highest first; a paid post gets one when it goes online for the first time.
  let shelves = 0
  function create(kol, folder_name, draft, { kind = 'resource', media = 'video', price = null } = {}) { // K1
    posts.push({ id: id(), kol, kind, media: kind === 'plain' ? null : media, price, shelf: 0, folder_name, live: null, draft, sent: null, reason: null, down_reason: null, hidden: false, grade: null, published: null, pinned: 0, saves: 0, videos: [] })
    return posts.at(-1)
  }
  function save(p, draft) { // K2
    demand(!p.sent)
    p.draft = draft
    return settle(p)
  }
  function drop(p) { // K3
    demand(!p.sent && p.live && p.draft)
    p.draft = null
    return settle(p)
  }
  function send(p) { // K4
    if (p.sent) return p
    demand(canSend(p))
    p.sent = time()
    return settle(p)
  }
  function cancel(p) { // K5
    p.sent = null
    return settle(p)
  }
  function remove(p) { // K6
    demand(!p.sent && !p.live)
    posts.splice(posts.indexOf(p), 1)
  }
  function addVideo(p, title, covered, more) { // K10
    demand(!p.sent && p.media)
    const { kol } = p, film = films[kol.key] ?? films.show
    // Every folder starts with another one.
    const cover = photos[kol.covers[(posts.filter(o => o.kol === kol).length + p.videos.length) % kol.covers.length]]
    if (p.media === 'picture') {
      p.videos.push({ id: id(), post: p, title, duration_sec: null, url: cover.url, size: cover.size, still: cover.url, status: 5, reason: null, ready_at: null, size_bytes: 3e6 + random(90) * 1e5, created_at: time(), ...more })
      return p.videos.at(-1)
    }
    // status: 1 uploading, 2 being transcoded, 3 passed, 4 failed, 5 not reviewed, 6 turned down.
    p.videos.push({ id: id(), post: p, title, duration_sec: film.sec, url: film.url, own: covered ? cover.url : null, still: film.still, status: 5, reason: null, ready_at: null, size_bytes: film.sec * 21e4 + random(9) * 1e6, created_at: time(), ...more })
    return p.videos.at(-1)
  }
  // Covers. Of a video: the KOL's own, else a frame from its middle, taken when it was processed. Of a folder: the KOL's own,
  // else that of its first file, as users see the folder; before anything has passed, the first that will. null: there is
  // none, and the page shows the same picture everywhere.
  const cover = v => v?.own ?? (v && [3, 5, 6].includes(v.status) ? v.still : null) ?? null
  const front = p => p.own ?? cover(p.videos.find(v => v.status === 3) ?? p.videos.find(v => v.status === 5))
  function deleteVideo(v) { // K11
    demand(!(v.post.sent && [2, 5].includes(v.status)))
    v.post.videos.splice(v.post.videos.indexOf(v), 1)
    settle(v.post)
  }

  // ---- the writes of the reviewers and of the system

  const GRADE = ['不通过', '顶级', '人上人', 'NPC']
  const label = p => ` ${p.kol.name} 的《${p.folder_name || [...p.live?.text ?? W(p).text].slice(0, 12).join('')}》`
  const record = (p, by, action, more) => verdicts.push({ id: id(), at: time(), by, post: p, kol: p.kol, action, grade: null, reason: null, text: (p.live ?? p.draft).text, undone: null, ...more })
  const last = (p, standing) => verdicts.findLast(v => v.post === p && v.action === 1 && !(standing && v.undone))

  function judge(p, grade, by, reason = null, marks = {}) { // R1
    const seen = p.videos.filter(v => [3, 5, 6].includes(v.status)), marked = seen.filter(v => v.id in marks && v.status !== 6)
    const passing = seen.filter(v => v.status !== 6 && !marked.includes(v))
    demand(canJudge(p) && marked.length === Object.keys(marks).length && (!grade || p.live || p.kind === 'plain' || passing.length))
    const { sent } = p, { text, type, files } = W(p)
    record(p, by, 1, { grade, reason, text, type, sent, stamp: stamp(p), media: files.map(f => f.key), videos: seen.map(v => ({ id: v.id, title: v.title, before: v.status, reason: marked.includes(v) ? marks[v.id] : null })) })
    note(by, `审核${label(p)}：${GRADE[grade]}${grade ? '' : `（${reason}）`}${marked.length ? `，其中 ${marked.length} ${p.media === 'picture' ? '张图片' : '个视频'}不通过` : ''}`)
    marked.forEach(v => Object.assign(v, { status: 6, reason: marks[v.id] }))
    Object.assign(p, { sent: null, reason })
    if (grade) {
      const fresh = passing.filter(v => v.status === 5)
      if (!p.published || fresh.length) p.published = sent
      fresh.forEach(v => (v.status = 3))
      Object.assign(p, { live: W(p), draft: null, down_reason: null, grade })
      if (p.kind === 'paid') p.shelf ||= ++shelves
    }
    settle(p)
  }
  function regrade(p, grade, by) { // R2
    demand(p.live && p.grade !== grade)
    p.grade = grade
    record(p, by, 4, { grade })
    note(by, `改等级${label(p)}：${GRADE[grade]}`)
    settle(p)
  }
  function takeDown(p, reason, by) { // R3
    demand(online(p))
    p.down_reason = reason
    record(p, by, 2, { grade: 0, reason })
    note(by, `下架${label(p)}：${reason}`)
    settle(p)
  }
  function putBack(p, by) { // R4
    demand(p.down_reason !== null)
    p.down_reason = null
    record(p, by, 3, { grade: p.grade })
    note(by, `恢复${label(p)}`)
    settle(p)
  }
  function judgeVideo(v, reason, by) { // R5
    demand(v.status === (reason ? 3 : 6))
    Object.assign(v, { status: reason ? 6 : 3, reason })
    record(v.post, by, 5, { grade: reason ? 0 : null, reason, video: v, title: v.title })
    note(by, `把${label(v.post)}里的《${v.title}》${reason ? `判为不通过：${reason}` : '放回'}`)
    settle(v.post)
  }
  // Whether a refusal can be taken back, or what is in the way.
  const undoable = (p, was) => (was.undone ? 'undone' : p.sent ? 'waiting' : stamp(p, was.sent) !== was.stamp ? 'changed' : 'yes')
  function undo(was, by) { // R6
    const p = was.post
    demand(posts.includes(p) && was === last(p) && !was.grade && undoable(p, was) === 'yes')
    const alone = verdicts.slice(verdicts.indexOf(was)).filter(v => v.action === 5).map(v => v.video)
    for (const { id, before, reason } of was.videos) {
      const v = p.videos.find(v => v.id === id)
      if (reason && !alone.includes(v)) Object.assign(v, { status: before, reason: null })
    }
    p.sent = was.sent
    was.undone = { at: iso(time()), by: by.name }
    note(by, `撤回${label(p)}的不通过，放回队列`)
    settle(p)
  }
  const cancelDead = () => posts.filter(dead).forEach(cancel) // V1: every minute on the server, here more often: who wants to wait
  setInterval(cancelDead, 10e3)

  // ---- what users see

  const HOURS = [0, 12, 0, 0]
  const listed = p => online(p) && !p.hidden && !p.kol.hide_posts
  const newestFirst = (a, b) => b.published - a.published
  const rank = p => p.published + HOURS[p.grade] * HOUR
  // 推荐: NPC is only for those who follow the KOL, and for his page.
  const feed = () => posts.filter(p => listed(p) && p.grade !== 3).sort((a, b) => rank(b) - rank(a))
  const queue = () => posts.filter(canJudge).sort((a, b) => a.sent - b.sent)
  const brief = k => ({ id: k.id, name: k.name, avatar_url: k.avatar_url })

  // ---- what a reviewer sees of a post

  const KINDS = ['resource', 'plain', 'paid']
  // What the KOL has posted on the day of this post, in Beijing: that of its publish time as it will be once it has passed.
  // For each kind: posts, 不通过, 顶级, 人上人, NPC. What stands there by the time it was sent in has no verdict yet.
  const unjudged = p => p.sent && (!p.published || count(p, 2, 5))
  function dayOf(p) {
    const at = q => (unjudged(q) ? q.sent : q.published ?? last(q)?.sent), day = q => at(q) && new Date(at(q) + 8 * HOUR).toISOString().slice(0, 10)
    const date = day(p), mine = posts.filter(q => q.kol === p.kol && day(q) === date)
    const tally = (all, list = all.filter(q => !unjudged(q))) => [all.length, list.filter(q => !online(q)).length, ...[1, 2, 3].map(g => list.filter(q => online(q) && q.grade === g).length)]
    return date ? { date, n: Object.fromEntries(KINDS.map(kind => [kind, tally(mine.filter(q => q.kind === kind))])) } : null
  }

  // v: which content. was: the verdict that it is compared to.
  function item(p, v, was) {
    const change = same => (was ? (same ? 'same' : 'new') : null)
    const [first] = v.files, film = v.type === 2
    return {
      id: p.id, kol: brief(p.kol), kind: p.kind, media: p.media, price: p.price, day: dayOf(p), folder: p.folder_name, cover_url: front(p), online: online(p), grade: p.grade, published_at: p.published && iso(p.published), down_reason: p.down_reason,
      hidden: p.hidden ? 'kol' : p.kol.hide_posts ? 'stopped' : null, saves: p.kind === 'paid' ? buyers(p) : p.saves, waiting_since: p.sent && iso(p.sent), text: v.text,
      pictures: film ? [] : v.files.map(f => ({ small_url: f?.small ?? null, url: f?.url ?? null, change: change(was?.media.includes(f?.key)) })),
      film: film && first ? { url: first.url, poster_url: first.poster, change: change(was?.media.includes(first.key)) } : null,
      videos: p.videos.filter(v => [3, 5, 6].includes(v.status)).map(v => ({ id: v.id, title: v.title, status: v.status, duration_sec: v.duration_sec, cover_url: cover(v), picture_url: p.media === 'picture' ? v.url : null, change: change(was?.videos.some(w => w.id === v.id)), reason: v.reason })),
      stamp: null, label: null, rejected: null, text_before: null, pictures_gone: 0, films_gone: 0, videos_gone: [], refusal: null,
    }
  }
  const refused = v => ({ reason: v.reason, at: iso(v.at), by: v.by.name })
  function onDesk(p) {
    const was = last(p, true), v = W(p), gone = was ? was.media.filter(key => !v.files.some(f => f.key === key)).length : 0
    return {
      ...item(p, v, was), stamp: stamp(p), label: p.live ? 'change' : was ? 'again' : 'new', rejected: was && !was.grade ? refused(was) : null,
      text_before: was && was.text !== v.text ? was.text : null, pictures_gone: was?.type === 2 ? 0 : gone, films_gone: was?.type === 2 ? gone : 0,
      videos_gone: was ? was.videos.filter(w => !p.videos.some(v => v.id === w.id)).map(w => w.title) : [],
    }
  }
  function inHistory(p) {
    const was = last(p)
    return { ...item(p, p.live ?? p.draft), refusal: was && !was.grade ? { id: was.id, ...refused(was), undo: undoable(p, was) } : null }
  }
  // The label is that of the submission when it was judged.
  function row(v) {
    const before = verdicts.filter(e => e.post === v.post && e.action === 1 && e.id < v.id), there = posts.includes(v.post)
    return {
      id: v.id, post_id: there ? v.post.id : null, kind: v.post.kind, at: iso(v.at), by: v.by.name, kol: v.kol.name, text: v.text, folder: there ? v.post.folder_name : null, action: v.action,
      label: v.action !== 1 ? null : before.some(e => e.grade) ? 'change' : before.some(e => !e.undone) ? 'again' : 'new', video: v.title ?? null, grade: v.grade, reason: v.reason, undone: v.undone,
    }
  }

  // ---- figures

  // Days before today are made up: no post of the demo is that old. Today and the posts of the demo are counted.
  const START = 200, OUT = { long: 2, vinyl: 2, excel: 3 }
  const past = {}
  for (const k of kols) {
    if (k.state === 1) continue
    past[k.key] = Array.from({ length: START }, (_, d) => {
      if (k.state === 3 && d < 19) return null
      const n = Math.max(0, (OUT[k.key] ?? 4) + random(3) - 1)
      const rejected = random(3) === 0 ? 1 : 0
      const grades = [0, 0, 0]
      for (let i = 0; i < n - Math.min(n, rejected); i++) grades[[0, 1, 1, 1, 2, 2, 2, 2, 2, 2][random(10)]]++
      const size = 3 + Math.log10(k.follows + 10) * 6
      return { posts: n, rejected: Math.min(n, rejected), grades, fans: Math.floor(size * (random(80) + 30) / 60), saves: n * Math.floor(size * (random(60) + 40) / 30) }
    })
  }
  const none = () => ({ posts: 0, passed: 0, rejected: 0, grades: [0, 0, 0], fans: 0, saves: 0 })
  function figures(kol, from, to) {
    const f = none()
    for (let d = Math.max(from, midnight(now) - START * DAY); d < Math.min(to, now); d = midnight(d + 1.5 * DAY)) {
      const back = Math.round((midnight(now) - d) / DAY), p = back > 0 && past[kol.key]?.[back - 1]
      if (back === 0 && kol.state === 2 && past[kol.key]) Object.assign(f, { fans: f.fans + 3 + kol.follows % 17, saves: f.saves + 11 + kol.follows % 43 })
      if (!p) continue
      f.posts += p.posts, f.rejected += p.rejected, f.passed += p.posts - p.rejected, f.fans += p.fans, f.saves += p.saves
      p.grades.forEach((n, i) => (f.grades[i] += n))
    }
    // By post: the time it was sent in first, and what it is now. One that was not sent in does not count.
    for (const p of new Set([...posts, ...verdicts.map(v => v.post)])) {
      const sent = verdicts.find(v => v.post === p && v.action === 1)?.sent ?? p.sent
      if (p.kol !== kol || p.old || !sent || sent < from || sent >= to) continue
      f.posts++
      if (last(p, true)) online(p) ? (f.passed++, f.grades[p.grade - 1]++) : f.rejected++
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
  const ago = (hours, act) => on(now - hours * HOUR, act)
  // One hour before it is sent in, a post with its videos is there.
  const write = (kol, name, content, titles, covers, made) => {
    const p = create(byKey[kol], name, content(), made)
    titles.forEach((title, i) => addVideo(p, title, i < covers))
    return p
  }
  // pictures: what a folder of pictures holds.
  const addPictures = (p, keys) => keys.split(' ').forEach(key => addVideo(p, `IMG_${4100 + p.videos.length * 3}.jpg`, true, { url: photos[key].url, still: photos[key].url, size: photos[key].size }))
  const fromSample = (s, hours) => ago(hours, () => {
    const p = write(s.kol, s.folder ?? '', () => words(s.text, s.images, s.clip), s.titles ?? [], s.covers ?? 99, { kind: s.kind, price: s.price, media: s.pictures ? 'picture' : 'video' })
    if (s.pictures) addPictures(p, s.pictures)
    return p
  })
  const GRADES = [1, 2, 3, 3, 2, 3, 3, 2, 3, 1, 3, 2, 3, 3, 2, 3, 3, 2]
  samples.filter(p => p.raw.kol !== 'demo').forEach(({ raw, json }, i) => {
    // Nobody edits a post before it is out.
    const kol = byKey[raw.kol], at = Math.min(Date.parse(json.published_at), changed.some(c => c.folder === raw.folder.title) ? now - 26 * HOUR : now)
    const { title: name, n, covered } = raw.folder
    const p = on(at - HOUR, () => write(raw.kol, name, () => words(raw.text, raw.images?.join(' '), raw.clip), Array.from({ length: n }, (_, v) => `${name.replace(/ 第.季$|（.*）/, '')} 第${v + 1}${kol.unit}`), covered ? n : 0))
    on(at, () => send(p))
    on(Math.min(at + (20 + random(70)) * 60e3, now - 60e3 * (i + 1)), () => judge(p, name === '一百张必听的唱片' || name === '馆长的猫 第一年' ? 1 : GRADES[i % GRADES.length], i % 3 ? me : other))
    Object.assign(p, { saves: 40 + random(900), old: at < midnight(now), pinned: raw.pinned ?? 0 })
  })
  const named = name => posts.find(p => p.folder_name === name)
  for (const s of ready) {
    const p = fromSample(s, s.hours + 1)
    ago(s.hours, () => send(p))
    ago(s.hours - 0.4, () => judge(p, s.grade, s.hours % 2 < 1 ? me : other, s.grade ? null : s.reason))
    Object.assign(p, { saves: 30 + random(500), sold: s.sold ?? 0 })
  }
  for (const s of fresh) {
    const p = fromSample(s, s.hours + 1)
    ago(s.hours, () => send(p))
  }
  for (const s of changed) ago(s.hours, () => {
    const p = named(s.folder)
    if (s.text !== undefined) save(p, s.images ? words(s.text, s.images) : version(s.text, p.live.type, p.live.files))
    s.titles?.forEach(title => addVideo(p, title, true))
    send(p)
  })
  // Judged once, and here again: turned down, or passed and taken down later, then changed and sent in once more.
  for (const s of back) {
    const hours = s.hours + 21, n = s.titles.length - (s.added ?? 0)
    const p = fromSample({ ...s, text: s.before, titles: s.titles.slice(0, n) }, hours + 1)
    ago(hours, () => send(p))
    ago(hours - 2, () => judge(p, s.saves ? 2 : 0, other, s.saves ? null : s.reason))
    if (s.saves) ago(hours - 9, () => takeDown(p, s.reason, me))
    p.saves = s.saves ?? 0
    ago(s.hours, () => {
      save(p, words(s.text, s.images, s.clip))
      s.titles.slice(n).forEach(title => addVideo(p, title, true))
      send(p)
    })
  }

  // The KOL whose back office the demo opens: every list has something in it, and every state stands somewhere.
  const sea = byKey.sea
  const mine = (hours, folder, titles, text, images) => fromSample({ kol: 'sea', folder, titles, covers: 1, text, images }, hours)
  mine(0.3, '海獭的一天', [], '海獭睡觉的时候会牵着手，怕漂散了。')
  // Sent in while its second video is still being processed: that takes until 20 seconds after the demo was opened.
  const night = mine(0.6, '夜潜', ['夜潜（上）', '夜潜（下）'], '晚上的海和白天是两个地方。', 'jelly13 jelly16')
  night.videos[1].status = 2
  ago(0.1, () => send(night))
  // One of its videos could not be processed: it can be sent in all the same.
  mine(3.2, '珊瑚白化', ['珊瑚白化（上）', '珊瑚白化（中）', '珊瑚白化（下）'], '白化不是死亡，是珊瑚在求救。', 'reef13 reef10').videos[1].status = 4
  // Sent in with one that could not be processed: the reviewers get the other one.
  const kelp = mine(3.5, '海藻森林', ['海藻森林（上）', '海藻森林（下）'], '海底也有森林，一天能长半米。', 'reef10 jelly13')
  kelp.videos[1].status = 4
  ago(3, () => send(kelp))
  // Sent in, and then its only video could not be processed: nobody could judge it, so it is no longer sent in.
  const wreck = mine(2.5, '沉船', ['沉船'], '沉下去八十年，成了鱼的房子。', 'jelly5')
  wreck.videos[0].status = 2
  ago(2, () => send(wreck))
  wreck.videos[0].status = 4
  ago(1.9, cancelDead)
  // A picture of its own never arrived, and one that is broken.
  const octopus = mine(3, '章鱼的九个大脑', ['九个大脑（上）', '九个大脑（下）'], '一条手臂一个脑，剩下一个管开会。', 'reef13 jelly5 turtle17')
  octopus.draft.files[2] = null
  octopus.draft.status = 1
  const plankton = mine(4, '会发光的浪', ['会发光的浪'], '不是污染，是浮游生物受了惊。', 'jelly16 jelly5')
  plankton.draft.files[1] = null
  plankton.draft.status = 3
  ago(5.5, () => write('sea', '沉船内部 360 度', () => words('第一次有人把相机带进去。', 'jelly5'), [], 0, { kind: 'paid', price: 35, media: 'picture' }))
  ago(0.2, () => write('sea', '', () => words('船修好了，周五出海。'), [], 0, { kind: 'plain' }))
  // No frame could be taken out of the second one.
  mine(26, '潮间带', ['退潮之后', '石头底下'], '退潮以后的四个小时，石头底下比海里还热闹。', 'reef10 turtle17').videos[1].still = null
  const hike = mine(31, '高原徒步全记录', ['徒步 Day1', '徒步 Day2'], '海拔 4700 米的垭口，风大到站不住。\n想一起走的，加群 88231907。', 'snow9 mountain7')
  ago(30, () => send(hike))
  ago(27, () => judge(hike, 0, me, '有广告或联系方式'))
  ago(72, () => takeDown(named('往期合集 3'), '侵权', other))
  const edited = named('往期合集 27')
  ago(1.5, () => save(edited, version(`${edited.live.text}\n第二集换了清楚的版本。`, edited.live.type, edited.live.files)))
  const added = named('往期合集 19')
  ago(2.2, () => addVideo(added, '往期合集 19 番外：水母', true))
  ago(2, () => send(added))
  const turtle = named('海龟的一生')
  ago(50, () => send(save(turtle, words('一千只小海龟，只有一只能长大。\n全网最全海龟资料，独家首发！', 'turtle11 reef10 reef13'))))
  ago(48, () => judge(turtle, 0, me, '内容和标题不符'))
  Object.assign(named('往期合集 11'), { pinned: 1, hidden: true })
  const sounds = mine(46, '海底的声音', ['虾打响指', '鱼在吵架', '鲸的方言', '船开过去的时候'], '海底一点也不安静。', 'jelly5 reef10')
  ago(45, () => send(sounds))
  ago(44, () => judge(sounds, 3, me, null, { [sounds.videos[3].id]: '画面里有联系方式' }))
  // Passed without the video that could not be processed, which is still marked.
  const mangrove = mine(41, '红树林', ['红树林：涨潮', '红树林：根', '红树林：螃蟹'], '树长在海里，根露在外面呼吸。', 'reef10 turtle7')
  mangrove.videos[1].status = 4
  ago(40, () => send(mangrove))
  ago(39, () => judge(mangrove, 3, me))
  const books = ago(481, () => write('old', '旧书里的信', () => words('在旧书里找到的信，念给你听。'), ['第一封', '第二封'], 0))
  ago(480, () => send(books))
  ago(478, () => judge(books, 3, other))
  books.old = true
  Object.assign(byKey.old, { state: 3, hide_posts: true })
  const [boss] = admins
  for (const [days, what] of [
    [0.02, '创建 KOL 街头食堂（jietou）'], [0.9, `修改 KOL ${sea.name} 的资料，冷启动粉丝 ${sea.fans_base}`], [1.2, '创建审核员 周宁（zhouning）'],
    [6, '重置审核员 陈默 的密码和二步验证'], [11, '换域名：图片换成 tupian-1.example'], [19, '停用 KOL 旧书摊（同时隐藏帖子）'], [26, '停用审核员 吴桐'],
  ]) ago(days * 24, () => note(boss, what))

  const settings = [
    { key: 'drive', now: 'wangpan-1.example', spare: ['wangpan-2.example', 'wangpan-9.example'] },
    { key: 'find', now: 'faxian-1.example', spare: ['faxian-2.example'] },
    { key: 'static', now: 'tupian-1.example', spare: null },
    { key: 'video', now: 'bofang-1.example', spare: null },
    { key: 'mail', now: 'qiuzhu@youxiang.example', spare: ['qiuzhu2@youxiang.example'] },
  ]
  const find_url = () => `https://${settings.find(s => s.key === 'find').now}`
  const setting_name = { drive: '网盘', find: '发现', static: '图片', video: '播放', mail: '求助邮箱' }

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

  const titled = (text, field, max) => (trim(text) && [...trim(text)].length <= max ? trim(text) : fail(400, 'INVALID_ARGUMENT', field))
  const why = reason => (reason === null ? null : titled(reason, 'reason', 50))
  const postOf = (pid, kol) => need(posts.find(p => p.id === pid && (!kol || p.kol === kol)))
  const videoOf = (vid, kol) => need(posts.filter(p => !kol || p.kol === kol).flatMap(p => p.videos).find(v => v.id === vid))

  function review(m, path, query, body, me) {
    let x
    if (path === '/queue') {
      const today = Object.fromEntries(KINDS.map(kind => [kind, [0, 0, 0, 0, 0]]))
      for (const v of verdicts) if (v.action === 1 && v.by === me && !v.undone && v.at >= midnight(Date.now())) today[v.post.kind][0]++, today[v.post.kind][1 + v.grade]++
      return { name: me.name, items: queue().map(p => ({ id: p.id, stamp: stamp(p), by: null })), today, find: find_url() }
    }
    if ((x = path.match(/^\/queue\/(\d+)$/))) {
      const p = postOf(x[1])
      if (m === 'GET') return canJudge(p) ? onDesk(p) : fail(404, 'NOT_FOUND')
      demand(body.stamp === stamp(p))
      return judge(p, body.grade, me, body.grade ? null : why(body.reason), body.videos)
    }
    if ((x = path.match(/^\/posts\/(\d+)(\/\w+)?$/))) {
      const p = postOf(x[1])
      if (x[2] === '/grade') return regrade(p, body.grade, me)
      if (x[2] === '/down') return body.reason === null ? putBack(p, me) : takeDown(p, why(body.reason), me)
      return inHistory(p)
    }
    if ((x = path.match(/^\/videos\/(\d+)\/verdict$/))) return judgeVideo(videoOf(x[1]), why(body.reason), me)
    if ((x = path.match(/^\/verdicts\/(\d+)\/undo$/))) return undo(need(verdicts.find(v => v.id === x[1])), me)
    if (path === '/live') return page(feed(), query, p => ({ id: p.id, kind: p.kind, price: p.price, kol: p.kol.name, text: p.live.text, folder: p.folder_name, published_at: iso(p.published), grade: p.grade, saves: p.kind === 'paid' ? buyers(p) : p.saves }))
    if (path === '/verdicts') {
      const q = trim(query.get('q')), grade = query.get('grade')
      const rows = [...verdicts].sort((a, b) => b.at - a.at).map(row)
      return page(rows.filter(v => (!q || [v.kol, v.text, v.folder, v.by].some(t => t?.includes(q))) && (!grade || String(v.grade) === grade)), query)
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
    const kol = k => ({ ...account(k), avatar_url: k.avatar_url, bio: k.bio, fans_base: k.fans_base, follows: k.follows, posts: posts.filter(p => p.kol === k).length, hide_posts: k.hide_posts })
    let x
    if (path === '/kols' && m === 'GET') {
      const q = trim(query.get('q'))
      return page(kols.filter(k => !q || k.name.includes(q) || k.account.includes(q)), query, kol)
    }
    if (path === '/kols') {
      const k = Object.assign(make(kols, body), { key: id(), bio: '', avatar_url: null, unit: '集', covers, fans_base: body.fans_base, follows: 0, hide_posts: false })
      note(me, `创建 KOL ${k.name}（${k.account}）`)
      return reset('kol', k)
    }
    if ((x = path.match(/^\/kols\/(\d+)(\/\S+)?$/))) {
      const k = need(kols.find(k => k.id === x[1]))
      if (x[2] === '/avatar-upload') return { upload: upload('avatar', { k, by: me }, 2 * MB) }
      if (x[2] === '/stats') return trend(k, query.get('by'))
      if (x[2] === '/reset') return note(me, `重置 KOL ${k.name} 的密码和二步验证`), reset('kol', k)
      if (x[2] === '/stopped') {
        stop(k, body.stopped)
        k.hide_posts = body.stopped && body.hide_posts
        return note(me, `${body.stopped ? '停用' : '恢复'} KOL ${k.name}${k.hide_posts ? '（同时隐藏帖子）' : ''}`)
      }
      if (m === 'PATCH') {
        const { fans_base } = body, name = trim(body.name), bio = trim(body.bio)
        if (!name) fail(400, 'INVALID_ARGUMENT', 'name')
        if (!Number.isInteger(fans_base) || fans_base < 0) fail(400, 'INVALID_ARGUMENT', 'fans_base')
        note(me, `修改 KOL ${name} 的资料，冷启动粉丝 ${fans_base}`)
        Object.assign(k, { name, bio, fans_base })
      }
      return kol(k)
    }
    if (path === '/reviewers' && m === 'GET') return page(reviewers, query, account)
    if (path === '/reviewers') {
      const r = make(reviewers, body)
      note(me, `创建审核员 ${r.name}（${r.account}）`)
      return reset('review', r)
    }
    if ((x = path.match(/^\/reviewers\/(\w+)\/(reset|stopped)$/))) {
      const r = need(reviewers.find(r => r.id === x[1]))
      if (x[2] === 'reset') return note(me, `重置审核员 ${r.name} 的密码和二步验证`), reset('review', r)
      stop(r, body.stopped)
      return note(me, `${body.stopped ? '停用' : '恢复'}审核员 ${r.name}`)
    }
    if (path === '/stats') {
      const p = period(query.get('by'), +query.get('back'))
      return { from: p.name, items: kols.filter(k => past[k.key] || k.last_login_at).map(k => ({ id: k.id, name: k.name, ...figures(k, p.from, p.to) })) }
    }
    if (path === '/domains') window.__DEMO_SAY__('演示：域名里带 9 的都打不开，用它看切换失败的样子。')
    if (path === '/domains') return { items: settings.map(({ key, now, spare, at }) => ({ key, now, spare, adopted: !(Date.now() - at < 6000) })) }
    if ((x = path.match(/^\/domains\/(\w+)$/))) {
      const s = need(settings.find(s => s.key === x[1]))
      if (body.to === s.now) return
      if (s.spare && !s.spare.includes(body.to)) fail(400, 'INVALID_ARGUMENT')
      // The demo cannot look: an address with a 9 in it does not answer.
      if (!/^[a-z0-9-]+(\.[a-z0-9-]+)+$|@/.test(body.to) || body.to.includes('9')) fail(409, 'NOT_REACHABLE')
      note(me, `换域名：${setting_name[s.key]}换成 ${body.to}`)
      return void Object.assign(s, { spare: s.spare && [...s.spare.filter(d => d !== body.to), s.now], now: body.to, at: Date.now() })
    }
    if (path === '/log') {
      const q = trim(query.get('q'))
      return page(log.filter(l => !q || l.who.includes(q) || l.what.includes(q)).sort((a, b) => b.at - a.at), query, l => ({ ...l, at: iso(l.at) }))
    }
  }

  // ---- the back office of a KOL

  const kolVideo = v => ({ id: v.id, picture_url: v.post.media === 'picture' ? v.url : null, title: v.title, duration_sec: [3, 5, 6].includes(v.status) ? v.duration_sec : null, cover_url: cover(v), status: v.status, size_bytes: v.size_bytes, created_at: iso(v.created_at), reason: v.reason })
  const content = v => v && {
    status: v.status, text: v.text, media_type: v.type, image_urls: v.type === 1 ? v.files.map(f => f?.url ?? null) : [], image_small_urls: v.type === 1 ? v.files.map(f => f?.small ?? null) : [],
    video_url: v.type === 2 ? v.files[0]?.url ?? null : null,
  }
  function kolPost(p) {
    const time = at => (at ? iso(at) : null)
    return {
      id: p.id, kind: p.kind, media: p.media, price: p.price, grade: p.live && p.grade, folder_name: p.folder_name, cover_url: front(p), list: listOf(p), version: W(p).id, live: content(p.live), draft: content(p.draft), reason: p.reason, down_reason: p.down_reason,
      sent_at: time(p.sent), ...submission(p), hidden: p.hidden, pinned: !!p.pinned, saved_at: time(W(p).at), published_at: time(p.published),
      videos: { uploading: count(p, 1), processing: count(p, 2), failed: count(p, 4), fresh: count(p, 5), live: count(p, 3), refused: count(p, 6) },
    }
  }
  // A new content. files has one entry for each of its files, null for one that is on its way.
  function draft({ media_type, text }, files) {
    if (!media_type && !trim(text)) fail(400, 'INVALID_ARGUMENT', 'text')
    if (files.length < [0, 1, 1][media_type] || files.length > [0, 9, 1][media_type]) fail(400, 'INVALID_ARGUMENT', 'media_count')
    return version(trim(text), media_type, files)
  }
  const demandFolder = p => (demand(p.media), p)
  const withUploads = p => ({ post: kolPost(p), uploads: W(p).files.map((file, n) => (file ? null : upload('post', { p, v: W(p), n }, (W(p).type === 2 ? 50 : 20) * MB))) })
  const priced = yuan => (Number.isInteger(yuan) && yuan >= 1 && yuan <= 9999 ? yuan : fail(400, 'INVALID_ARGUMENT', 'price'))
  const shelf = list => list.filter(p => p.kind === 'paid' && online(p)).sort((a, b) => b.shelf - a.shelf)
  let visited = false
  function kol(m, path, query, body, me) {
    const mine = posts.filter(p => p.kol === me)
    let x
    if (path === '/me' && m === 'PATCH') Object.assign(me, { name: titled(body.name, 'name', 32), bio: trim(body.bio) })
    if (path === '/me') return { id: me.id, account: me.account, name: me.name, bio: me.bio, avatar_url: me.avatar_url, fans_base: me.fans_base, fans: me.fans_base + me.follows, find: find_url() }
    if (path === '/me/avatar-upload') return { upload: upload('avatar', { k: me }, 2 * MB) }

    if (path === '/posts/counts') {
      return Object.fromEntries(['draft', 'waiting', 'rejected', 'published', 'hidden'].map(list => {
        const all = mine.filter(p => listOf(p) === list)
        return [list, { count: all.length, red: all.some(red) }]
      }))
    }
    if (path === '/posts' && m === 'GET') {
      if (!visited && me === sea) (visited = true), setTimeout(() => night.videos[1]?.status === 2 && (night.videos[1].status = 5), 20e3)
      const list = query.get('list'), at = list === 'waiting' ? p => p.sent : list === 'published' || list === 'hidden' ? p => p.published : p => W(p).at
      return page(mine.filter(p => listOf(p) === list).sort((a, b) => at(b) - at(a)), query, kolPost)
    }
    // The published paid posts in the order of his page. A new order gives the same places out anew; those of hidden posts
    // stay theirs.
    if (path === '/paid') return { items: shelf(mine).filter(p => !p.hidden).map(kolPost) }
    if (path === '/paid-order') {
      const all = shelf(mine).filter(p => !p.hidden), places = all.map(p => p.shelf)
      demand(body.post_ids.length === all.length && all.every(p => body.post_ids.includes(p.id)))
      return body.post_ids.forEach((pid, i) => (all.find(p => p.id === pid).shelf = places[i]))
    }
    // key: the answer to a request that came twice is what the first one made.
    if (path === '/posts') {
      const { kind, media, key } = body, made = mine.find(p => p.key === key)
      return withUploads(made ?? Object.assign(create(me, kind === 'plain' ? '' : titled(body.folder_name, 'folder_name', 64), draft(body, Array(body.media_count).fill(null)), { kind, media, price: kind === 'paid' ? priced(body.price) : null }), { key }))
    }
    if ((x = path.match(/^\/posts\/(\d+)(?:\/([\w-]+))?$/))) {
      const p = postOf(x[1], me)
      switch (x[2]) {
        case 'sent':
          if (body.sent && !p.sent) demand(body.from === W(p).id)
          return kolPost(body.sent ? send(p) : cancel(p))
        case 'draft': return kolPost(drop(p))
        case 'hidden':
          demand(p.live)
          p.hidden = body.hidden
          return kolPost(settle(p))
        case 'cover-upload': return { upload: upload('front', demandFolder(p), 20 * MB) }
        case 'pinned':
          p.pinned = body.pinned ? p.pinned || Date.now() : 0
          return kolPost(settle(p))
        case 'videos': {
          if (m === 'GET') return page(p.videos, query, kolVideo)
          const v = p.videos.find(v => v.key === body.key) ?? addVideo(p, titled(body.title, 'title', 128), false, { status: 1, size_bytes: body.size_bytes, key: body.key })
          return { video: kolVideo(v), upload: v.status === 1 ? upload('video', v, body.size_bytes) : null }
        }
        case 'video-order': {
          const order = v => body.video_ids.indexOf(v.id)
          demand(body.video_ids.length === p.videos.length && p.videos.every(v => order(v) >= 0))
          p.videos.sort((a, b) => order(a) - order(b))
          return
        }
      }
      if (m === 'DELETE') return remove(p)
      if (m === 'PATCH' && 'price' in body) demand(p.kind === 'paid'), (p.price = priced(body.price)) // at once, for new orders
      else if (m === 'PATCH') demandFolder(p).folder_name = titled(body.folder_name, 'folder_name', 64)
      if (m === 'PUT') {
        // keep: for each file of the new version its place in the last one, or null: a new file comes there.
        const { id, type, files } = W(p)
        demand(!p.sent && body.from === id)
        return withUploads(save(p, draft(body, body.keep.map(n => (n === null ? null : (type === body.media_type && files[n]) || fail(400, 'INVALID_ARGUMENT', 'keep'))))))
      }
      return kolPost(p)
    }
    if ((x = path.match(/^\/videos\/(\d+)(\/cover-upload)?$/))) {
      const v = videoOf(x[1], me)
      if (m === 'DELETE') return deleteVideo(v)
      demand(v.status !== 6)
      if (x[2]) return demand(v.post.media === 'video'), { upload: upload('cover', v, 20 * MB) }
      v.title = titled(body.title, 'title', 128)
      return kolVideo(v)
    }
  }

  // What the transcoder does with a file that has arrived. Answers an error status, or nothing.
  const isImage = async blob => {
    const s = String.fromCharCode(...new Uint8Array(await blob.slice(0, 12).arrayBuffer()))
    return s.startsWith('\xff\xd8\xff') || s.startsWith('\x89PNG') || (s.startsWith('RIFF') && s.slice(8, 12) === 'WEBP')
  }
  // A film that was uploaded, as this browser plays it. Nothing if it cannot: then one of the samples is there instead.
  async function filmed(blob, middle) {
    const film = Object.assign(document.createElement('video'), { src: URL.createObjectURL(blob), preload: 'auto' })
    await new Promise(done => (film.onloadeddata = film.onerror = done))
    const { src: url, videoWidth: width, videoHeight: height } = film
    if (!width) return
    if (middle) {
      film.currentTime = film.duration / 2
      await new Promise(done => (film.onseeked = done))
    }
    const canvas = Object.assign(document.createElement('canvas'), { width, height })
    canvas.getContext('2d').drawImage(film, 0, 0)
    const frame = canvas.toDataURL('image/jpeg')
    return { url, duration_sec: Math.ceil(film.duration), [middle ? 'still' : 'poster']: frame, size: [width, height] }
  }
  async function arrived(token, blob) {
    const { kind, target } = uploads[token]
    const bad = blob.name.includes('失败') // stands for a film that cannot be processed
    if (kind === 'video' && target.post.media === 'picture') {
      const bitmap = (await isImage(blob)) && (await createImageBitmap(blob).catch(() => null))
      if (!bitmap || bad) return (target.status = 4), 415
      const url = URL.createObjectURL(blob)
      return void Object.assign(target, { url, still: url, size: [bitmap.width, bitmap.height], status: 5 })
    }
    if (kind === 'video') {
      target.status = 2
      filmed(blob, true).then(own => Object.assign(target, own))
      return void setTimeout(() => (target.status = bad ? 4 : 5), 8000)
    }
    const picture = kind !== 'post' || target.v.type === 1
    const bitmap = picture && (await isImage(blob)) && (await createImageBitmap(blob).catch(() => null))
    if (picture && !bitmap) {
      if (kind === 'post' && target.v.status === 1) target.v.status = 3
      return 415
    }
    const url = URL.createObjectURL(blob)
    if (kind === 'avatar') {
      target.k.avatar_url = url
      return void (target.by && note(target.by, `上传 KOL ${target.k.name} 的新头像`))
    }
    if (kind === 'cover' || kind === 'front') return void (target.own = url)
    const { p, v, n } = target
    // A newer version has taken its place, or it is gone. A broken picture does not keep the others out.
    if (![p.live, p.draft].includes(v) || !posts.includes(p) || v.files[n] || !(v.status === 1 || (v.status === 3 && picture))) return 404
    if (picture) {
      v.files[n] = { key: url, small: url, url, size: [bitmap.width, bitmap.height] }
      if (v.status === 1 && !v.files.includes(null)) v.status = 4
    } else {
      v.status = 2
      const own = filmed(blob)
      setTimeout(async () => {
        if (!bad) v.files[0] = { key: url, ...((await own) ?? short('steel')) }
        v.status = bad ? 3 : 4
      }, 5000)
    }
  }

  // ---- the users

  // Two of them: one has bought before, the other is new. saves and bought: {p, at, seen, pinned}, the latest first; seen is
  // the newest file seen there. follows: KOL -> the newest one seen on his page, U2; the last one followed is the last.
  const DAYS = 30 * DAY
  const newestFile = p => Math.max(0, ...p.videos.filter(v => v.status === 3).map(v => v.ready_at))
  const newest = (k, before = Infinity) => Math.max(0, ...posts.filter(p => p.kol === k && listed(p)).flatMap(p => p.videos).filter(v => v.status === 3 && v.ready_at < before).map(v => v.ready_at))
  const following = keys => new Map(keys.split(' ').map(key => [byKey[key], newest(byKey[key], now - 6 * HOUR)]))
  const user = (id, code, more) => ({ id, code, token: `drive-${id}`, until: 0, saves: [], bought: [], pins: new Set(), ...more })
  const users = [
    user('10086', '7K3QM9XD2HTWB4NP', { until: now + 210 * DAY, follows: following('cat fit photo sea travel') }),
    user('10311', 'H6ZV0QJ8M3SA7YEG', { follows: following('cat travel') }),
  ]
  const [regular, novice] = users
  const kept = (p, days) => ({ p, at: now - days * DAY, seen: newestFile(p), pinned: false })
  regular.saves = [['从雪山到沙漠 30 天', 0.2], ['唐朝诡事录 第一季', 1], ['30 天在家练肩背', 3], ['Excel 实战技巧', 6], ['胶片入门 10 课', 9], ['海龟的一生', 14]].map(([name, days]) => kept(named(name), days))
  regular.saves[2].pinned = true
  // One folder with a cover of its own, and one whose first video has none at all.
  named('海龟的一生').own = photos.reef10.url
  Object.assign(named('胶片入门 10 课').videos[0], { own: null, still: null })
  novice.saves = [kept(named('馆长的猫 第一年'), 0.1)]
  regular.bought = [['街头胶片原片', 0.1], ['水母高清壁纸', 1.2], ['深海 4K 原片 第一辑', 6], ['面馆二十年：全部配方', 9], ['潜水入门 12 课', 20], ['自驾路线图 带坐标', 31]].map(([name, days]) => kept(named(name), days))
  const buyers = p => (p.sold ?? 0) + users.filter(u => u.bought.some(b => b.p === p)).length
  // New videos in one that was bought before, passed three hours ago.
  const reef = named('深海 4K 原片 第一辑')
  ago(5, () => ['4K 原片 09 鲸落', '4K 原片 10 热泉'].forEach(title => addVideo(reef, title, true)))
  ago(4.5, () => send(reef))
  ago(3, () => judge(reef, 1, other))
  ago(28, () => takeDown(named('自驾路线图 带坐标'), '侵权', me))

  // ---- the 发现 page

  function find(m, path, query, token) {
    // The phone of the review desk is that of the first user.
    const user = token && (users.find(u => `find-${u.id}` === token) ?? regular), followed = user?.follows
    const kol = path.match(/^\/kols\/(\d+)(\/follow)?$/)
    if (kol) {
      const k = need(kols.find(k => k.id === kol[1])), mine = !!user && followed.has(k)
      if (!kol[2]) {
        if (mine) followed.set(k, Math.max(followed.get(k), newest(k)))
        const there = posts.filter(p => p.kol === k && listed(p))
        return { ...brief(k), bio: k.bio, fans: k.fans_base + k.follows, followed: mine, kinds: KINDS.filter(kind => there.some(p => p.kind === kind)) }
      }
      if (m === 'PUT' && !mine) followed.set(k, Math.max(0, ...posts.filter(p => p.kol === k).flatMap(p => p.videos).map(v => v.ready_at ?? 0))), k.follows++ // U3
      if (m === 'DELETE' && mine) followed.delete(k), k.follows--
      return
    }
    if (path === '/follows') return { items: [...followed].reverse().map(([k, seen]) => ({ ...brief(k), has_new: newest(k) > seen })) }
    if (path !== '/feed') fail(401, 'UNAUTHENTICATED')
    // On the page of a KOL: all of his, or one kind. The paid ones stand in the order he gave them, and pins do nothing there.
    const of = query.get('kol_id'), kind = query.get('kind'), all = posts.filter(listed)
    const list = of ? all.filter(p => p.kol.id === of && (!kind || p.kind === kind)).sort(kind === 'paid' ? (a, b) => b.shelf - a.shelf : (a, b) => b.pinned - a.pinned || newestFirst(a, b))
      : query.get('following') ? all.filter(p => followed.has(p.kol)).sort(newestFirst) : feed()
    return page(list, query, p => {
      const { type, text, files } = p.live, pictures = type === 1 ? files : [], film = type === 2 ? files[0] : null
      return {
        id: p.id, kol: brief(p.kol), kind: p.kind, media: p.media, count: count(p, 3), price: p.price, owned: !!user && [...user.saves, ...user.bought].some(s => s.p === p),
        text, media_type: type, image_urls: pictures.map(f => f.url), image_small_urls: pictures.map(f => f.small), video_url: film?.url ?? null, video_poster_url: film?.poster ?? null,
        media_sizes: files.map(({ size: [width, height] }) => ({ width, height })), folder_name: p.folder_name, pinned: !!p.pinned, published_at: iso(p.published),
        badge: p.grade === 1 ? 'top' : null,
      }
    })
  }

  // ---- the drive

  const orders = [] // of a membership (months) or of a resource (p). arrives: when the payment company tells the server
  // One order for one user and one resource: whoever tries again pays the same one, so that it cannot be paid twice. The price
  // is that of the moment it was made.
  const openOrder = (u, p) => orders.find(o => o.u === u && o.p === p && statusOf(o) === 'pending')
  const statusOf = o => o.done ?? (o.mismatch ? 'mismatch' : Date.now() > o.ends ? 'closed' : 'pending')
  function settleOrders() {
    for (const o of orders) {
      if (o.done || o.mismatch || !o.arrives || o.arrives > Date.now()) continue
      if (o.months) o.u.until = Math.max(Date.now(), o.u.until) + o.months * DAYS
      // Hidden meanwhile: it is delivered all the same. Taken down, or there already: the money goes back.
      else if (!online(o.p) || o.u.bought.some(b => b.p === o.p)) o.done = 'refund'
      else o.u.bought.unshift({ p: o.p, at: Date.now(), seen: newestFile(o.p), pinned: false })
      o.done ??= 'paid'
    }
  }
  const phone = { offline: false } // what the bar of the demo can switch
  function drive(m, path, query, body, token) {
    settleOrders()
    if (path === '/domains') return { list: '', key: '', find: 'https://discover.demo' }
    if (path === '/users') return { recovery_code: novice.code, session_token: novice.token, me: account(novice) }
    if (path === '/sessions') {
      const u = users.find(u => u.code === body.recovery_code) ?? fail(401, 'UNAUTHENTICATED')
      return { session_token: u.token, me: account(u) }
    }
    const u = users.find(u => u.token === token) ?? fail(401, 'UNAUTHENTICATED')
    function account(u) {
      const left = Math.max(0, u.until - Date.now())
      return { id: u.id, is_member: left > 0, member_expires_at: left ? iso(u.until) : null, member_days_left: Math.ceil(left / DAY), discover_token: `find-${u.id}` }
    }
    const items = list => ({ items: list, next_cursor: null })
    const video = v => ({ id: v.id, title: v.title, duration_sec: v.duration_sec, cover_url: cover(v), ready_at: iso(v.ready_at) })
    const passed = p => p.videos.filter(v => v.status === 3)
    const row = ({ p, at, seen, pinned }) => ({ folder_id: p.id, name: p.folder_name, cover_url: online(p) ? p.own ?? cover(passed(p)[0]) : null, pinned, has_update: online(p) && newestFile(p) > seen, seen_at: iso(seen), at: iso(at) })
    const held = (list, pid) => need(list.find(s => s.p.id === pid))
    let x
    if (path === '/me') return account(u)
    if ((x = path.match(/^\/folders\/(\d+)$/))) {
      const p = postOf(x[1]), bought = u.bought.some(b => b.p === p)
      if (!bought && !listed(p) || p.kind === 'plain') fail(404, 'NOT_FOUND')
      const folder = { kol: brief(p.kol), name: p.folder_name, count: count(p, 3), bought }
      return p.kind === 'paid' ? { ...folder, videos: [], price: openOrder(u, p)?.price ?? p.price } : { ...folder, videos: passed(p).slice(0, 20).map(video), price: null }
    }
    if (path === '/saves' && m === 'POST') {
      const p = postOf(body.folder_id), old = u.saves.find(s => s.p === p)
      // The one way of a paid folder into 网盘 is an order that was paid.
      if (p.kind !== 'resource' || !(old ? online(p) : listed(p))) fail(404, 'NOT_FOUND')
      u.saves = [{ pinned: false, seen: newestFile(p), ...old, p, at: Date.now() }, ...u.saves.filter(s => s !== old)]
      if (!old) p.saves++
      return
    }
    if (path === '/saves') return items(u.saves.filter(s => online(s.p)).map(s => ({ ...row(s), video_count: count(s.p, 3) })))
    if (path === '/purchases') return items(u.bought.map(b => ({
      ...row(b), media: b.p.media, count: online(b.p) ? count(b.p, 3) : 0, down: !online(b.p),
      kol: { ...brief(b.p.kol), bio: b.p.kol.bio, fans: b.p.kol.fans_base + b.p.kol.follows, pinned: u.pins.has(b.p.kol) },
    })))
    if ((x = path.match(/^\/purchases\/kols\/(\d+)\/pin$/))) return void u.pins[m === 'PUT' ? 'add' : 'delete'](kols.find(k => k.id === x[1]))
    if ((x = path.match(/^\/(saves|purchases)\/(\d+)\/pin$/))) return void (held(x[1] === 'saves' ? u.saves : u.bought, x[2]).pinned = m === 'PUT')
    if ((x = path.match(/^\/saves\/(\d+)$/))) return void (u.saves = u.saves.filter(s => s.p.id !== x[1]))
    if ((x = path.match(/^\/(saves|purchases)\/(\d+)\/videos$/))) {
      const s = held(x[1] === 'saves' ? u.saves : u.bought, x[2])
      demandOnline(s.p)
      s.seen = Math.max(s.seen, newestFile(s.p))
      return items(passed(s.p).map(v => (s.p.media === 'picture' ? { id: v.id, url: v.url, width: v.size[0], height: v.size[1] } : video(v))))
    }
    if ((x = path.match(/^\/videos\/(\d+)\/play$/))) {
      const v = videoOf(x[1]), p = v.post
      if (v.status !== 3 || !(p.kind === 'paid' ? u.bought : u.saves).some(s => s.p === p)) fail(404, 'NOT_FOUND')
      demandOnline(p)
      if (p.kind !== 'paid' && !account(u).is_member) fail(403, 'MEMBER_REQUIRED')
      return { url: `https://bofang.demo/${v.id}.m3u8`, expires_at: iso(Date.now() + 6 * HOUR) }
    }
    if (path === '/orders') {
      const p = body.folder_id && postOf(body.folder_id)
      if (p && !(p.kind === 'paid' && listed(p))) fail(404, 'NOT_FOUND')
      if (p && u.bought.some(b => b.p === p)) fail(409, 'INVALID_STATE')
      if (p && !count(p, 3)) fail(409, 'FOLDER_EMPTY')
      // Nobody pays a price that was not on the screen.
      if (p && body.price !== (openOrder(u, p) ?? p).price) fail(409, 'PRICE_CHANGED')
      const o = (p && openOrder(u, p)) || { id: id(), u, p, months: body.months, price: p ? p.price : { 1: 100, 3: 200, 6: 300 }[body.months], ends: Date.now() + 30 * 60e3 }
      if (!orders.includes(o)) orders.push(o)
      o.method = body.method
      return { id: o.id, pay_url: `javascript:void __DEMO_PAY__('${o.id}')` }
    }
    if ((x = path.match(/^\/orders\/(\d+)$/))) return { status: statusOf(need(orders.find(o => o.id === x[1] && o.u === u))) }
    fail(404, 'NOT_FOUND')
  }
  const demandOnline = p => online(p) || fail(404, 'NOT_FOUND')

  async function answer(office, method, path, body, token) {
    await new Promise(r => setTimeout(r, 120))
    const [route, q] = path.split('?'), query = new URLSearchParams(q)
    try {
      let out
      if (office === 'find') out = find(method, route, query, token)
      else if (office === 'drive') out = drive(method, route, query, body, token)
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

  // What the bar of the demo can make happen, to the post on the review desk or to nobody's in particular.
  let sent = 0
  const act = {
    more() {
      const s = more[sent++ % more.length]
      send(fromSample({ ...s, folder: sent > more.length ? `${s.folder} ${sent}` : s.folder }, 1))
      return `${byKey[s.kol].name} 刚发了一条，排在待审核的最后面。`
    },
    edit(pid) {
      const p = postOf(pid), { text, type, files } = W(p)
      send(save(cancel(p), version(`${text}\n（刚刚补充：第三集的声音已经修好了）`.trim(), type, files)))
      return 'KOL 取消送审，改了正文，又提交了。最多 5 秒，审核台会换成新的内容；在那之前按 1–4，结果不会生效。'
    },
    cancel(pid) {
      cancel(postOf(pid))
      return 'KOL 取消了送审。最多 5 秒，审核台会自己换下一条。'
    },
    other(pid) {
      judge(postOf(pid), 2, other)
      return '陈默 先审完了这条，定为人上人。先提交的算数，你这边会自己换下一条。'
    },
  }
  // To the things the user of the phone has bought. Each says what it did.
  const theirs = u => u.bought.find(b => online(b.p) && b.p.kol !== sea)?.p ?? u.bought.find(b => online(b.p))?.p
  let emptied = null // { p, videos }: the folder that its KOL has just emptied
  const shop = {
    emptied: () => !!emptied,
    empty(u) {
      if (emptied) {
        const { p, videos } = emptied
        p.videos = videos
        emptied = null
        return `「${p.folder_name}」又有内容了，可以买。`
      }
      const p = feed().find(p => p.kind === 'paid' && !u.bought.some(b => b.p === p))
      if (!p) return '【推荐】里的付费帖都买过了。'
      emptied = { p, videos: p.videos }
      p.videos = []
      return `「${p.folder_name}」空了。到【推荐】点 ${p.kol.name} 这条的【购买资源】，会说不能买；买过的人不受影响。`
    },
    grow(u) {
      const p = u.bought.find(b => online(b.p) && !b.p.sent && newestFile(b.p) <= b.seen)?.p
      if (!p) return '买过的都已经有更新了，先去点开看看。'
      p.media === 'picture' ? addPictures(p, 'milky7 desert5') : addVideo(p, '刚上新的一集', true)
      send(p)
      judge(p, p.grade, me)
      return `「${p.folder_name}」加了新内容并通过审核。【已购买】里，${p.kol.name} 和这个文件夹都写着【有更新】。`
    },
    down(u) {
      const p = theirs(u)
      if (!p) return '没有可以下架的了。'
      takeDown(p, '侵权', me)
      return `「${p.folder_name}」被违规下架。【已购买】→ ${p.kol.name}，封面的位置写着【已下架】。`
    },
  }
  const film = vid => videoOf(vid).url
  return { answer, arrived, uploads, act, shop, orders, users, phone, hide: p => (p.hidden = true), takeDown: p => takeDown(p, '侵权', me), id, enter, film, first: { review: me, admin: admins[0], kol: sea } }
})()
