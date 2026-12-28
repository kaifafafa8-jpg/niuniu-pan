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
  const { kols: people, posts: samples } = window.__DEMO_POSTS__
  const kols = Object.keys(logins).map(key => {
    const i = samples.find(p => p.raw.kol === key).json.kol.id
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

  // ---- posts, folders, videos

  const folders = [], verdicts = [], log = []
  const note = (person, what, at = Date.now()) => log.push({ id: id(), at, who: person, what })
  const photo = key => ({ small: photos[key].url, url: photos[key].url, size: photos[key].size })
  // One content of a post. state: 1 its files are being uploaded, 2 processed, 3 failed, 4 all there, 5 online, 6 online and
  // hidden by its KOL, 7 turned down (reason), or taken down later.
  const version = (at, text, images, clip) => ({
    id: id(), at, state: 4, reason: null, text, type: clip ? 2 : images ? 1 : 0, pictures: images ? images.split(' ').map(photo) : [],
    film: clip ? { url: clips[clip].url, poster: clips[clip].poster, size: clips[clip].size } : null,
  })
  function video(folder, title, covered, at, more) {
    const { kol } = folder, film = films[kol.key] ?? films.show
    const cover = photos[kol.covers[folder.videos.length % kol.covers.length]]
    // 1 uploading, 2 being transcoded, 3 users can see it, 4 failed, 5 not reviewed, 6 turned down. published: when that was
    // sent in with which it came online first.
    folder.videos.push({ id: id(), title, duration_sec: film.sec, url: film.url, cover_url: covered ? cover.url : null, status: 5, reason: null, published: null, size_bytes: film.sec * 21e4 + random(9) * 1e6, created_at: at, ...more })
    return folder.videos.at(-1)
  }
  // A folder with its post. p: what a reviewer judged last, or while nobody has, what the KOL saved last. d: what the KOL has
  // saved since the last verdict. sent: when its KOL sent it in; what that means now, see asked and ready.
  function folder(kol, name, at, p, titles = [], covers = 0) {
    const f = { id: id(), kol, name, created_at: at, p, d: null, sent: null, pinned: 0, grade: null, saves: 0, videos: [] }
    titles.forEach((title, i) => video(f, title, i < covers, at))
    folders.push(f)
    return f
  }
  const folderOf = fid => need(folders.find(f => f.id === fid))
  const latest = f => f.d ?? f.p
  const online = f => f.p.state === 5 || f.p.state === 6
  function save(f, v) {
    if (f.p.state <= 4) f.p = v
    else f.d = Object.assign(v, { reason: f.d?.reason ?? null })
  }

  // Why it cannot be sent in, the first that applies. Videos that could not be processed (4) are no part of what is sent in:
  // they stand in nobody's way.
  function todo(f) {
    const has = (...states) => f.videos.some(v => states.includes(v.status))
    if ([1, 3].includes(latest(f).state)) return 'media'
    if (has(1)) return 'video_uploading'
    if (has(2, 5)) return null
    return online(f) ? (f.d ? null : 'nothing') : 'no_video'
  }
  // Sent in, and there is still something to judge. When nothing is left, because no file could be processed, it waits no
  // more. Nobody writes that down, everybody who reads sees it; the next write to the folder takes sent away (tidy).
  const asked = f => !!f.sent && !todo(f)
  const tidy = f => void (f.sent && todo(f) && (f.sent = null))
  // Reviewers get it once every file has been processed.
  const ready = f => asked(f) && latest(f).state !== 2 && !f.videos.some(v => v.status === 2)
  // What there is to judge: what was saved last, once it has been sent in; else the post as it was judged.
  const subject = f => (ready(f) ? latest(f) : f.p)
  const done = f => f.videos.filter(v => [3, 5, 6].includes(v.status))
  const waits = f => ready(f) && f.kol.state !== 3
  const queue = () => folders.filter(waits).sort((a, b) => a.sent - b.sent)
  const stamp = f => [f.p.id, f.p.state, subject(f).id, subject(f).state, ...done(f).map(v => v.id + ':' + v.status).sort()].join()

  // change: somebody looked at it again later, not at the desk. An edit or videos turned down left the post as it was.
  const of = f => verdicts.filter(v => v.folder === f)
  const last = f => of(f).findLast(v => v.kind !== 'change')
  const aside = v => !v.grade && ['edit', 'videos'].includes(v.kind)
  const kind = f => (online(f) ? (f.d ? 'edit' : 'videos') : of(f).length ? 'again' : 'new')
  const passed = f => of(f).find(v => v.grade)
  // As it was judged, and untouched by its KOL since.
  function again(f) {
    const was = last(f), v = latest(f)
    return !f.sent && !todo(f) && !!was && v.state === 7 && (v === f.p || online(f)) &&
      !f.videos.some(v => v.status === 1 || v.status === 2) && done(f).length === was.videos.length && was.videos.every(v => f.videos.includes(v))
  }

  // When that was sent in with which the newest video that users can see came online. Without any, the first time it passed.
  const newest = (times, from) => (times.length ? Math.max(...times) : from)
  const published = f => newest(f.videos.filter(v => v.status === 3).map(v => v.published), passed(f)?.sent)
  const HOURS = [0, 12, 6, 0]
  const rank = f => published(f) + HOURS[f.grade] * HOUR
  const stopped = f => f.kol.state === 3 && f.kol.posts_hidden
  const feed = () => folders.filter(f => f.p.state === 5 && !stopped(f)).sort((a, b) => rank(b) - rank(a))

  const brief = k => ({ id: k.id, name: k.name, avatar_url: k.avatar_url })

  // What a reviewer gets of a folder, compared with its last verdict from the desk.
  function item(f) {
    const { p } = f, sent = ready(f) ? f.sent : null, j = subject(f), was = last(f), record = of(f).at(-1), live = online(f), at = sent ?? was?.sent
    const change = seen => (was ? (seen ? 'same' : 'new') : null)
    const files = j.film ? [j.film] : j.pictures
    return {
      id: f.id, version: stamp(f), kind: sent ? kind(f) : null, kol: brief(f.kol), waiting_since: sent && iso(sent), folder: f.name, saves: f.saves,
      publish_at: live || !at ? null : iso(newest(done(f).filter(v => v.status !== 6).map(v => v.published ?? at), passed(f)?.sent ?? at)),
      status: p.state,
      live: live ? { published_at: iso(published(f)), grade: f.grade } : null,
      hidden: !live ? null : p.state === 6 ? 'kol' : stopped(f) ? 'stopped' : null,
      rejected: record && !record.grade ? { reason: record.reason, at: iso(record.at), by: record.by } : null, again: again(f),
      text: j.text, text_before: was && was.text !== j.text ? was.text : null,
      pictures: j.pictures.map(i => ({ small_url: i.small, url: i.url, change: change(was?.media.includes(i.url)) })),
      pictures_gone: was ? was.media.filter(url => !files.some(i => i.url === url)).length : 0,
      film: j.film ? { url: j.film.url, poster_url: j.film.poster, change: change(was?.media.includes(j.film.url)) } : null,
      videos: done(f).map(v => ({ id: v.id, title: v.title, duration_sec: v.duration_sec, cover_url: v.cover_url, change: change(was?.videos.includes(v)), reason: v.reason })),
      videos_gone: (was?.videos ?? []).filter(v => !f.videos.includes(v)).map(v => v.title),
    }
  }

  // ---- verdicts

  const said = (grade, reason) => ['不通过（' + reason + '）', '顶级', '人上人', 'NPC'][grade]
  const label = f => ` ${f.kol.name} 的《${f.name}》`
  const show = (v, sent) => Object.assign(v, { status: 3, reason: null, published: v.published ?? sent })
  // From the desk, on all that waits in a folder.
  function judge(f, { grade, reason, videos = {} }, by, at = Date.now()) {
    const { sent, d } = f, was = online(f), j = subject(f)
    verdicts.push({ id: id(), folder: f, kol: f.kol, at, sent, by: by.name, kind: kind(f), grade, reason: grade ? null : reason, text: j.text, media: (j.film ? [j.film] : j.pictures).map(i => i.url), videos: done(f) })
    // What was turned down while the post is online leaves the post alone. New videos that pass alone do not show one that
    // its KOL has hidden.
    if (d && (grade || !was)) Object.assign(f, { p: d, d: null })
    if (grade) {
      if (d || !was) Object.assign(f.p, { state: 5, reason: null })
      f.grade = grade
    } else if (d || !was) Object.assign(d ?? f.p, { state: 7, reason })
    for (const v of done(f)) {
      if (videos[v.id]) Object.assign(v, { status: 6, reason: videos[v.id] })
      else if (v.status === 5 || (v.status === 6 && v.id in videos)) {
        if (grade) show(v, sent)
        else if (was && !d) Object.assign(v, { status: 6, reason }) // nothing else was sent in
        else if (!was) Object.assign(v, { status: 5, reason: null }) // waits for the next time
      }
    }
    f.sent = null
    const single = Object.values(videos).filter(Boolean).length
    note(by.name, `审核${label(f)}：${said(grade, reason)}${single ? `，其中 ${single} 个视频不通过` : ''}`, at)
  }
  // Later, on the post as it was judged.
  function change(f, { grade, reason }, by, at = Date.now()) {
    const { p } = f, was = last(f)
    let what = '改等级'
    if (online(f) && grade) f.grade = grade
    else if (online(f)) {
      what = '下架'
      Object.assign(p, { state: 7, reason })
      f.videos.forEach(v => v.status === 3 && (v.status = 5))
    } else if (p.state === 7 && grade && f.kol.state !== 3 && !(asked(f) && f.d)) {
      what = '恢复'
      // Of a post that was online, only the videos that were: what was turned down since then is not in question here.
      const back = passed(f) ? v => v.published : v => was.videos.includes(v)
      f.videos.forEach(v => v.status === 5 && back(v) && show(v, was.sent))
      Object.assign(p, { state: 5, reason: null })
      f.grade = grade
    } else fail(409, 'INVALID_STATE')
    verdicts.push({ id: id(), folder: f, kol: f.kol, at, sent: was.sent, by: by.name, kind: 'change', grade, reason: grade ? null : reason, text: p.text })
    note(by.name, `${what}${label(f)}：${said(grade, reason)}`, at)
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
    // By folder: the day it was sent in first, and what has become of it by now. What was not sent in does not count.
    const all = verdicts.filter(v => v.kol === kol && !v.folder.old)
    const counts = at => at >= from && at < to
    for (const { folder } of all.filter(v => v.kind === 'new' && counts(v.sent))) {
      const { grade } = all.findLast(v => v.folder === folder && !aside(v))
      f.posts++
      grade ? (f.passed++, f.grades[grade - 1]++) : f.rejected++
    }
    f.posts += folders.filter(g => g.kol === kol && !of(g).length && g.sent && counts(g.sent)).length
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
  const GRADES = [1, 2, 3, 3, 2, 3, 3, 2, 3, 1, 3, 2, 3, 3, 2, 3, 3, 2]
  samples.filter(p => p.raw.kol !== 'demo').forEach(({ raw, json }, i) => {
    // Nobody edits a post before it is out.
    const kol = byKey[raw.kol], at = Math.min(Date.parse(json.published_at), changed.some(c => c.folder === raw.folder.title) ? now - 26 * HOUR : now)
    const { title: name, n, covered } = raw.folder
    const f = folder(kol, name, at - HOUR, version(at, raw.text, raw.images?.join(' '), raw.clip), Array.from({ length: n }, (_, v) => `${name.replace(/ 第.季$|（.*）/, '')} 第${v + 1}${kol.unit}`), covered ? n : 0)
    Object.assign(f, { saves: 40 + random(900), old: at < midnight(now), sent: at })
    judge(f, { grade: name === '一百张必听的唱片' || name === '馆长的猫 第一年' ? 1 : GRADES[i % GRADES.length] }, i % 3 ? me : other, Math.min(at + (20 + random(70)) * 60e3, now - 60e3 * (i + 1)))
    f.pinned = raw.pinned ?? 0
  })
  const named = name => folders.find(f => f.name === name)
  const write = (s, at) => folder(byKey[s.kol], s.folder, at - HOUR, version(at, s.text, s.images, s.clip), s.titles, s.covers)
  const send = (s, at) => Object.assign(write(s, at), { sent: at })
  for (const s of fresh) send(s, now - s.hours * HOUR)
  for (const s of changed) {
    const f = named(s.folder), at = now - s.hours * HOUR
    if (s.text !== undefined) save(f, s.images ? version(at, s.text, s.images) : { ...f.p, id: id(), at, state: 4, text: s.text })
    s.titles?.forEach(t => video(f, t, true, at))
    f.sent = at
  }
  // Judged once, and here again: turned down, or passed and taken down later, then changed and sent in once more.
  for (const s of back) {
    const at = now - s.hours * HOUR, sent = at - 21 * HOUR
    const f = send({ ...s, text: s.before }, sent), added = f.videos.splice(f.videos.length - (s.added ?? 0))
    judge(f, { grade: s.saves ? 2 : 0, reason: s.reason }, other, sent + 2 * HOUR)
    if (s.saves) change(f, { grade: 0, reason: s.reason }, me, sent + 9 * HOUR)
    f.videos.push(...added)
    f.saves = s.saves ?? 0
    save(f, version(at, s.text, s.images, s.clip))
    f.sent = at
  }
  // The KOL whose back office the demo opens: every list has something in it, and every state stands somewhere.
  const sea = byKey.sea
  const mine = (folder, titles, text, images, hours) => write({ kol: 'sea', folder, titles, covers: titles.length, text, images }, now - hours * HOUR)
  mine('海獭的一天', [], '海獭睡觉的时候会牵着手，怕漂散了。', undefined, 0.3)
  // Sent in while its second video was still being processed: that takes until 20 seconds after the demo was opened.
  const night = mine('夜潜', ['夜潜（上）', '夜潜（下）'], '晚上的海和白天是两个地方。', 'jelly13 jelly16', 0.6)
  night.videos[1].status = 2
  night.sent = now - 60e3
  // One of its videos could not be processed: it can be sent in all the same.
  const coral = mine('珊瑚白化', ['珊瑚白化（上）', '珊瑚白化（中）', '珊瑚白化（下）'], '白化不是死亡，是珊瑚在求救。', 'reef13 reef10', 3.2)
  coral.videos[1].status = 4
  // Sent in with one that could not be processed: the reviewers get the other one.
  const kelp = mine('海藻森林', ['海藻森林（上）', '海藻森林（下）'], '海底也有森林，一天能长半米。', 'reef10 jelly13', 3.5)
  kelp.videos[1].status = 4
  kelp.sent = now - 3 * HOUR
  // Sent in, and then its only video could not be processed: it waits no more, sent is still there.
  const wreck = mine('沉船', ['沉船'], '沉下去八十年，成了鱼的房子。', 'jelly5', 2.5)
  wreck.videos[0].status = 4
  wreck.sent = now - 2 * HOUR
  const octopus = mine('章鱼的九个大脑', ['九个大脑（上）', '九个大脑（下）'], '一条手臂一个脑，剩下一个管开会。', 'reef13 jelly5 turtle17', 3)
  octopus.p.pictures[2] = null
  octopus.p.state = 1
  mine('潮间带', ['退潮之后', '石头底下'], '退潮以后的四个小时，石头底下比海里还热闹。', 'reef10 turtle17', 26)
  judge(send({ kol: 'sea', folder: '高原徒步全记录', titles: ['徒步 Day1', '徒步 Day2'], covers: 2, text: '海拔 4700 米的垭口，风大到站不住。\n想一起走的，加群 88231907。', images: 'snow9 mountain7' }, now - 30 * HOUR), { grade: 0, reason: '有广告或联系方式' }, me, now - 27 * HOUR)
  change(named('往期合集 3'), { grade: 0, reason: '侵权' }, other, now - 3 * DAY)
  const edited = named('往期合集 27')
  save(edited, { ...edited.p, id: id(), at: now - 1.5 * HOUR, state: 4, text: `${edited.p.text}\n第二集换了清楚的版本。` })
  const added = named('往期合集 19')
  video(added, '往期合集 19 番外：水母', true, now - 2.2 * HOUR)
  added.sent = now - 2 * HOUR
  const turtle = named('海龟的一生')
  save(turtle, version(now - 50 * HOUR, '一千只小海龟，只有一只能长大。\n全网最全海龟资料，独家首发！', 'turtle11 reef10 reef13'))
  turtle.sent = now - 50 * HOUR
  judge(turtle, { grade: 0, reason: '内容和标题不符' }, me, now - 48 * HOUR)
  Object.assign(named('往期合集 11'), { pinned: 1 }).p.state = 6
  const sounds = send({ kol: 'sea', folder: '海底的声音', titles: ['虾打响指', '鱼在吵架', '鲸的方言', '船开过去的时候'], covers: 4, text: '海底一点也不安静。', images: 'jelly5 reef10' }, now - 45 * HOUR)
  judge(sounds, { grade: 3, videos: { [sounds.videos[3].id]: '画面里有联系方式' } }, me, now - 44 * HOUR)
  // Passed without the video that could not be processed, which is still marked.
  const mangrove = send({ kol: 'sea', folder: '红树林', titles: ['红树林：涨潮', '红树林：根', '红树林：螃蟹'], covers: 3, text: '树长在海里，根露在外面呼吸。', images: 'reef10 turtle7' }, now - 40 * HOUR)
  mangrove.videos[1].status = 4
  judge(mangrove, { grade: 3 }, me, now - 39 * HOUR)
  const books = send({ kol: 'old', folder: '旧书里的信', titles: ['第一封', '第二封'], covers: 0, text: '在旧书里找到的信，念给你听。' }, now - 20 * DAY)
  judge(books, { grade: 3 }, other, now - 19.9 * DAY)
  books.old = true
  for (const [days, by, what] of [
    [0.02, '方舟', '创建 KOL 街头食堂（jietou）'], [0.9, '方舟', `修改 KOL ${sea.name} 的资料，冷启动粉丝 ${sea.fans_base}`], [1.2, '方舟', '创建审核员 周宁（zhouning）'],
    [6, '方舟', '重置审核员 陈默 的密码和二步验证'], [11, '方舟', '换域名：图片换成 tupian-1.example'], [19, '方舟', '停用 KOL 旧书摊（同时隐藏帖子）'], [26, '方舟', '停用审核员 吴桐'],
  ]) note(by, what, now - days * DAY)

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

  function review(m, path, query, body, me) {
    let x
    if (path === '/queue') {
      const today = [0, 0, 0, 0]
      for (const v of verdicts) if (v.kind !== 'change' && v.at >= midnight(Date.now())) today[v.grade]++
      return { name: me.name, items: queue().map(f => ({ id: f.id, version: stamp(f), by: null })), today, find: find_url() }
    }
    if ((x = path.match(/^\/(queue|folders)\/(\d+)(\/verdict|\/again)?$/))) {
      const f = folderOf(x[2])
      if (m !== 'GET') tidy(f)
      const queued = x[1] === 'queue'
      if (queued && (m === 'GET' ? !waits(f) : f.kol.state === 3)) fail(404, 'NOT_FOUND')
      if (m === 'GET') return item(f)
      if (body.version !== stamp(f) || queued && !waits(f)) fail(409, 'INVALID_STATE')
      if (queued) return judge(f, body, me)
      if (x[3] === '/verdict') return change(f, body, me)
      if (!again(f)) fail(409, 'INVALID_STATE')
      f.sent = last(f).sent
      return note(me.name, `放回待审核${label(f)}`)
    }
    if ((x = path.match(/^\/videos\/(\d+)\/verdict$/))) {
      const f = need(folders.find(f => f.videos.some(v => v.id === x[1]))), v = f.videos.find(v => v.id === x[1])
      if (!online(f) || v.status !== (body.reason ? 3 : 6)) fail(409, 'INVALID_STATE')
      body.reason ? Object.assign(v, { status: 6, reason: body.reason }) : show(v, last(f).sent)
      return note(me.name, `单个视频${label(f)}里的《${v.title}》：${body.reason ? said(0, body.reason) : '恢复'}`)
    }
    if (path === '/live') return page(feed(), query, f => ({ id: f.id, kol: f.kol.name, text: f.p.text, folder: f.name, published_at: iso(published(f)), grade: f.grade, saves: f.saves }))
    if (path === '/verdicts') {
      const q = trim(query.get('q')), grade = query.get('grade')
      const rows = verdicts.map(v => ({ ...v, kol: v.kol.name, ...(folders.includes(v.folder) ? { folder_id: v.folder.id, folder: v.folder.name } : { folder_id: null, folder: null }) }))
      const found = rows.filter(v => (!q || [v.kol, v.text, v.folder, v.by].some(t => t?.includes(q))) && (!grade || String(v.grade) === grade)).sort((a, b) => b.at - a.at)
      return page(found, query, ({ id, folder_id, at, by, kol, text, folder, kind, grade, reason }) => ({ id, folder_id, at: iso(at), by, kol, text, folder, kind, grade, reason }))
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
    const kol = k => ({ ...account(k), avatar_url: k.avatar_url, bio: k.bio, fans_base: k.fans_base, follows: k.follows, posts: folders.filter(f => f.kol === k).length, posts_hidden: k.state === 3 && k.posts_hidden })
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
        return note(me.name, `${body.stopped ? '停用' : '恢复'} KOL ${k.name}${body.hide_posts ? '（同时隐藏帖子）' : ''}`)
      }
      if (m === 'PATCH') {
        const { fans_base } = body, name = trim(body.name), bio = trim(body.bio)
        if (!name) fail(400, 'INVALID_ARGUMENT', 'name')
        if (!Number.isInteger(fans_base) || fans_base < 0) fail(400, 'INVALID_ARGUMENT', 'fans_base')
        note(me.name, `修改 KOL ${name} 的资料，冷启动粉丝 ${fans_base}`)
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
    if (path === '/domains') return { items: settings.map(({ key, now, spare, at }) => ({ key, now, spare, adopted: !(Date.now() - at < 6000) })) }
    if ((x = path.match(/^\/domains\/(\w+)$/))) {
      const s = need(settings.find(s => s.key === x[1]))
      if (body.to === s.now) return
      if (s.spare && !s.spare.includes(body.to)) fail(400, 'INVALID_ARGUMENT')
      // The demo cannot look: an address with a 9 in it does not answer.
      if (!/^[a-z0-9-]+(\.[a-z0-9-]+)+$|@/.test(body.to) || body.to.includes('9')) fail(409, 'NOT_REACHABLE')
      note(me.name, `换域名：${setting_name[s.key]}换成 ${body.to}`)
      return void Object.assign(s, { spare: s.spare && [...s.spare.filter(d => d !== body.to), s.now], now: body.to, at: Date.now() })
    }
    if (path === '/log') {
      const q = trim(query.get('q'))
      return page(log.filter(l => !q || l.who.includes(q) || l.what.includes(q)).sort((a, b) => b.at - a.at), query, l => ({ ...l, at: iso(l.at) }))
    }
  }

  // ---- the back office of a KOL

  const kolVideo = v => ({ id: v.id, title: v.title, duration_sec: [3, 5, 6].includes(v.status) ? v.duration_sec : null, cover_url: v.cover_url, status: v.status, size_bytes: v.size_bytes, created_at: iso(v.created_at), reason: v.reason })
  const listOf = f => (f.p.state === 5 ? 'published' : f.p.state === 6 ? 'hidden' : asked(f) ? 'waiting' : f.p.state === 7 ? 'rejected' : 'draft')
  const content = v => ({ status: v.state, reason: v.reason, text: v.text, media_type: v.type, image_urls: v.pictures.map(i => i?.url ?? null), image_small_urls: v.pictures.map(i => i?.small ?? null), video_url: v.film?.url ?? null })
  function kolPost(f) {
    const n = state => f.videos.filter(v => v.status === state).length
    return {
      ...content(f.p), id: f.id, folder_name: f.name, list: listOf(f), version: latest(f).id, draft: f.d && content(f.d),
      sent_at: asked(f) ? iso(f.sent) : null, saved_at: iso(latest(f).at), published_at: online(f) ? iso(published(f)) : null, pinned: !!f.pinned, was_live: !!passed(f),
      videos: { uploading: n(1), processing: n(2), failed: n(4), fresh: n(5), live: n(3), refused: n(6) }, todo: todo(f),
    }
  }
  // A new content. kept has one entry for each of its files, null for one that is on its way.
  function draft(body, kept) {
    const { media_type: type } = body
    if (!type && !trim(body.text)) fail(400, 'INVALID_ARGUMENT', 'text')
    if (kept.length < [0, 1, 1][type] || kept.length > [0, 9, 1][type]) fail(400, 'INVALID_ARGUMENT', 'media_count')
    return { id: id(), at: Date.now(), state: kept.includes(null) ? 1 : 4, reason: null, text: trim(body.text), type, pictures: type === 1 ? kept : [], film: type === 2 ? kept[0] : null }
  }
  const files = (f, v) => (v.type === 2 ? [v.film] : v.pictures).flatMap((file, n) => (file ? [] : upload('post', { f, v, n }, (v.type === 2 ? 50 : 20) * MB)))
  const titled = (text, field, max) => (trim(text) && [...trim(text)].length <= max ? trim(text) : fail(400, 'INVALID_ARGUMENT', field))
  const free = f => f.sent && fail(409, 'INVALID_STATE') // what waits for a verdict stays as it is
  let visited = false
  function kol(m, path, query, body, me) {
    const mine = folders.filter(f => f.kol === me)
    let x
    if (path === '/me' && m === 'PATCH') Object.assign(me, { name: titled(body.name, 'name', 32), bio: trim(body.bio) })
    if (path === '/me') return { id: me.id, account: me.account, name: me.name, bio: me.bio, avatar_url: me.avatar_url, fans_base: me.fans_base, fans: me.fans_base + me.follows, find: find_url() }
    if (path === '/me/avatar-upload') return { upload: upload('avatar', { k: me }, 2 * MB) }

    if (path === '/posts/counts') {
      const n = Object.fromEntries(['draft', 'waiting', 'rejected', 'published', 'hidden'].map(list => [list, mine.filter(f => listOf(f) === list).length]))
      const alert = list => mine.some(f => listOf(f) === list && ((f.d?.reason && !asked(f)) || latest(f).state === 3 || f.videos.some(v => v.status === 4 || v.status === 6)))
      return { ...n, draft_alert: alert('draft'), waiting_alert: alert('waiting'), published_alert: alert('published'), hidden_alert: alert('hidden') }
    }
    if (path === '/posts' && m === 'GET') {
      if (!visited && me === sea) (visited = true), setTimeout(() => night.videos[1]?.status === 2 && (night.videos[1].status = 5), 20000)
      const list = query.get('list'), at = list === 'waiting' ? f => f.sent : list === 'published' || list === 'hidden' ? published : f => latest(f).at
      return page(mine.filter(f => listOf(f) === list).sort((a, b) => at(b) - at(a)), query, kolPost)
    }
    if (path === '/posts') {
      const v = draft(body, Array(body.media_count).fill(null)), f = folder(me, titled(body.folder_name, 'folder_name', 64), v.at, v)
      return { post: kolPost(f), uploads: files(f, v) }
    }
    if ((x = path.match(/^\/posts\/(\d+)(\/\w+)?$/))) {
      const f = need(mine.find(f => f.id === x[1])), now = latest(f)
      if (m !== 'GET') tidy(f)
      if (x[2] === '/sent') {
        if (body.sent && !f.sent) {
          if (body.from !== now.id || todo(f)) fail(409, 'INVALID_STATE')
          f.sent = Date.now()
        } else if (!body.sent) f.sent = f.sent ? null : fail(409, 'INVALID_STATE')
      } else if (x[2] === '/draft') {
        free(f)
        f.d = f.d ? null : fail(409, 'INVALID_STATE')
      } else if (x[2] === '/pinned') f.pinned = body.pinned ? f.pinned || Date.now() : 0
      else if (x[2] === '/hidden') online(f) ? (f.p.state = body.hidden ? 6 : 5) : fail(409, 'INVALID_STATE')
      else if (m === 'DELETE') {
        free(f)
        return passed(f) ? fail(409, 'INVALID_STATE') : void folders.splice(folders.indexOf(f), 1)
      } else if (m === 'PUT') {
        free(f)
        if (body.from !== now.id) fail(409, 'INVALID_STATE')
        // keep: for each file of the new version its place in the last one, or null: a new file comes there.
        const had = now.type === 2 ? [now.film] : now.pictures
        const v = draft(body, body.keep.map(k => (k === null ? null : had[k] ?? fail(400, 'INVALID_ARGUMENT', 'keep'))))
        save(f, v)
        return { post: kolPost(f), uploads: files(f, v) }
      }
      return kolPost(f)
    }

    if ((x = path.match(/^\/folders\/(\d+)$/))) {
      const f = need(mine.find(f => f.id === x[1]))
      f.name = titled(body.name, 'name', 64)
      return { id: f.id, name: f.name }
    }
    if ((x = path.match(/^\/folders\/(\d+)\/(videos|video-order)$/))) {
      const f = need(mine.find(f => f.id === x[1]))
      if (x[2] === 'video-order') {
        if (body.video_ids.length !== f.videos.length || body.video_ids.some(v => !f.videos.some(w => w.id === v))) fail(409, 'INVALID_STATE')
        return void f.videos.sort((a, b) => body.video_ids.indexOf(a.id) - body.video_ids.indexOf(b.id))
      }
      if (m === 'GET') return page(f.videos, query, kolVideo)
      tidy(f)
      free(f)
      const v = video(f, titled(body.title, 'title', 128), false, Date.now(), { status: 1, size_bytes: body.size_bytes })
      return { video: kolVideo(v), upload: upload('video', v, body.size_bytes) }
    }
    if ((x = path.match(/^\/videos\/(\d+)(\/cover-upload)?$/))) {
      const f = need(mine.find(f => f.videos.some(v => v.id === x[1]))), v = f.videos.find(v => v.id === x[1])
      if (x[2]) return { upload: upload('cover', v, 20 * MB) }
      if (m === 'PATCH') {
        v.title = titled(body.title, 'title', 128)
        return kolVideo(v)
      }
      tidy(f)
      if (v.status === 2 || v.status === 5) free(f)
      return void f.videos.splice(f.videos.indexOf(v), 1)
    }
  }

  // What the worker does with a file that has arrived. Answers an error status, or nothing.
  const isImage = async blob => {
    const s = String.fromCharCode(...new Uint8Array(await blob.slice(0, 12).arrayBuffer()))
    return s.startsWith('\xff\xd8\xff') || s.startsWith('\x89PNG') || (s.startsWith('RIFF') && s.slice(8, 12) === 'WEBP')
  }
  async function arrived(token, blob) {
    const { kind, target } = uploads[token]
    if (kind === 'video') {
      target.status = 2
      // A file with 失败 in its name stands for one that cannot be processed.
      return void setTimeout(() => (target.status = target.title.includes('失败') ? 4 : 5), 8000)
    }
    const picture = kind !== 'post' || target.v.type === 1
    const bitmap = picture && (await isImage(blob)) && (await createImageBitmap(blob).catch(() => null))
    if (picture && !bitmap) {
      if (kind === 'post' && target.v.state === 1) target.v.state = 3
      return 415
    }
    const url = URL.createObjectURL(blob)
    if (kind === 'avatar') {
      target.k.avatar_url = url
      return void (target.by && note(target.by.name, `上传 KOL ${target.k.name} 的新头像`))
    }
    if (kind === 'cover') return void (target.cover_url = url)
    const { f, v, n } = target
    if (latest(f) !== v || v.state !== 1 || !folders.includes(f)) return 404 // a newer version has taken its place, or it is gone
    if (picture) {
      v.pictures[n] = { small: url, url, size: [bitmap.width, bitmap.height] }
      if (!v.pictures.includes(null)) v.state = 4
    } else {
      v.state = 2
      setTimeout(() => {
        v.film = { url, poster: null, size: [640, 360] }
        v.state = 4
      }, 5000)
    }
  }

  // ---- the 发现 page of one user, who follows some

  const followed = new Set(['小满在路上', '表格老王', '胶片阿远', '阿杰健身', '馆长和他的猫'].map(name => kols.find(k => k.name === name)))
  function find(m, path, query) {
    const kol = path.match(/^\/kols\/(\d+)(\/follow)?$/)
    if (kol) {
      const k = need(kols.find(k => k.id === kol[1]))
      if (kol[2]) m === 'PUT' ? followed.add(k) : followed.delete(k)
      return kol[2] ? undefined : { ...brief(k), bio: k.bio, fans: k.fans_base + k.follows, followed: followed.has(k) }
    }
    if (path === '/follows') return { items: [...followed].map(k => ({ ...brief(k), has_new: false })) }
    if (path !== '/feed') fail(401, 'UNAUTHENTICATED')
    const of = query.get('kol_id')
    const list = of ? feed().filter(f => f.kol.id === of).sort((a, b) => b.pinned - a.pinned || published(b) - published(a))
      : query.get('following') ? feed().filter(f => followed.has(f.kol)).sort((a, b) => published(b) - published(a)) : feed()
    return page(list, query, f => {
      const { p: v, pinned } = f, urls = v.pictures.map(i => i.url)
      return {
        id: v.id, kol: brief(f.kol), text: v.text, media_type: v.type, image_urls: urls, image_small_urls: urls, video_url: v.film?.url ?? null, video_poster_url: v.film?.poster ?? null,
        media_sizes: (v.film ? [v.film] : v.pictures).map(({ size: [width, height] }) => ({ width, height })), folder: { id: f.id, name: f.name }, pinned: !!pinned, published_at: iso(published(f)),
        badge: f.name === '海上钢琴师 完整解说' ? 'hang' : f.grade === 1 ? 'top' : null, // nobody can give a 夯 yet: this one is here to be looked at
      }
    })
  }

  async function answer(office, method, path, body, token) {
    await new Promise(r => setTimeout(r, 120))
    const [route, q] = path.split('?'), query = new URLSearchParams(q)
    try {
      let out
      if (office === 'find') out = find(method, route, query)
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

  // What the bar of the demo can make happen, to the folder on the review desk or to nobody's in particular.
  let sent = 0
  const act = {
    more() {
      const s = more[sent++ % more.length]
      send({ ...s, folder: sent > more.length ? `${s.folder} ${sent}` : s.folder }, Date.now())
      return `${byKey[s.kol].name} 刚发了一条，排在待审核的最后面。`
    },
    edit(fid) {
      const f = folderOf(fid), from = subject(f)
      save(f, { ...from, id: id(), at: Date.now(), state: 4, text: `${from.text}\n（刚刚补充：第三集的声音已经修好了）`.trim() })
      f.sent = Date.now()
      return 'KOL 取消送审，改了正文，又提交了。最多 5 秒，审核台会换成新的内容；在那之前按 1–4，结果不会生效。'
    },
    cancel(fid) {
      folderOf(fid).sent = null
      return 'KOL 取消了送审。最多 5 秒，审核台会自己换下一条。'
    },
    other(fid) {
      judge(folderOf(fid), { grade: 2 }, other)
      return '陈默 先审完了这条，定为人上人。先提交的算数，你这边会自己换下一条。'
    },
  }
  const film = vid => folders.flatMap(f => f.videos).find(v => v.id === vid)?.url
  return { answer, arrived, uploads, act, id, enter, film, first: { review: me, admin: admins[0], kol: sea } }
})()
