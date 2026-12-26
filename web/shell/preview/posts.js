// Preview only: the KOLs and posts of the 发现 demo. The pictures and films come from media.mjs. Runs in the
// shell's window; the 发现 iframe reads it from there.
window.__DEMO_POSTS__ = (function () {
  const { photos, faces, clips } = window.__DEMO_MEDIA__
  const url = (b64, type) => URL.createObjectURL(new Blob([Uint8Array.from(atob(b64), c => c.charCodeAt(0))], { type }))
  for (const p of Object.values(photos)) p.url = url(p.data, 'image/webp')
  for (const c of Object.values(clips)) {
    c.url = url(c.data, 'video/mp4')
    c.poster = url(c.poster, 'image/webp')
  }
  const face = name => url(faces[name], 'image/webp')

  // A long screenshot: lines of text, to see how a very tall picture opens.
  function longShot(width, height, title) {
    let rows = ''
    for (let y = 190, n = 1; y < height - 60; y += 76, n++) rows += `<text x="44" y="${y}" font-size="30" fill="#3a3631">${n}. 这是第 ${n} 行，全屏后应能看清并往下滑</text>`
    return 'data:image/svg+xml,' + encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" font-family="sans-serif"><rect width="100%" height="100%" fill="#fffdf8"/><text x="44" y="104" font-size="46" font-weight="bold" fill="#1f1e1d">${title}</text>${rows}</svg>`)
  }

  // covers: photos that stand for the covers of this KOL's videos. unit: how the videos are counted.
  const kols = {
    show: { name: '剧场放映员', fans: 128400, unit: '集', bio: '老剧新看。每周三、周六更新，把一整季按顺序整理好再发。\n想看什么在后台留言。', covers: ['lantern18', 'temple18', 'shrine13', 'temple9', 'lantern0', 'temple1'] },
    travel: { name: '小满在路上', fans: 86300, unit: '集', bio: '辞职第三年，还在路上。\n拍风景，也拍路上遇到的人和饭。', covers: ['back13', 'desert17', 'snow9', 'train2', 'mountain7', 'shrine3'] },
    cook: { name: '老周下厨房', fans: 342100, unit: '道', bio: '开了二十年面馆，现在把配方都教给你。', covers: ['noodle4', 'dimsum10', 'barbecue7', 'noodle13', 'dimsum13', 'noodle9'] },
    cat: { name: '馆长和他的猫', fans: 53800, unit: '集', bio: '家里六只，都是捡的。', covers: ['cat2', 'cat14', 'cat10', 'cat12', 'cat18', 'cat4'] },
    fit: { name: '阿杰健身', fans: 9120, unit: '天', bio: '在家也能练。没有器械，一块垫子就够。', covers: ['yoga15', 'gym12', 'yoga0', 'gym11', 'yoga16', 'gym0'] },
    excel: { name: '表格老王', fans: 860, unit: '课', bio: '', covers: ['laptop7', 'coffee11'] },
    film: { name: '深夜影院', fans: 2310000, unit: '段', bio: '一个人讲电影讲了九年。这里放完整的解说合集，也放一些剪不进视频的边角料。喜欢的片子会反复看，所以更新很慢，但每一条都是认真写的稿子。不接推广，不做速看，不剧透结局（除非那部电影的结局本身就是重点）。每年会把旧稿重新录一遍，声音比以前沉，语速也慢了，有人说不习惯，有人说更耐听。', covers: ['theatre3', 'piano19', 'liner10', 'cine12', 'theatre12', 'piano1'] },
    sea: { name: '晨曦的放映室', fans: 45210, unit: '集', bio: '纪录片爱好者。', covers: ['jelly13', 'turtle17', 'reef13', 'turtle11', 'jelly5', 'turtle7'] },
    photo: { name: '胶片阿远', fans: 27600, unit: '课', bio: '胶片相机和街头摄影。照片都是自己拍、自己冲的。', covers: ['camera15', 'camera8', 'skyline7', 'camera1', 'train14'] },
    vinyl: { name: '黑胶唱片铺', fans: 6420, unit: '期', bio: '每周介绍一张老唱片。', covers: ['vinyl15', 'vinyl6', 'vinyl18', 'piano11'] },
    anime: { name: '番剧君', fans: 15600, unit: '集', bio: '新番导视、旧番补完。', covers: ['shrine0', 'sakura4', 'snow10', 'temple3', 'temple14'] },
    demo: { name: '牛牛网盘', fans: 0, unit: '集', bio: '这个账号只在演示里有，用来放几种特殊情况。', covers: ['cow12'] },
    // No face of its own, to see what stands in for one.
    long: { name: '特别特别长的名字用来看一行放不下的样子', fans: 9999, unit: '集', bio: '', covers: ['desert5', 'sunrise15', 'mountain5', 'skyline15'] },
  }
  Object.entries(kols).forEach(([key, k], i) => Object.assign(k, { id: String(i + 1), avatar_url: faces[key] ? face(key) : null }))
  // Whom the user follows at the start, the latest first.
  const followed = ['travel', 'cat', 'film', 'cook', 'photo', 'show', 'vinyl'].map(key => kols[key])

  // saved: the folder is in the drive from the start, at this place in the list of mock.js. The others are
  // made up there from this: name, number of videos, seconds of the first, with covers or without.
  const files = (title, n, sec, covered) => ({ title, n, sec, covered })
  const min = 60e3, hour = 60 * min, day = 24 * hour
  const list = [
    { kol: 'show', ago: 6 * min, folder: files('唐朝诡事录 第一季', 14, 2610, true), saved: 0,
      text: '第一季全部整理好了，12 集正片加预告、花絮，按顺序排的。\n放几张灯笼和楼阁，左右滑着看。', images: ['lantern0', 'temple18', 'lantern18', 'shrine13', 'temple1', 'temple9'] },
    { kol: 'film', ago: 52 * min, folder: files('海上钢琴师 完整解说', 6, 1985, true),
      text: '他这一生没有下过船。\n六段解说连起来看，是一部两小时的长片。', clip: 'piano' },
    { kol: 'cat', ago: 1.6 * hour, folder: files('馆长的猫 第一年', 12, 410, true),
      text: '橘子今天满三岁。\n捡回来的时候只有一个手掌大，现在七公斤。', images: ['cat2', 'cat9', 'cat5', 'cat16'] },
    { kol: 'excel', ago: 3 * hour, folder: files('Excel 实战技巧', 8, 960, false), saved: 3,
      text: '很多人问我 Excel 从哪里学起，我的建议一直没变：先学数据透视表，再学函数。\n\n原因很简单。透视表解决的是“把一堆数据变成一个结论”，这是老板每天都在要的东西；函数解决的是“把一个格子算对”，这是你自己的事。\n\n先学会前者，你会立刻变得有用，然后才有时间慢慢学后者。\n\n这一套八节课就是按这个顺序排的：\n1. 快捷键\n2. 数据透视表\n3. VLOOKUP\n4. 条件格式\n5. 图表\n6. 宏\n7. 函数嵌套\n8. 打印设置\n\n每节十五分钟左右，跟着做一遍，比看三遍有用。' },
    { kol: 'travel', ago: 4.5 * hour, folder: files('从雪山到沙漠 30 天', 18, 1320, true), pinned: 1,
      text: '三十天，从富士山走到撒哈拉。\n一天一集，最后一集是在沙丘上等到的银河。', clip: 'road' },
    { kol: 'cook', ago: 6 * hour, folder: files('一碗面的一百种做法', 26, 540, true),
      text: '汤底是关键。骨头先焯水，再小火四个钟头，别偷懒。', images: ['noodle1', 'noodle13', 'dimsum7', 'noodle4', 'noodle9'] },
    { kol: 'fit', ago: 9 * hour, folder: files('30 天在家练肩背', 30, 640, true),
      text: '新的一套，专门给久坐的人。第一周每天只要八分钟。', clip: 'gym' },
    { kol: 'sea', ago: 20 * hour, folder: files('深海纪录片解说', 4, 1740, true), saved: 5,
      text: '光照不到的地方，也有四季。', images: ['jelly16'] },
    { kol: 'anime', ago: 1.1 * day, folder: files('动画电影鉴赏', 9, 880, true),
      text: '开源动画短片《Sintel》，十五年前的画面，现在看还是能打。\n九部独立动画，一次看完。', clip: 'sintel' },
    { kol: 'photo', ago: 1.3 * day, folder: files('胶片入门 10 课', 10, 1100, true), pinned: 1,
      text: '第一台胶片机怎么选？看这一条就够了。\n预算三百、一千、三千，各推荐一台。', images: ['camera1', 'camera15', 'camera8'] },
    { kol: 'long', ago: 2.2 * day, folder: files('一整季纪录片', 24, 3010, true),
      text: '九张图发满是这个样子。', images: ['desert5', 'milky8', 'mountain5', 'desert16', 'sunrise15', 'milky7', 'snow4', 'skyline15', 'desert14'] },
    { kol: 'vinyl', ago: 2.4 * day, folder: files('一百张必听的唱片', 40, 1500, true),
      text: '下雨天适合听这一张。', images: ['vinyl6', 'vinyl18', 'vinyl15'] },
    { kol: 'demo', ago: 2.6 * day, folder: files('（演示）刚下架的内容', 3, 300, false), hidden: true,
      text: '（演示）这条刚被作者下架，但你的列表还没刷新。点【获得资源】，会看到“内容已下架”。', images: ['cow5'] },
    { kol: 'demo', ago: 3.1 * day, folder: files('（演示）保存失败一次', 3, 300, false), flaky: true,
      text: '（演示）这条第一次点【立即保存】会失败，再点一次就能保存。', images: ['cow12', 'cow4'] },
    { kol: 'demo', ago: 3.6 * day, folder: files('（演示）长截图', 1, 88, false),
      text: '（演示）只有一张很长的截图：点开后和屏幕一样宽，往下滑着看。', long: true },
    { kol: 'film', ago: 4 * day, folder: files('科幻短片放映室', 11, 760, true), pinned: 2,
      text: '开源科幻短片《钢铁之泪》，全片十二分钟，特效全部是志愿者做的。', clip: 'steel' },
    { kol: 'travel', ago: 4.4 * day, folder: files('日本铁道慢行', 15, 1450, true), pinned: 2, text: '坐最慢的车，看最好的海。', images: ['shrine3', 'train7', 'shrine0', 'snow10', 'temple3'] },
    { kol: 'film', ago: 5 * day, folder: files('深夜影院 2025 年合集', 60, 2400, true), pinned: 1, images: ['theatre3', 'cine11', 'theatre12'], text: '' },
    { kol: 'sea', ago: 5.5 * day, folder: files('海龟的一生', 6, 1620, true), text: '一千只小海龟，只有一只能长大。', images: ['turtle11', 'reef10', 'reef13'] },
  ]
  // Older ones, so that there is a second page to load. They take a KOL's photos in turn.
  const lines = {
    show: '今天整理到这里，周末慢慢看。', travel: '有人催更，那就提前发。', cook: '老规矩，按顺序排好了，跟着做就行。', cat: '六只都在，没有打架。',
    fit: '这一套我自己练了三遍。', sea: '补一批之前漏掉的。', photo: '周末扫街，冲了两卷。', anime: '新番追完了，补几部老的。',
  }
  const names = Object.keys(lines)
  for (let i = 0; i < 32; i++) {
    const key = names[i % names.length], { covers } = kols[key]
    const n = i % 4 === 3 ? 0 : 1 + (i % 3)
    list.push({ kol: key, ago: (6 + i * 1.7) * day, folder: files(`往期合集 ${32 - i}`, 3 + (i % 9), 700 + i * 31, i % 2 === 0), text: lines[key],
      ...(n && { images: Array.from({ length: n }, (_, j) => covers[(i + j * 2) % covers.length]).filter((v, j, all) => all.indexOf(v) === j) }) })
  }

  const posts = list.map((p, i) => {
    const kol = kols[p.kol]
    const film = clips[p.clip]
    const images = p.long ? [longShot(750, 2400, '观看顺序')] : (p.images || []).map(key => photos[key].url)
    const sizes = p.long ? [[750, 2400]] : film ? [film.size] : (p.images || []).map(key => photos[key].size)
    return {
      raw: { ...p, unit: kol.unit, covers: kol.covers.map(key => photos[key].url) },
      json: {
        id: String(9000 - i), kol: { id: kol.id, name: kol.name, avatar_url: kol.avatar_url }, text: p.text,
        media_type: film ? 2 : sizes.length ? 1 : 0,
        image_urls: images, image_small_urls: images,
        video_url: film ? film.url : null, video_poster_url: film ? film.poster : null,
        media_sizes: sizes.map(([width, height]) => ({ width, height })),
        folder: { id: String(p.saved === undefined ? 700 + i : 500 + p.saved), name: p.folder.title }, pinned: !!p.pinned,
        published_at: new Date(Date.now() - p.ago).toISOString().replace(/\.\d+Z$/, 'Z'),
      },
    }
  })
  return { kols: Object.values(kols), followed, posts }
})()
