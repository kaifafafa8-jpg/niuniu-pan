// Preview only: what the KOLs of ../../shell/preview/posts.js have sent in and nobody has judged yet. Read by world.js.
window.__SAMPLES__ = (function () {
  const essay = `很多人问我 Excel 从哪里学起，我的建议一直没变：先学数据透视表，再学函数。

原因很简单。透视表解决的是“把一堆数据变成一个结论”，这是老板每天都在要的东西；函数解决的是“把一个格子算对”，这是你自己的事。先学会前者，你会立刻变得有用，然后才有时间慢慢学后者。

这一版是重录的。去年那套八节课，收到最多的留言是“听懂了，但是自己打开表格还是不会”。我想了很久，问题出在例子上：我用的是编出来的数据，干干净净，每一列都对齐。真实的表不是这样的。真实的表里有合并单元格，有人把“三千”写成“3k”，有人在数字后面打了一个空格，同一家客户有四种写法。

所以这一版从头到尾只用一张表：一家小超市真实的流水，两万三千行，所有该有的毛病它都有。第一节课就从收拾它开始。

八节课的顺序：
1. 收拾一张脏表：空格、合并单元格、日期
2. 数据透视表：一分钟看出哪天最忙
3. 透视表进阶：同比、占比、分组
4. VLOOKUP 和它为什么总是报错
5. 条件格式：让问题自己跳出来
6. 图表：三种够用，其余都是装饰
7. 函数嵌套：从里往外读
8. 打印：最后一页只有一行，怎么办

每节十六分钟。建议边看边做，暂停键比快进键重要。跟着做完一遍，比看三遍有用。

最后说一句：不用背快捷键。你每天都用的那几个，用着用着就会了；背下来却用不上的那些，下个月还是会忘。`

  const season = `用了两年，走了十一个国家，拍回来四百多个小时的素材，最后剪成二十四集。

前八集是沙漠。沙漠最难拍的不是热，是没有参照物：你以为它就在眼前，其实还有二十公里。我们在第三集里放了一段没有剪辑的长镜头，四分钟，只有风声，建议戴耳机看。

中间八集是山。海拔四千米以上机器经常罢工，有两集的画面颜色和别的不一样，就是因为只剩一台备用机。

最后八集是星空。这部分全部是延时摄影，一集背后是十几个晚上。第二十三集里的银河是在一个连手机信号都没有的地方等到的，等了六天。

配乐是朋友写的，没有用任何版权音乐。

不用按顺序看，每一集都能单独看懂。如果只有时间看一集，看第十七集。九张图是我自己最喜欢的九个画面，按集数的顺序排的。`

  const long = n => Array.from({ length: n }, (_, i) => i)
  const numbered = (name, n, unit = '集') => long(n).map(i => `${name} 第${i + 1}${unit}`)

  // hours: how long ago it was sent in. titles: the videos of the folder. covers: how many of them have one, from the first.
  const fresh = [
    { kol: 'show', hours: 9.2, folder: '长安十二时辰 逐集拆解', titles: numbered('长安十二时辰 拆解', 14), covers: 14,
      text: '一集拆一个时辰：地图、官职、暗号，还有剧里没说清楚的那几笔账。\n先看这几张灯笼和楼阁，拆解里会讲它们各自出现在哪一场。', images: 'lantern0 temple18 lantern18 shrine13 temple1 temple9' },
    { kol: 'film', hours: 8.8, folder: '科幻短片放映室 第二辑', titles: ['钢铁之泪 解说', '特效是怎么做的', '四十个志愿者', '桥上那场戏', '机器手的八个版本', '声音从哪里来', '被剪掉的三分钟', '观众问答'], covers: 5,
      text: '第二辑从《钢铁之泪》开始。全片十二分钟，八段解说讲它是怎么做出来的。', clip: 'steel' },
    { kol: 'excel', hours: 8.1, folder: 'Excel 实战技巧（重录版）', titles: ['收拾一张脏表', '数据透视表', '透视表进阶', 'VLOOKUP', '条件格式', '图表', '函数嵌套', '打印'], covers: 0, text: essay },
    { kol: 'fit', hours: 7.3, folder: '14 天练出马甲线', titles: numbered('马甲线', 14, '天'), covers: 6,
      text: '十四天，每天十分钟，一块垫子就够。\n想要完整版计划表和一对一指导的，加我 V：ajie_fit88，备注“网盘”，前五十名免费。', images: 'yoga15 yoga16 gym12' },
    { kol: 'long', hours: 6.9, folder: '沙漠、高山、星空（全 24 集）', titles: long(24).map(i => `${['沙漠', '高山', '星空'][Math.floor(i / 8)]} 第${i + 1}集`), covers: 24,
      text: season, images: 'desert5 desert16 desert14 mountain5 snow4 skyline15 milky8 milky7 sunrise15' },
    { kol: 'sea', hours: 5.4, folder: '鲸：一生', titles: ['鲸：一生（上）', '鲸：一生（下）'], covers: 2, text: '一头鲸的一生，剪成了五十八分钟。先看一眼它的邻居。', images: 'turtle7' },
    { kol: 'travel', hours: 4.9, folder: '坐船去看冰', titles: numbered('坐船去看冰', 9), covers: 9, text: '九天，最后一天才看到冰。\n前八天的海也值得看。', clip: 'road' },
    { kol: 'cook', hours: 4.6, folder: '早点铺子开张了', titles: ['和面', '小笼包', '烧卖', '虾饺', '锅贴', '豆浆', '油条', '粢饭团'], covers: 8,
      text: '八样早点，配方精确到克。\n凌晨四点起来拍的，看完记得吃早饭。', images: 'dimsum10 dimsum7 dimsum13 noodle9' },
    { kol: 'cat', hours: 4.1, folder: '捡到猫的第一周', titles: ['第一天：别急着抱', '第二天：去医院', '第三天：隔离', '第五天：第一次吃饭', '第七天：出来看看'], covers: 5, text: '写给刚捡到猫、手忙脚乱的人。', images: 'cat12 cat18' },
    { kol: 'film', hours: 3.8, folder: '剧院后台', titles: numbered('剧院后台', 6), covers: 6, text: '', images: 'theatre3 theatre12 cine11 cine12 piano19 liner10 piano1 liner0' },
    { kol: 'photo', hours: 3.1, folder: '一卷胶片拍一座城', titles: numbered('一座城', 7, '卷'), covers: 3, text: '三十六张，一天拍完，一张不删。\n拍坏的那几张也放进去了，因为多数人只看得到别人拍好的。', images: 'skyline7 train14 train7 camera1 camera8 camera15 skyline15' },
    { kol: 'show', hours: 2.6, folder: '周末三部老剧', titles: ['第一部', '第二部', '第三部'], covers: 0, text: '这周末看这三部，都不长。\n想看哪部的完整整理，留言告诉我。' },
    { kol: 'fit', hours: 2.2, folder: '办公室拉伸 5 分钟', titles: numbered('办公室拉伸', 5, '节'), covers: 5, text: '不用换衣服，椅子上就能做。', clip: 'gym' },
    { kol: 'anime', hours: 1.7, folder: '短片里的龙', titles: ['龙的骨架', '翅膀怎么动', '火和烟'], covers: 3, text: '《Sintel》里的那条龙，一共画了三遍。', images: 'shrine0 sakura4 snow10' },
    { kol: 'travel', hours: 1.2, folder: '一个人的无人公路', titles: numbered('无人公路', 16), covers: 16, text: '两千公里，没有一个红绿灯。', images: 'back13 desert17' },
    { kol: 'vinyl', hours: 0.8, folder: '钢琴独奏二十张', titles: numbered('钢琴独奏', 20, '期'), covers: 12, text: '夜里听，音量开小一点。', images: 'piano11 vinyl10 vinyl15 vinyl18 vinyl6' },
    { kol: 'cat', hours: 0.4, folder: '六只猫的饭钱', titles: ['一个月花多少'], covers: 1, text: '有人问养六只猫一个月要多少钱。我记了一整年的账，全在这一集里。', images: 'cat10' },
  ]

  // Changes of posts that are online, by the name of the folder.
  const changed = [
    { folder: '馆长的猫 第一年', hours: 8.5, text: '橘子今天满四岁。\n捡回来的时候只有一个手掌大，现在八公斤，医生说不能再胖了。', images: 'cat2 cat9 cat14 cat16' },
    { folder: '日本铁道慢行', hours: 7.8, titles: ['日本铁道慢行 番外一：末班车', '日本铁道慢行 番外二：便当', '日本铁道慢行 番外三：车站的猫'] },
    { folder: '一百张必听的唱片', hours: 6.2, text: '下雨天，适合听这一张。' },
    { folder: '胶片入门 10 课', hours: 3.4, text: '第一台胶片机怎么选？看这一条就够了。\n预算三百、一千、三千，各推荐一台。\n有人问闪光灯，加了两课。', titles: ['加课一：闪光灯', '加课二：过期胶卷'] },
    { folder: '30 天在家练肩背', hours: 1.4, titles: ['第 31 天：练完之后'] },
  ]

  // Judged before, changed and back: turned down for this reason, or (saves) taken down later. added: how many of the videos
  // are new since then.
  const back = [
    { kol: 'cook', hours: 6.6, folder: '十分钟快手菜', titles: ['番茄炒蛋', '青椒肉丝', '蒜蓉西兰花', '葱油拌面', '麻婆豆腐', '可乐鸡翅'], covers: 6, images: 'noodle13 barbecue7',
      reason: '内容和标题不符', before: '十分钟快手菜，一共十二道，全是家里有的调料。', text: '十分钟快手菜，先放六道，全是家里有的调料。\n剩下六道拍好了再加。', added: 1 },
    { kol: 'anime', hours: 5.8, folder: '新番第一集合集', titles: numbered('新番导视', 8), covers: 8, clip: 'sintel', saves: 126, reason: '内容和标题不符',
      before: '本季新番看什么？十二部，每部三分钟讲清楚。', text: '本季新番看什么？八部，每部三分钟讲清楚。' },
  ]

  // For the button of the demo that sends in another one.
  const more = [
    { kol: 'sea', folder: '珊瑚的颜色', titles: numbered('珊瑚的颜色', 4), covers: 4, text: '珊瑚本身没有颜色。\n颜色是住在里面的客人带来的。', images: 'reef13 reef10 jelly13' },
    { kol: 'show', folder: '老剧里的吃喝', titles: numbered('老剧里的吃喝', 10), covers: 10, text: '剧里吃的都是真的吗？一集讲一道。', images: 'lantern18 noodle4' },
    { kol: 'travel', folder: '雪山脚下住一个月', titles: numbered('雪山脚下', 12), covers: 8, text: '不赶路的旅行。每天只做一件事：看山。', images: 'snow9 mountain7 back19 snow4 mountain5' },
    { kol: 'photo', folder: '拍陌生人的三个办法', titles: ['先笑', '先问', '先拍'], covers: 0, text: '街拍最难的不是技术，是开口。' },
  ]
  return { fresh, changed, back, more }
})()
