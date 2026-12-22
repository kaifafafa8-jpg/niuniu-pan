// Preview only: the posts of the 发现 demo and their pictures, drawn here so that nothing in the demo is
// anyone's photo. Runs in the shell's window; the 发现 iframe reads it from there.
window.__DEMO_POSTS__ = (function () {
  const uri = svg => 'data:image/svg+xml,' + encodeURIComponent(svg)

  // A landscape in a few flat layers, different for every seed, with its place in the post written on it.
  const moods = [
    ['#f3d9b8', '#e8a87c', '#c1664a', '#7a3b36', '#fff3df'],
    ['#cfe3e8', '#8fb9c4', '#4f8393', '#21485a', '#fdf6e3'],
    ['#dfe5cb', '#aabf8a', '#6e8d5a', '#35502f', '#fff8dd'],
    ['#e9d5e3', '#c294b4', '#85557f', '#432a4a', '#ffeef2'],
    ['#2b3350', '#3d4a72', '#5d6a96', '#161b2e', '#f4e7b5'],
    ['#f0e4d2', '#d6bd97', '#a5845a', '#5b4630', '#ffffff'],
  ]
  function picture(seed, width, height, label) {
    let s = seed * 7919 + 13
    const rnd = () => (s = (s * 16807) % 2147483647) / 2147483647
    const [sky, far, mid, near, sun] = moods[seed % moods.length]
    const w = 100 * Math.sqrt(width / height), h = 10000 / w
    const ridge = (y, rough) => {
      let d = `M0 ${h} L0 ${y}`
      const n = Math.ceil(w / 14)
      for (let i = 1; i <= n; i++) {
        const x = (i / n) * w
        d += ` Q ${x - w / n / 2} ${y + (rnd() - 0.5) * rough} ${x} ${y + (rnd() - 0.5) * rough * 0.6}`
      }
      return `${d} L${w} ${h}Z`
    }
    const r = 7 + rnd() * 7
    return uri(
      `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${w} ${h}">` +
      `<rect width="100%" height="100%" fill="${sky}"/><circle cx="${w * (0.25 + rnd() * 0.5)}" cy="${h * (0.2 + rnd() * 0.2)}" r="${r}" fill="${sun}"/>` +
      `<path d="${ridge(h * 0.52, h * 0.22)}" fill="${far}"/><path d="${ridge(h * 0.68, h * 0.2)}" fill="${mid}"/><path d="${ridge(h * 0.84, h * 0.14)}" fill="${near}"/>` +
      `<text x="${w / 2}" y="${h - 5}" font-family="sans-serif" font-size="5" fill="#fff" fill-opacity=".85" text-anchor="middle">${label}</text></svg>`)
  }
  // A long screenshot: lines of text, to see how a very tall picture opens.
  function longShot(width, height, title) {
    let rows = ''
    for (let y = 190, n = 1; y < height - 60; y += 76, n++) rows += `<text x="44" y="${y}" font-size="30" fill="#3a3631">${n}. 这是第 ${n} 行，全屏后应能看清并往下滑</text>`
    return uri(`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" font-family="sans-serif"><rect width="100%" height="100%" fill="#fffdf8"/><text x="44" y="104" font-size="46" font-weight="bold" fill="#1f1e1d">${title}</text>${rows}</svg>`)
  }
  const face = (a, b, sign) => uri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 96 96"><rect width="96" height="96" fill="${a}"/><circle cx="70" cy="26" r="30" fill="${b}"/><text x="46" y="66" font-family="serif" font-size="46" fill="#fff" text-anchor="middle">${sign}</text></svg>`)

  const kols = {
    show: { name: '剧场放映员', avatar_url: face('#7a3b36', '#c1664a', '剧'), fans: 128400, bio: '老剧新看。每周三、周六更新，把一整季按顺序整理好再发。\n想看什么在后台留言。', followed: true },
    fit: { name: '阿杰健身', avatar_url: face('#21485a', '#4f8393', '杰'), fans: 9120, bio: '在家也能练。没有器械，一块垫子就够。', followed: false },
    excel: { name: '表格老王', avatar_url: null, fans: 860, bio: '', followed: false },
    film: { name: '深夜影院', avatar_url: face('#161b2e', '#5d6a96', '夜'), fans: 2310000, bio: '一个人讲电影讲了九年。这里放完整的解说合集，也放一些剪不进视频的边角料。喜欢的片子会反复看，所以更新很慢，但每一条都是认真写的稿子。不接推广，不做速看，不剧透结局（除非那部电影的结局本身就是重点）。每年会把旧稿重新录一遍，声音比以前沉，语速也慢了，有人说不习惯，有人说更耐听。', followed: true },
    sea: { name: '晨曦的放映室', avatar_url: face('#35502f', '#6e8d5a', '曦'), fans: 45210, bio: '纪录片爱好者。', followed: false },
    anime: { name: '番剧君', avatar_url: null, fans: 15600, bio: '新番导视、旧番补完。', followed: false },
    demo: { name: '牛牛网盘', avatar_url: null, fans: 0, bio: '这个账号只在演示里有，用来放几种特殊情况。', followed: false },
    long: { name: '一个名字特别特别长的作者用来看一行放不下的样子', avatar_url: null, fans: 9999, bio: '', followed: false },
  }
  Object.values(kols).forEach((k, i) => (k.id = String(i + 1)))

  // saved: the folder is in the drive from the start, at this place in the list of mock.js. The others are
  // made up there from this: name, number of videos, seconds of the first, with covers or without.
  const files = (title, n, sec, covered) => ({ title, n, sec, covered })
  const min = 60e3, hour = 60 * min, day = 24 * hour
  const list = [
    { kol: 'show', ago: 6 * min, folder: files('唐朝诡事录 第一季', 14, 2610, true), saved: 0,
      text: '第一季全部整理好了，12 集正片加预告、花絮，按顺序排的。\n剧照放几张，左右滑着看。', images: [[1080, 1440], [1440, 1080], [1080, 1080], [1080, 1920], [1600, 900], [1080, 1350]] },
    { kol: 'film', ago: 52 * min, folder: files('海上钢琴师 完整解说', 6, 1985, true),
      text: '他这一生没有下过船。\n六段解说连起来看，是一部两小时的长片。', video: 'wide' },
    { kol: 'excel', ago: 3 * hour, folder: files('Excel 实战技巧', 8, 960, false), saved: 3,
      text: '很多人问我 Excel 从哪里学起，我的建议一直没变：先学数据透视表，再学函数。\n\n原因很简单。透视表解决的是“把一堆数据变成一个结论”，这是老板每天都在要的东西；函数解决的是“把一个格子算对”，这是你自己的事。\n\n先学会前者，你会立刻变得有用，然后才有时间慢慢学后者。\n\n这一套八节课就是按这个顺序排的：\n1. 快捷键\n2. 数据透视表\n3. VLOOKUP\n4. 条件格式\n5. 图表\n6. 宏\n7. 函数嵌套\n8. 打印设置\n\n每节十五分钟左右，跟着做一遍，比看三遍有用。' },
    { kol: 'fit', ago: 7 * hour, folder: files('30 天在家练肩背', 30, 640, true),
      text: '新的一套，专门给久坐的人。第一周每天只要八分钟。', video: 'tall' },
    { kol: 'sea', ago: 20 * hour, folder: files('深海纪录片解说', 4, 1740, true), saved: 5,
      text: '光照不到的地方，也有四季。', images: [[1080, 1440]] },
    { kol: 'anime', ago: 1.3 * day, folder: files('一月新番导视', 5, 420, true), text: '一月新番，先看哪几部？', images: [[1600, 900]] },
    { kol: 'long', ago: 2.2 * day, folder: files('一整季纪录片', 24, 3010, true),
      text: '九张图发满是这个样子。', images: [[1080, 1080], [1080, 1440], [1440, 1080], [1080, 1080], [900, 1600], [1080, 1350], [1920, 1080], [1080, 1440], [1080, 1080]] },
    { kol: 'demo', ago: 2.6 * day, folder: files('（演示）刚下架的内容', 3, 300, false), hidden: true,
      text: '（演示）这条刚被作者下架，但你的列表还没刷新。点【获得资源】，会看到“内容已下架”。' },
    { kol: 'demo', ago: 3.1 * day, folder: files('（演示）保存失败一次', 3, 300, false), flaky: true,
      text: '（演示）这条第一次点【立即保存】会失败，再点一次就能保存。' },
    { kol: 'demo', ago: 3.6 * day, folder: files('（演示）长截图', 1, 88, false),
      text: '（演示）只有一张很长的截图：点开后和屏幕一样宽，往下滑着看。', long: true },
    { kol: 'film', ago: 5 * day, folder: files('深夜影院 2025 年合集', 60, 2400, true), images: [[1920, 1080], [1920, 1080], [1920, 1080]], text: '' },
  ]
  const lines = ['今天整理到这里。', '存下来周末慢慢看。', '这一套我自己看了三遍。', '老规矩，按顺序排好了。', '补一批之前漏掉的。', '有人催更，那就提前发。']
  const small = ['show', 'fit', 'excel', 'film', 'sea', 'anime']
  for (let i = 0; i < 34; i++) {
    const kind = i % 3
    list.push({ kol: small[i % 6], ago: (6 + i * 1.7) * day, folder: files(`往期合集 ${34 - i}`, 3 + (i % 9), 700 + i * 31, i % 2 === 0), text: lines[i % 6],
      ...(kind === 1 && { images: Array.from({ length: 1 + (i % 4) }, (_, n) => [[1080, 1440], [1080, 1080], [1440, 1080]][(i + n) % 3]) }), ...(i % 12 === 5 && { video: i % 24 === 5 ? 'wide' : 'tall' }) })
  }

  const film = { wide: [640, 360], tall: [360, 640] }
  const media = window.__DEMO_MEDIA__
  for (const name in film) media[name].url = URL.createObjectURL(new Blob([Uint8Array.from(atob(media[name].video), c => c.charCodeAt(0))], { type: 'video/mp4' }))
  const posts = list.map((p, i) => {
    const sizes = p.long ? [[750, 2400]] : p.images || (p.video ? [film[p.video]] : [])
    return {
      raw: p,
      json: {
        id: String(9000 - i), kol: { id: kols[p.kol].id, name: kols[p.kol].name, avatar_url: kols[p.kol].avatar_url }, text: p.text,
        media_type: p.video ? 2 : sizes.length ? 1 : 0,
        image_urls: p.long ? [longShot(750, 2400, '观看顺序')] : (p.images || []).map(([w, h], n) => picture(i * 3 + n, w, h, `图 ${n + 1} / ${p.images.length}`)),
        video_url: p.video ? media[p.video].url : null, video_poster_url: p.video ? media[p.video].poster : null,
        media_sizes: sizes.map(([width, height]) => ({ width, height })),
        folder: { id: String(p.saved === undefined ? 700 + i : 500 + p.saved), name: p.folder.title }, published_at: new Date(Date.now() - p.ago).toISOString().replace(/\.\d+Z$/, 'Z'),
      },
    }
  })
  return { kols: Object.values(kols), posts }
})()
