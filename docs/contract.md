# 牛牛网盘 数据模型与接口契约 v1.9

Dec 24, 2026 · @Niubility

## 状态与待确认项

**契约 v1.9（在 v1 重写版基础上的九次修订，见“版本记录”）。** 这一版经过 Fable 两轮审查后整体重写，全文只有一个版本的事实，没有“后文优先”这类规则。唯一没定稿的是“HLS 参数”一节里的 CDN 签名，要等实测 T9 确认。它只影响 CDN 签名这一个函数，T9 必须在 M3 播放模块做集成验收之前完成。

契约里没写的接口、字段和行为，一律视为不存在。任何改动都必须先提契约变更，版本号依次升为 v1.10、v1.11。

### 版本记录

| 版本 | 改动 | 原因 |
| --- | --- | --- |
| v1.9 | 【发现】页接入，【网盘】加置顶和更新提示：<br>1. 重复保存照常处理：文件夹移到“最近保存”的第一位，不提示“已保存”。`POST /saves` 改为返回 204，去掉 `already_saved`；`user_saves.created_at` 改名 `saved_at`；验收标准第 7、24 条改写<br>2. 新接口 `GET /folders/{id}`：保存之前看文件夹里有什么。【获得资源】不再直接保存，而是打开外壳的浮窗，用户在浮窗里点【立即保存】才保存<br>3. 关注：`GET /feed?following=1` 和新接口 `GET /follows`；`discover_token` 因此多了“读自己的关注”<br>4. `Post` 加 `media_sizes` 和 `video_poster_url`；`posts` 加 `media_sizes`；视频帖多存一张封面图。图片帖“传齐”改为数 `media_sizes`，不再列举 COS<br>5. 置顶文件夹：`PUT` / `DELETE /saves/{id}/pin`；`user_saves` 加 `pinned`<br>6. 更新提示：`SavedFolder` 加 `has_update`、`seen_at`，`Video` 加 `ready_at`；`user_saves` 加 `seen_at`，`videos` 加 `ready_at`<br>7. postMessage 加三条：`cover`、`resume`、`home`<br>8. 新目录 `web/discover`，新增“发现网页”一节<br>9. “已知让步”改 1 条、加 5 条；验收标准加 10 条（48–57），规则测试加 8 条、改 1 条<br>上线顺序：先停转码机，再上线 API（启动时迁移数据库），最后启动新的转码机 | 1. 你的决定（12-22）。没有提示之后，`already_saved` 再没有人用，不留。列名改掉，是因为它不再是“创建时间”<br>2. 你的要求：浮窗要显示“xxx 给你分享了 n 个视频”和视频列表。浮窗放在外壳里：发现页所在的域名碰不到登录凭证，被攻破也不能替用户保存<br>3. 你的要求：【关注】只看已关注的 KOL，顶部横排显示已关注的 KOL。不按每条帖子返回“是否已关注”：同一个 KOL 的按钮在很多条帖子上，要一起变<br>4. 图片要“高度固定、保持原始比例”，在图片下载之前就得知道比例，否则列表会一边加载一边跳。视频在轮到它播放之前不下载，要有一张图占位。尺寸只有转码机知道，和“这一张处理完了”在同一个事务里写进数据库，所以它同时就是传齐的依据：再去数 COS，就有了两个可能不一致的事实，而且线上帖子的行锁要等一次网络请求<br>5. 你的要求（12-23）<br>6. 你的要求（12-23、12-24）：文件夹有新视频时提示“有更新”，点进去后消失；新视频的标题前也有红点。两个时间都由服务器记<br>7. 发现页在 iframe 里，盖不住也看不到外壳：打开大图时要请外壳收起底部的 tab；外壳的浮窗关掉后要告诉它视频可以接着播，或者用户已经去了网盘<br>8. 发现页和它的约定要有唯一出处<br>9. 见各条<br>上线顺序：旧的转码机在迁移之后写的行，视频没有可播放时间，接口会返回 500；帖子没有尺寸，页面画不出来 |
| v1.8 | 1. 帖子编辑：新接口 `PUT /kol/posts/{id}`，可改正文和媒体，文件夹不能改；“已发布”“已隐藏”的帖子可以编辑，重新发布后一律是“已发布”，`published_at` 变为重新发布的时间<br>2. 媒体不变的编辑原地更新；媒体有变的编辑新建一条帖子记录（编辑行），传齐、处理完后在一个事务里替换旧帖子，帖子 id 随之改变。`posts` 加 `edit_of`，`folder_id` 允许为 NULL；`KolPost` 加 `edit_status`<br>3. 置顶：一个 KOL 可以置顶多条帖子，不限条数。`posts` 加 `pinned_at`，KOL 主页用的索引改为 `(kol_id, status, pinned_at, published_at, id)`；新接口 `PUT /kol/posts/{id}/pinned`；`Post` 加 `pinned`；`GET /feed?kol_id=` 先排置顶帖（后置顶的在上），再排其余帖子，游标多一项 `pinned_at`<br>4. 转码机的数据库账号加 posts 表的 DELETE；并发规则加第 4 条（加锁顺序）；README 的授权语句同步修改，上线这一版之前先执行；API 服务在编辑时复制保留的图片（`media.Bucket` 加 `Copy`）<br>5. 删除帖子改为一个事务：同时删它的编辑行<br>6. `GET /kol/posts` 改为按发布时间排序<br>7. “已知让步”加 5 条；验收标准加 6 条（42–47），规则测试加 10 条 | 1. 你的决定：KOL 主要在文件夹有新内容时编辑帖子，想让它重新出现在最前面<br>2. 公开文件的地址由帖子 id 推导，并且有 CDN 缓存：同名覆盖会让读者长时间看到旧图。新记录有新目录，不覆盖任何文件；新版本上传和处理期间旧帖子原样可见、可保存。编辑行走的就是新帖子的上传、处理、过期、清理流程，转码机只多一步“替换”<br>3. 你的决定（12-24）：可以置顶多条。置顶记在帖子自己这一行上：排序用的三项都在一个索引里，置顶帖和普通帖是同一个顺序，一条查询、一个游标翻到底，不需要“第一页多一条”这类特例；删除帖子时置顶随这一行消失，不用再改别的表；替换时把旧行的 `pinned_at` 抄到新行，帖子换了 id 仍在原位<br>4. 替换必须和“新版本发布”在同一个事务里删掉旧记录，而最后一个文件是转码机存的。转码机本来就能改任何帖子的状态、删任何公开文件，DELETE 不增加它能造成的破坏。保留的图片要出现在新目录里，只能复制<br>5. 编辑行依附于帖子，不能留下无主的记录<br>6. 原来按 id 排。换了媒体的帖子会换 id 而排到最前，只改正文的不换 id 而留在原位：同一个“重新发布”，两种结果。改为按发布时间排，两种编辑都排到最前<br>7. 见各条 |
| v1.7 | 只有文字，后端不变：<br>1. 外壳网页（代码在 `web/shell/`）写进入口表和目录结构；新增“外壳网页”一节：本地存储、启动、列表、播放、安全、兼容下限<br>2. 验收标准映射加 12 条（28–37、40、41），第 2 条写明测试在哪里<br>3. 网页的行为用 Playwright 端到端测试，测试名 `AC编号_行为` 或 `Rule_名称`<br>4. 【文件】tab 改名【网盘】 | 1. 外壳开始写代码，它和服务器之间的约定要有唯一出处<br>2. 你在 12-22 验收 demo 后签字<br>3. 这些标准是纯前端行为，后端测试覆盖不到。之后发现、我的、会员都要改外壳，没有测试就没人知道网盘被改坏。代价是多一个开发依赖和一条 CI 任务<br>4. 你的决定（12-21） |
| v1.6 | 1. 取消试看：非会员调 `/play` 返回新错误码 `403 MEMBER_REQUIRED`，服务器不再给非会员签发任何播放链接。会员判定排在“视频存在并可播放”“用户已保存”之后<br>2. 去掉 `mode`：`/play` 的响应只剩 `{url, expires_at}`；m3u8 地址和 `m3u8` 签名不再带 `mode`；m3u8 一律列出全部分片<br>3. “已知让步”删掉两条：非会员也能拿到视频密钥；不足 10 秒的视频非会员能看到全片<br>4. 验收标准映射第 13、14、18 条的实现位置随之改写；网盘页的契约顺延为 v1.7 | 1. 你的决定（12-22）：非会员点击视频，直接弹窗引导购买会员，不给试看。单独设一个错误码，是因为前端只按 `code` 判断，要分清“弹购买窗”和“视频已被作者删除”。排在后面，是为了让非会员点一个已被删除的视频时看到的是“已被作者删除”，而不是被引导去为一个不存在的视频买会员；也让非会员探测不到自己没保存的视频是否存在<br>2. 只剩一种播放，`mode` 只有一个取值，不留（“简洁”第 1 条）。`m3u8` 和 `key` 两种签名的字段从此相同，但子密钥不同，仍然不能互换<br>3. 这两条说的情况不再存在：非会员拿不到 m3u8，也就拿不到密钥地址<br>4. 同上；v1.6 这个版本号被这次变更用掉了 |
| v1.5 | 1. 视频封面：KOL 可以给文件夹里的视频上传封面（可以不传，只能替换、不能移除）。`videos` 加 `cover_key`；新接口 `POST /kol/videos/{id}/cover-upload`；上传凭证加种类 `cover`；封面统一转成 960×540 的 webp（按 16:9 居中裁切，放大后超过 5000 万像素的细长图不收），存公开桶 `covers/{video_id}/{cover_key}.webp`；`Video` 加 `cover_url`，没有封面时为 `null`<br>2. 视频顺序：`videos` 加 `position`；新接口 `PUT /kol/folders/{id}/video-order` 一次提交整个文件夹的顺序；用户端和 KOL 后台的视频列表都按顺序排列，游标随之改变；新建的视频排在最后<br>3. `SavedFolder` 加 `video_count`：文件夹里可播放的视频数<br>4. 调整顺序的请求体上限 32KB，和发帖一样<br>5. 每日清理加一条：不是视频当前封面的封面文件<br>6. 规则测试加 2 条，验收标准加 2 条（38、39） | 1. 你的决定（12-21）：封面由 KOL 上传，没有封面时网盘显示占位卡片，不做自动截取。自动截取会把每个付费视频的一帧明文放进公开桶，和方案 B 冲突。网盘的卡片是 16:9，服务端裁好，KOL 在后台看到的就是用户看到的；竖图原样缩放的话，裁成 16:9 后只剩 540 像素宽，在手机上发糊<br>2. 你的决定（12-21）：KOL 按顺序整理资源，拖动调整，顺序存在服务器。之前文件夹内按 id 排，传错顺序只能删掉重传<br>3. 网盘文件夹行的“N 个视频”。实时 COUNT，不建计数字段（数据规则 1）<br>4. 每个视频 id 约 10 字节，4KB 只够 300 多个视频<br>5. 换封面、删视频时删除失败的文件需要兜底<br>6. 第 1、2 条的回归测试 |
| v1.4 | 1. “已知让步”加一条：转码沙箱账号可以联网<br>2. 转码队列只在对文件本身有结论时标记失败；对象存储、数据库故障和转码机自己的文件读写出错，让任务留在队列里重试，不计重跑次数；工具崩溃计入重跑次数<br>3. 上传完成后的处理遇到同类故障时，保留已收到的文件，由转码机重试<br>4. 并发规则 1 收窄：影响 0 行时，只有记录已删除或已失败才删对象<br>5. 规则测试加 5 条 | 1. 你的决定（12-21）：alpha 的 KOL 都由你亲手开号<br>2. 原实现把一次 COS 超时当成文件坏了：标记失败并删掉原片，KOL 要重传最多 4GB。崩溃仍要计次，否则一个能让 ffmpeg 崩溃的文件会被无限重跑<br>3. 原实现在最后一步数据库抖动时，会删掉已经完整收到的文件，KOL 只能从头重传<br>4. 原规则在“状态已变”时也删。转码队列重跑一个已完成的任务时，就删光了可播放视频的全部分片（审查 B1）<br>5. 第 2–4 条的回归测试 |
| v1.3 | 1. KOL 后台搬到独立子域名 kol.域名2：网页（代码在 `web/kol/`，hash 路由）和 `/api/v1/kol/` 接口都在这个域名上，域名2 不再有 KOL 接口；转码机的 CORS 改为只允许 `https://kol.域名2`<br>2. tus 规则补一条：后台把文件夹视频的 tus 上传地址记在浏览器里，可以跨页面关闭续传<br>3. 分页 `limit` 的上限从 50 提到 100，默认值 20 不变<br>4. tus 返回的上传地址固定为 `https://upload.域名2/files/…` | 1. 浏览器的本地存储按域名隔离。后台和用户端外壳分开后，任何一边出现 XSS 都读不到另一边的凭证（你的决定）。接口和网页同域，所以不需要 CORS<br>2. 4GB 的视频上传可能持续数小时，关页面或断网后从头再传代价太大<br>3. KOL 后台的列表每页 100 条（你的决定）<br>4. Nginx 终止 TLS 后，转码机按收到的请求会拼出 `http://` 地址，`https` 页面无法跟随 |
| v1.2 | M2–M5 实现中发现、经你确认的偏差，原地写入各节：<br>1. 新增环境变量（见“配置”）<br>2. `admin user extend` 用程序时钟，不用 `UTC_TIMESTAMP()`<br>3. 播放链接、密钥链接、CDN 分片签名统一用 `/play` 签发时算出的失效时间，拉 m3u8 时不续期<br>4. 补全错误码：HLS 签名里的 uid 不存在返回 `SIGNATURE_INVALID`；“可播放”的视频缺分片列表或密钥返回 `INTERNAL`；tus 入口的完整错误码<br>5. tus：续传和查询重新校验创建时存下的凭证；同一目标的新上传替换未完成的旧上传；不支持创建时带数据；视频凭证的 `max_bytes` 等于声明的 `size_bytes`<br>6. `kols.account` 改为区分大小写的精确匹配<br>7. 图片处理：头像最长边 512，帖子图片最长边 2048，并去掉元数据；视频帖同样去掉元数据<br>8. 图片帖的发布改为条件更新，并说明迟到重传的处理<br>9. 孤儿清理覆盖帖子媒体；单次超过 1000 个对象就整体中止；活帖子目录名不符时只告警<br>10. `discover_token` 放在 `Authorization: Bearer` 里，无效令牌计入 401 限流<br>11. 请求体上限：4KB，发帖接口 32KB<br>12. KOL 密码至少 12 个字符<br>13. ffmpeg 必须加 `periodic_rekey`，IV 才等于分片序号<br>14. 两条已接受的让步：清理超上限即中止；转码沙箱共用一个系统用户<br>15. 开发规范的两处例外：对象存储接口、转码包的文件划分 | 1. 契约原先没写部署配置<br>2. 与 `/me` 判定会员用同一个时钟，测试可控；仍是一条 UPDATE<br>3. 6 小时宽限从签发算起，不能被反复拉 m3u8 无限延长<br>4. 原文没覆盖这些情况<br>5. 防止过期凭证续传，也防止一个凭证在磁盘上堆出多个残片<br>6. 默认排序规则不分大小写和重音，同一账号的不同写法能共用登录，限流也会泄露账号是否存在<br>7. 原图直接进 feed 太大；EXIF 里可能有拍摄地点<br>8. 契约要求所有状态写入都是条件更新；隐藏的帖子必须能恢复原样<br>9. 防止一个 bug 或配错密钥删光内容<br>10. 和其他凭证同一种传法；防止暴力猜测<br>11. 2000 字正文转义后可达 24KB<br>12. KOL 后台对公网开放<br>13. 不加时 ffmpeg 给所有分片用 IV=0，播放端按序号推导 IV 会解密失败<br>14. 见“已知让步”<br>15. COS 在测试里连不上，必须有替身；转码包的职责比其他模块多 |
| v1.1 | 1. Go 1.23 → 1.27<br>2. 用户鉴权中间件从 httpx 移到 user<br>3. 迁移文件按 golang-migrate 命名，只写 up<br>4. API 服务启动时自动执行迁移<br>5. `AppError` 增加 `Field` | 1. Go 1.23 已于 2025-08 停止维护，不再有安全补丁<br>2. 鉴权要查 users 表，放在 user 里 httpx 才能不碰数据库<br>3. `0001_init.sql` 不符合 golang-migrate 的文件名格式，无法执行<br>4. API 只有一个实例，省掉一个部署步骤；代价是 API 的数据库账号要有建表权限，迁移用单独的连接（开 multiStatements），业务连接不开<br>5. 契约要求 `error.field`，原定义里没有地方放它 |

### 决策记录（D1–D8，全部已定）

| # | 问题 | 推荐 | 为什么 |
| --- | --- | --- | --- |
| D1 | 删除文件夹时，它挂载的帖子怎么办 | 禁止删除 | 已定：有帖子时禁止删除文件夹，返回 FOLDER\_HAS\_POST，KOL 要先删帖子（D8）。这样不会因为删文件夹而误删帖子 |
| D2 | 帖子能不能只有文字（0 张图、0 个视频） | 允许 | 已定。“最多 9 张”本身包含 0，允许它不增加任何逻辑，禁止它反而要多写一条校验 |
| D3 | 单个文件的大小上限 | 已定：文件夹视频 4GB（分片上传，支持断点续传），帖子图片 20MB，KOL 头像 2MB | 验收标准只限制了帖子视频（50MB）。其他文件没有上限，会直接变成存储和转码成本的漏洞 |
| D4 | 管理员操作（创建 KOL、改会员到期时间、封禁）用什么做 | 已定：alpha 阶段用服务器命令行；运营后台（T8）上线后，这些操作迁移过去 | 命令行没有对外暴露的接口，就没有被攻击的面，也省掉一整套管理后台 |
| D5 | KOL 后台的登录 | 同一时间只有一个有效登录，新登录会踢掉旧的 | 已定。只需要在 KOL 表里加一个字段，不用建会话表 |
| D6 | KOL 能否修改视频标题 | 可以 | 已定。上传时标题默认是文件名，比如 IMG\_2033.mp4，不能改的话展示给用户很难看。代价是一个接口 |
| D7 | 技术栈 | 已定：Go + MySQL 8 + 自建 ffmpeg 转码（方案 B）+ 腾讯 COS/CDN | 见“开发规范”。全部代码由 Claude 实现 |
| D8 | KOL 能否删除帖子 | 可以，任何状态都能删 | 已定。帖子转码失败后，如果不能删除，它会一直占着这个文件夹，KOL 只能连文件夹带视频一起删掉。删除帖子对已保存用户的效果和隐藏一样 |

### 审查后追加的决策

| # | 决策 | 状态 |
| --- | --- | --- |
| A | 发现页 iframe 只拿 `discover_token`，它只能关注、取关和读自己的关注；不拿恢复码或登录凭证 | 已定 |
| B | 封禁立即生效：所有接口包括 m3u8 和密钥接口都检查封禁 | 已定 |
| C | 恢复码与登录凭证分离，一次只允许一台设备在线 | 已定 |
| D | `/me` 返回 `id`，页面在 T7 上线前不显示 | 已定 |
| E | 删除 `users.last_active_at` 和帖子状态 4 | 已定 |
| N4 | 登录状态绑进播放签名：被踢下线的设备不能再开始新的播放 | 已定 |
| N6 | 增加管理员命令 `admin user reset-recovery` | 已定 |

## 架构与视频链路

### 域名与入口

| 入口 | 域名 | 路径 | 调用方 | 鉴权 |
| --- | --- | --- | --- | --- |
| 网盘 | 域名2（阿里云） | `/api/v1/` | 外壳 H5 | 登录凭证 |
| 外壳网页 | 域名2 | `/`（Nginx 静态文件） | 浏览器、iOS Web Clip、Android 壳 | 无 |
| HLS | 域名2 | `/api/v1/hls/` | 任何播放器 | URL 签名 |
| KOL 后台 | kol.域名2（阿里云，和域名2 同一台服务器） | `/api/v1/kol/` | KOL 后台网页 | KOL 凭证 |
| KOL 后台网页 | kol.域名2 | `/`（Nginx 静态文件） | 浏览器 | 无 |
| 发现 | 域名1（阿里云） | `/api/v1/` | iframe 里的发现页 | 公开，或 `discover_token` |
| 发现网页 | 域名1 | `/`（Nginx 静态文件） | 外壳里的 iframe | 无 |
| 上传 | upload.域名2（转码机） | `/files/`（tus 协议） | KOL 后台网页 | 上传凭证 |
| 付费视频分片 | 域名3（腾讯 CDN，私有桶） | `videos/` | 播放器 | CDN A 型签名 |
| 公开媒体 | static.域名1（腾讯 CDN，公开桶） | `posts/`、`kols/`、`covers/` | 发现页、外壳、KOL 后台 | 无 |

- 域名1、域名2 和 kol.域名2 由同一台服务器上的同一个 Go 程序提供（API 服务，只部署一个实例）。转码机是同一份代码的另一个启动入口，直连同一个数据库，两者之间没有内部接口。
- **每个域名都有显式的路由白名单，不在名单里的路径一律返回 404。** 例如在域名1 上访问 `/saves`、`/me`、`/play` 必须得到 404；在域名2 上访问 `/api/v1/kol/…`、在 kol.域名2 上访问 `/api/v1/me` 也必须得到 404。

### 付费视频链路（方案 B）

1. KOL 的浏览器用 tus 协议把原片断点续传到转码机。
2. 转码机用 ffmpeg 转成 HLS，并用这个视频独有的随机密钥做 AES-128 加密。
3. 转码机把密文分片上传到腾讯 COS 私有桶，把密钥（用主密钥加密后）和分片列表写进数据库，然后删除本地的原片和明文。
4. 用户点击播放时调 `/play`。服务器确认用户保存了这个视频、并且是会员后，返回一个由域名2 动态生成的 m3u8 地址。非会员得不到播放地址。
5. m3u8 里每个分片都是域名3 上带 CDN 签名的地址，密钥地址指向域名2，同样带签名。

云厂商只接触密文和公开内容。**内容审核必须由我们在加密前自己完成（风险 R5）。**

具体的 HLS 参数和 CDN 签名规则由实测 T9 确定，见文末“HLS 参数”一节。T9 必须在 M3 播放模块做集成验收之前完成。

## 全局约定

### 四种凭证

| 凭证 | 格式 | 数据库存什么 | 用途 |
| --- | --- | --- | --- |
| 恢复码 | 10 字节随机数，编成 16 位 Crockford Base32，展示时每 4 位一组，例如 `7K3Q-M9XD-2HTW-B4NP` | `users.recovery_hash = SHA-256(规范化后的恢复码)` | 只用于 `POST /sessions` 登录。永久不变，只有管理员能重置 |
| 登录凭证 | 32 字节随机数，base64url 编码 | `users.session_hash = SHA-256(凭证)` | 网盘接口的 `Authorization: Bearer`。每次登录都会覆盖，所以同一时刻只有一台设备在线 |
| discover\_token | `uid.签名`，签名用途为 `discover`，见“签名” | 不存 | 只用于发现域名上的关注、取关和读自己的关注（`GET /follows`、`GET /feed?following=1`），放在 `Authorization: Bearer` 里 |
| KOL 凭证 | 32 字节随机数，base64url 编码 | `kols.token_hash` | KOL 后台。重新登录或重置密码后失效，没有过期时间 |

- 恢复码的规范化：转成大写，去掉空格和 `-`，把 I、L 当成 1，把 O 当成 0。
- 为什么用 SHA-256 而不用 bcrypt：恢复码和凭证都是高熵随机数，不可能被暴力猜中；用 bcrypt 就没法按哈希值建索引查用户。
- 所有随机数一律用 `crypto/rand` 生成。所有签名和哈希的比较一律用常数时间比较。

### 请求处理顺序（中间件）

1. 按域名做路由白名单，不在名单里的返回 404。
2. **Origin 校验**，用于域名2 上 `/api/v1/hls/` 以外的路径和 kol.域名2 上的全部路径：带了 Origin 请求头且它不是所在域名自己（`https://域名2` 或 `https://kol.域名2`）时，返回 `403 FORBIDDEN_ORIGIN`（第 26 条）。网盘接口和 KOL 接口都不返回 CORS 头。
3. 鉴权：凭证查不到返回 `401 UNAUTHENTICATED`。
4. 封禁检查：返回 `403 USER_BANNED`（第 5 条），所以封禁优先于会员。
5. 进入业务逻辑。

- `/api/v1/hls/` 不做 Origin 校验，返回 `Access-Control-Allow-Origin: *`，只靠 URL 签名鉴权，这样第三方网页播放器也能播放（第 13 条）。
- 发现域名和 iframe 同源，所以不需要 CORS。
- CDN 域名3 的 CORS 允许所有来源，因为分片是密文。
- Android 壳必须直接加载 `https://域名2`，不能加载本地文件，否则 Origin 会是 null。

### 限流

在 API 服务的内存里计数。客户端 IP 一律取 Nginx 设置的 `X-Real-IP`，不信任客户端传来的 `X-Forwarded-For`。国内大量用户共享运营商出口 IP，所以上限放得宽。

| 计数对象 | 上限 | 超出后 |
| --- | --- | --- |
| 每个 IP 产生的 401（包括 `POST /sessions` 失败、无效的 KOL 凭证和 `discover_token`） | 30 次/分钟 | 这个窗口内，该 IP 的 `POST /sessions` 和所有带无效凭证的请求都返回 `429 RATE_LIMITED`；带有效凭证的请求不受影响 |
| 每个 IP 创建用户 | 200 次/分钟 | `POST /users` 返回 429 |
| 每个“KOL 账号 + IP”的登录失败 | 5 次/10 分钟 | 该组合的登录返回 429。账号不存在时也做一次 bcrypt 运算，使响应时间一致 |

### 时间和 ID

- 只信任服务器时间。数据库连接串带 `loc=UTC`，会话时区为 `+00:00`。接口返回 ISO 8601 的 UTC 时间，例如 `2026-12-20T15:00:00Z`。“N 天”按 N × 24 小时计算。
- 所有 ID 都是 BIGINT 自增，接口里按字符串返回，因为 JavaScript 处理超过 2^53 的整数会丢失精度。

### 响应和错误

成功时返回 HTTP 2xx，响应体直接就是数据。失败时返回 `{"error": {"code": "...", "message": "..."}}`，前端只按 `code` 判断。可为空的字段返回 `null`，不省略，例如没有头像时 `avatar_url` 为 `null`。

请求体是 JSON，上限 4KB；`POST /kol/posts`、`PUT /kol/posts/{id}` 和 `PUT /kol/folders/{id}/video-order` 例外，上限 32KB：2000 字的正文经 JSON 转义后最多约 24KB；视频顺序每个 id 约 10 字节，32KB 够约 2500 个视频。超过上限按 `INVALID_ARGUMENT`（`field` 为 `body`）处理。

| code | HTTP | 含义 |
| --- | --- | --- |
| `INVALID_ARGUMENT` | 400 | 参数不合法，`error.field` 指出是哪个字段 |
| `UNAUTHENTICATED` | 401 | 凭证缺失或无效，或者恢复码错误 |
| `KOL_LOGIN_FAILED` | 401 | KOL 账号或密码错误 |
| `USER_BANNED` | 403 | 账号不可用 |
| `MEMBER_REQUIRED` | 403 | 不是会员，不能播放。只由 `/play` 返回 |
| `FORBIDDEN_ORIGIN` | 403 | 网盘接口或 KOL 接口收到了来自其他来源的请求 |
| `SIGNATURE_INVALID` | 403 | HLS 或上传的签名无效或已过期，签名里的 uid 不存在，或者登录状态已变（被踢下线） |
| `NOT_FOUND` | 404 | 资源不存在，或者你无权访问。两者故意不区分，避免被借机探测 |
| `NOT_SAVABLE` | 409 | 帖子不在“已发布”状态，不能保存 |
| `FOLDER_HAS_POST` | 409 | 文件夹已挂了帖子，不能再发帖，也不能删除 |
| `INVALID_STATE` | 409 | 当前状态不允许这个操作 |
| `MEDIA_INVALID` | 413 / 415 / 422 | 只由转码机的 tus 入口返回：文件超过大小上限（413）、格式不在白名单里（415）、处理失败（422）。tus 入口另外只会返回 `SIGNATURE_INVALID`、`NOT_FOUND`（目标不存在，或这次上传已被同一目标的新上传替换）、`INVALID_STATE`（目标不在“上传中”）、`INVALID_ARGUMENT`（没声明长度，或创建时带了数据）和 `INTERNAL` |
| `RATE_LIMITED` | 429 | 请求太频繁 |
| `INTERNAL` | 500 | 服务端错误，详细原因只写进日志。包括状态为“可播放”但缺少分片列表或密钥的视频 |

### 分页

除 `GET /follows` 外，所有列表接口用同一种游标分页：`?cursor=<上一页的 next_cursor>&limit=20`。`limit` 不传时为 20，超过 100 按 100 处理，小于 1 或者不是数字时返回 `INVALID_ARGUMENT`。响应为 `{"items": [...], "next_cursor": "..." | null}`。游标是不透明字符串，前端不能解析。不用页码，是因为新帖子不断插到最前面，翻页时会重复或漏掉。

`GET /follows` 一次返回全部：每条帖子上的关注按钮都要知道答案，前端必须拿到完整的名单；KOL 由管理员手工创建，一个人能关注的人数以全站 KOL 数为上限。

| 列表 | 排序 | 游标内容 |
| --- | --- | --- |
| `GET /feed` | 不带 `kol_id`（包括 `following=1`）：published\_at 倒序，id 倒序。带 `kol_id`：pinned\_at 倒序，published\_at 倒序，id 倒序，所以置顶帖排在最前，见 M5 | 不带 `kol_id`：(published\_at, id)；带 `kol_id`：(pinned\_at, published\_at, id) |
| `GET /saves` | 最近一次保存的时间倒序，folder\_id 倒序。置顶不影响这里的顺序 | (saved\_at, folder\_id) |
| `GET /saves/{id}/videos`、`GET /kol/folders/{id}/videos` | position 升序，id 升序 | (position, id) |
| `GET /kol/folders` | id 倒序 | id |
| `GET /kol/posts` | COALESCE(published\_at, created\_at) 倒序，id 倒序：没有发布过的帖子按创建时间排。置顶不影响这里的顺序 | (排序用的时间, id) |

### 签名

所有签名使用同一个公式：`base64url(HMAC-SHA256(子密钥, 字段1|字段2|...))`。子密钥由环境变量里的签名主密钥按用途派生：`HKDF-SHA256(签名主密钥, info=用途)`。API 服务持有全部子密钥。**转码机只持有 `upload` 和 `post-dir` 两把**，这样转码机被攻破，也伪造不了播放链接或 `discover_token`。

| 用途 | 字段 | 说明 |
| --- | --- | --- |
| `m3u8` | video\_id, uid, sid, exp | `sid` 是该用户当前 `session_hash` 的前 8 字节（十六进制）。`exp` 是 `/play` 签发时间加 6 小时 |
| `key` | video\_id, uid, sid, exp | 字段和 `m3u8` 相同，子密钥不同，所以两种签名不能互换。`exp` 原样沿用 m3u8 的，拉 m3u8 不会续期；CDN 分片签名也用这个失效时间 |
| `upload` | kind（video / post / avatar / cover）, target\_id, slot, max\_bytes, exp | `slot` 是第几个文件，从 0 开始；视频、头像和封面固定为 0 |
| `discover` | uid | `discover_token = uid + "." + 签名` |
| `post-dir` | post\_id | 唯一的例外：取 HMAC 结果的十六进制形式的前 16 位，用作公开目录名 |

上传凭证 `Upload.token` 的格式为 `base64url(JSON{kind, target_id, slot, max_bytes, exp}) + "." + 签名`。转码机先验签，再从 JSON 里读出这些字段。

### 对象存储路径

所有路径都由 ID 推导，数据库不存路径。

| 内容 | 位置 | 访问方式 |
| --- | --- | --- |
| 上传的原文件 | 转码机本地磁盘，处理完就删 | 不对外 |
| 付费视频分片 | 私有桶 `videos/{id}/{n}.ts`（AES-128 密文） | 域名3，逐个分片签名 |
| 帖子图片 | 公开桶 `posts/{id}-{post-dir}/img/{n}.webp` | static.域名1 |
| 帖子视频 | 公开桶 `posts/{id}-{post-dir}/video.mp4`（faststart） | static.域名1 |
| 帖子视频的封面图 | 公开桶 `posts/{id}-{post-dir}/poster.webp` | static.域名1 |
| KOL 头像 | 公开桶 `kols/{id}/{avatar_key}.webp` | static.域名1 |
| 视频封面 | 公开桶 `covers/{video_id}/{cover_key}.webp` | static.域名1 |

KOL 后台的帖子在媒体处理完之前也返回推导出的地址，前端按 `status` 决定是否展示。

帖子目录名带上签名，外人就无法通过递增 ID 猜到还在处理中或已经隐藏的帖子的文件。

媒体有变的编辑会新建一条帖子记录，新版本的全部文件都在新记录自己的目录 `posts/{新 id}-{post-dir}/` 下，保留的图片由 API 服务复制过去。所以编辑从不覆盖已发布帖子的文件。唯一的同名覆盖仍是同一 slot 的重传和最后一张图赛跑（见“图片帖什么时候算传齐”）。

## 数据模型

一共 7 张表，MySQL 8，字符集 utf8mb4。

### users：普通用户

为什么单独一张表：匿名用户只需要凭证和会员到期时间，不应和 KOL 的账号密码混在一起。

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | PK，自增 | 通过 `/me` 返回，页面在 T7 上线前不显示 |
| recovery\_hash | BINARY(32) | UNIQUE，NOT NULL | 恢复码的 SHA-256 |
| session\_hash | BINARY(32) | UNIQUE，NULL | 当前登录凭证的 SHA-256；NULL 表示没有设备在线 |
| status | TINYINT | NOT NULL，默认 1 | 1 正常，2 封禁 |
| member\_expires\_at | DATETIME | NULL | NULL 或早于当前时间，就是非会员 |
| created\_at | DATETIME | NOT NULL |  |

### kols：KOL 账号与资料

为什么单独一张表：KOL 由管理员手工创建，用账号和密码登录，和用户凭证体系完全隔离（第 16 条）。

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | PK，自增 |  |
| account | VARCHAR(64) | UNIQUE，NOT NULL，排序规则 `utf8mb4_0900_bin` | 登录账号，区分大小写、精确匹配（NO PAD，末尾空格也不同） |
| password\_hash | VARCHAR(100) | NOT NULL | bcrypt，cost 12 |
| token\_hash | BINARY(32) | UNIQUE，NULL | 当前登录的凭证，重新登录时覆盖（D5） |
| name | VARCHAR(32) | NOT NULL |  |
| bio | VARCHAR(500) | NOT NULL，默认 ‘’ |  |
| avatar\_key | VARCHAR(32) | NULL | 头像文件名。每次换头像都换一个新名字，避免 CDN 缓存旧头像 |
| fans\_base | INT UNSIGNED | NOT NULL，默认 0 | 冷启动粉丝数，由管理员设置 |
| created\_at | DATETIME | NOT NULL |  |

### follows：关注关系

为什么需要：展示的粉丝数 = fans\_base + 真实关注数（第 17、27 条）。

| 字段 | 类型 | 约束 |
| --- | --- | --- |
| user\_id | BIGINT UNSIGNED | PK(user\_id, kol\_id) |
| kol\_id | BIGINT UNSIGNED | INDEX(kol\_id) |
| created\_at | DATETIME | NOT NULL |

### folders：KOL 的文件夹

为什么需要：文件夹是“保存”的对象，也是视频的容器。

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | PK，自增 |  |
| kol\_id | BIGINT UNSIGNED | NOT NULL，INDEX |  |
| name | VARCHAR(64) | NOT NULL | 改名后，所有保存了它的用户立即看到新名字（第 6 条） |
| created\_at | DATETIME | NOT NULL |  |

### videos：文件夹里的视频

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | PK，自增 |  |
| folder\_id | BIGINT UNSIGNED | NOT NULL，INDEX(folder\_id, position, id) | 索引里不能放 status：转码机经常改 status，改的时候要动这个索引，会和通过它加锁的删除文件夹以相反的顺序加锁，造成死锁 |
| title | VARCHAR(128) | NOT NULL | 默认是上传时的文件名 |
| status | TINYINT | NOT NULL，INDEX | 1 上传中，2 转码中，3 可播放，4 失败 |
| size\_bytes | BIGINT UNSIGNED | NOT NULL | 原文件大小，上限 4GB |
| duration\_sec | INT UNSIGNED | NULL | 转码完成后写入 |
| enc\_key | VARBINARY(64) | NULL | 格式为：1 字节主密钥版本 + 12 字节 nonce + AES-256-GCM 密文和校验值，AAD 为 video\_id 的十进制字符串。目前只有版本 1，不做轮换 |
| playlist | MEDIUMTEXT | NULL | ffmpeg 输出的分片列表，发放 m3u8 时在它的基础上改写。列表查询一律不读这个字段 |
| position | INT UNSIGNED | NOT NULL，默认 0 | 文件夹内的顺序，由 KOL 调整。新建视频取文件夹内最大值加 1，所以排在最后。v1.5 之前的视频都是 0，按 id 排，等于原来的顺序 |
| cover\_key | VARCHAR(32) | NULL | 封面文件名，NULL 表示没有封面。每次换封面都换一个新名字，避免 CDN 缓存旧封面 |
| ready\_at | DATETIME | NULL | 变为“可播放”的时间，和状态在同一条 UPDATE 里写入。用来判断“用户上次打开文件夹之后有没有新视频”。不能用 created\_at：那是开始上传的时间，转码完成可能在几小时之后。v1.9 之前就可播放的视频，取 created\_at |
| created\_at | DATETIME | NOT NULL |  |

用户端只能看到 `status = 3` 的视频。文件夹内的视频按 position 升序排列，position 相同的按 id 升序。

### posts：帖子

为什么和文件夹分成两张表：文件夹在发帖之前就已存在，帖子有自己的媒体和展示状态。

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | PK，自增 |  |
| kol\_id | BIGINT UNSIGNED | NOT NULL |  |
| folder\_id | BIGINT UNSIGNED | UNIQUE，NULL | 在数据库层面保证一对一。只有编辑行是 NULL |
| text | VARCHAR(2000) | NOT NULL |  |
| media\_type | TINYINT | NOT NULL | 0 纯文字，1 图片，2 视频 |
| media\_count | TINYINT | NOT NULL | 图片 1–9 张，视频 1 个，纯文字 0 |
| status | TINYINT | NOT NULL | 1 上传中，2 处理中，3 失败，5 已发布，6 已隐藏（4 预留给 alpha 2.0 的人工审核） |
| published\_at | DATETIME | NULL | 最近一次进入“已发布”的时间：新建，或编辑后重新发布。隐藏再取消隐藏不改它 |
| edit\_of | BIGINT UNSIGNED | 普通索引，NULL | 不是 NULL 时，这一行是帖子 `edit_of` 还没发布的新版本（编辑行）。一条帖子最多有一个：新建编辑行之前，先在同一个事务里锁住帖子、删掉旧的编辑行（并发规则 4）。不用 UNIQUE：删掉再插入同一个值时，唯一索引会加间隙锁，相邻的帖子同时在编辑和替换就会死锁 |
| pinned\_at | BIGINT UNSIGNED | NOT NULL，默认 0 | 置顶的时刻，Unix 微秒；0 表示没有置顶。后置顶的数更大，排在更上面。不用 DATETIME：它只精确到秒，同一秒置顶的两条分不出先后，NULL 还会让游标的比较条件多一个分支。记在帖子自己这一行上：隐藏不动它，取消隐藏后仍是置顶；删除帖子时随行消失；替换时由旧行抄到新行 |
| media\_sizes | JSON | NOT NULL，默认 `[]` | 每个媒体文件一项 `{"width", "height"}`（像素），下标就是 slot；还没处理完的是 `null`，纯文字是 `[]`。由转码机写入；编辑时保留的图片由 API 服务抄进新行。发出去就不再是 `null`：图片帖靠它判断传齐（见“图片帖什么时候算传齐”） |
| created\_at | DATETIME | NOT NULL |  |

索引：`(status, published_at, id)` 供发现页使用；`(kol_id, status, pinned_at, published_at, id)` 供 KOL 主页和 KOL 后台使用。KOL 主页的顺序（pinned\_at、published\_at、id 都倒序）就是这个索引倒过来读，不需要另外排序。【关注】也用第二个索引，而且在 SQL 里写死了：让 MySQL 自己选，它会从最新的帖子一条条往回找，关注的人都很久没发帖时要翻过半张表。三种列表都先在索引里排出一页的 id，再读这一页的内容：直接联表的话，KOL 很少时，或者用户关注了很多人时，MySQL 会把所有帖子读出来再排序。

| 状态 | 发现页可见 | 可被保存 |
| --- | --- | --- |
| 1 上传中、2 处理中、3 失败 | 否 | 否 |
| 5 已发布 | 是 | 是 |
| 6 已隐藏 | 否 | 否 |

已经保存过的用户不受帖子状态影响，因为他们通过 user\_saves 访问文件夹，不经过帖子（第 9 条）。

**编辑行。** `edit_of` 不为 NULL 的行是编辑行：`folder_id` 为 NULL，状态只会是 1、2、3，`pinned_at` 是 0，`text`、`media_type`、`media_count` 是新版本的内容，`created_at` 是这次编辑的时间。所有读帖子的查询都连着文件夹，所以编辑行不出现在任何列表里，也不能被保存；用它的 id 调任何接口都返回 `NOT_FOUND`。不连文件夹、又可能读到或改到编辑行的语句（例如置顶的那条 UPDATE），必须自己加 `edit_of IS NULL`。

### user\_saves：用户保存的文件夹

为什么需要：这张表就是用户的【网盘】tab。它只存引用，不存副本，所以 KOL 的新增、删除和改名都会直接反映给用户（第 6、10、11 条）。

| 字段 | 类型 | 约束 |
| --- | --- | --- |
| user\_id | BIGINT UNSIGNED | PK(user\_id, folder\_id) |
| folder\_id | BIGINT UNSIGNED | INDEX(folder\_id) |
| saved\_at | DATETIME | NOT NULL，INDEX(user\_id, saved\_at, folder\_id)。最近一次保存的时间，重复保存会更新它 |
| pinned | BOOLEAN | NOT NULL，默认 FALSE。用户把这个文件夹置顶了；不限个数 |
| seen\_at | DATETIME | NOT NULL。用户最近一次打开这个文件夹的时间；第一次保存时等于保存时间，重复保存不改它 |

重复保存只改 `saved_at`：置顶和“有更新”都保持原样。删除之后再保存是一条新记录。

### 数据规则

1. **不建计数字段。** 粉丝数用 COUNT 实时计算。DAU 5 万以下，有索引的 COUNT 只需几毫秒，而计数字段一定会和真实数据对不上。
2. **硬删除，不软删除。** 删除的数据没有任何读取场景，软删除只会让每条查询都多一个过滤条件。
3. **删除时的级联：** 删除文件夹时，有帖子就拒绝（D1）；没有帖子就在一个事务里删除它的所有视频和 user\_saves 记录。删除帖子时，在同一个事务里删掉它的编辑行，不影响文件夹和已保存的用户。数据库不建外键，由应用层在事务里保证。
4. **对象存储的文件在事务提交后异步删除。** 删除失败只记日志，由每日清理任务兜底。

## 上传与处理

### 上传凭证

API 服务签发上传凭证 `Upload`：`{"url": "https://upload.域名2/files/", "token": "...", "max_bytes": ..., "expires_at": "..."}`，24 小时内有效。文件夹视频的 `max_bytes` 等于创建时声明的 `size_bytes`，所以上传完成后 `size_bytes` 就是真实大小；其他文件的 `max_bytes` 是下表的上限。

| 文件 | 上限 | 格式白名单 |
| --- | --- | --- |
| 文件夹视频 | 4GB | mp4、mov、mkv、webm |
| 帖子视频 | 50MB | 同上 |
| 帖子图片 | 每张 20MB，不超过 5000 万像素 | jpg、png、webp、heic |
| KOL 头像 | 2MB | 同上 |
| 视频封面 | 20MB，不超过 5000 万像素，放大到盖满 960×540 后也不超过（长边和短边之比约 54 以内） | 同上 |

### tus 规则

- 凭证放在 `Upload-Metadata` 的 `token` 里，只在创建时传。续传（PATCH）和查询（HEAD）重新校验创建时存下的凭证，凭证过期后不能再续传。
- 不支持创建时带数据：数据只能经 PATCH 到达。
- 创建上传时返回的地址（`Location`）固定为 `https://upload.域名2/files/<id>`，不随请求的协议变化。
- 禁止“延迟声明长度”。`Upload-Length` 超过 `max_bytes` 时返回 413。
- 创建上传和上传完成时，都要查库确认目标仍然存在，并且处于“上传中”。头像和封面例外：头像只校验 KOL 是否存在，封面只校验视频是否存在，视频在任何状态都能传封面。
- 同一个目标（类型 + id + slot）同一时刻只有一个上传：新建上传会删除该目标还没处理完的旧上传（包括已收完、正等转码机重新处理的），旧上传的续传返回 `NOT_FOUND`。帖子的同一个 slot 再次上传完成时，覆盖之前的文件。
- 编辑的上传凭证，目标是编辑行的 id，`slot` 是文件在新版本里的位置；规则和新帖子完全相同。编辑被更新的编辑取代、或帖子被删除后，编辑行已不存在，它的上传返回 `NOT_FOUND`。
- CORS 只允许 `https://kol.域名2`，暴露 `Location`、`Upload-Offset`、`Upload-Length`、`Tus-Resumable` 这几个响应头。
- 未完成的上传残片 24 小时后清理。
- KOL 后台把文件夹视频的 tus 上传地址记在浏览器的 localStorage 里：关掉页面后重新选同一个文件，从转码机已收到的位置续传，不新建上传。帖子媒体、头像和视频封面不跨页面续传。
- 上传完成后的处理（查库、检查格式、入队；图片还有转换和存储）遇到对象存储、数据库故障，或者转码机自己的文件读写出错时，返回 `INTERNAL`，但已收到的文件不删。之后续传查询会显示上传已完成，转码机在每轮轮询时重新处理，重启后也一样，直到成功、被判定不合格，或者随 24 小时的凭证被每日清理结束。处理文件的工具（ffprobe、vips）崩溃、超时或输出不合规不在此列：返回 `INTERNAL` 并丢弃这次上传，否则一个能让工具崩溃的文件会每轮重跑一整天。

### 各类文件的处理和状态流转

| 对象 | 状态流转 | 处理方式 |
| --- | --- | --- |
| 文件夹视频 | 1 →（上传完成）2 →（转码成功）3，或 →（失败）4 | 上传完成后进队列，由 ffmpeg 转成加密 HLS |
| 视频帖 | 1 →（上传完成）2 →（转码成功）5，或 →（失败）3 | 上传完成后进队列，由 ffmpeg 转成 faststart 的 mp4（公开，不加密），同时取第一帧存成封面图 |
| 图片帖 | 1 → 5，或 1 → 3 | 每张图片上传完成后立即同步转成 webp。任何一张失败，帖子直接变为 3 |
| 纯文字帖 | 创建时就是 5 | 无 |
| 编辑行（图片） | 1 →（传齐）替换旧帖子，自己变为 5；或 1 → 3 | 和图片帖相同。保留的图片在发放凭证前已复制进目录，它们的尺寸在新建编辑行时就抄好，按已完成计数 |
| 编辑行（视频） | 1 → 2 →（转码成功）替换旧帖子，自己变为 5；或 → 3 | 和视频帖相同 |
| 编辑行（不需要上传：只删了图片，或改成纯文字） | 1 →（API 服务复制完保留的图片后）替换旧帖子，自己变为 5 | 不经过转码机 |
| 头像 | 无状态 | 上传完成后同步转成 webp。成功就更新 `avatar_key`；失败就由 tus 返回 415 或 422，头像不变 |
| 视频封面 | 无状态 | 上传完成后同步转成 webp，存成新文件名，再更新 `cover_key`，然后删除旧文件。失败就由 tus 返回 415 或 422，封面不变。更新时视频已被删除，就删掉刚存的文件，返回 `NOT_FOUND` |

图片一律转正方向、去掉全部元数据（EXIF 里可能有拍摄地点），头像缩到最长边 512 像素，帖子图片缩到最长边 2048 像素，只缩不放。封面先缩放到能盖满 960×540，再居中裁成正好 960×540，小图会被放大。放大是对整张图做的，所以放大后超过 5000 万像素的图不收（422），也就是长边和短边之比超过约 54 的细长图（20000×2 的图放大要好几 GB 内存、几十秒）。按图片转正前、转正后两种方向中放大更多的一种算，因为方向记在 EXIF 里，宽高读出来的是转正前的。视频帖转成 H.264 + AAC 的 faststart mp4，清晰度规则和文件夹视频相同，同样去掉元数据。封面图是视频的第一帧，所以从封面到开始播放看不出跳动（没有写明颜色标准的高清视频除外：各浏览器各猜各的，封面可能比视频略亮）；像素不是正方形的视频，封面图先折算成实际显示的比例，再缩到最长边 2048 像素以内，只缩不放。视频帖的上传完成后先用 ffprobe 检查，不合格直接 1 → 3。

**媒体尺寸：** 图片取转换后的 webp 的宽高（已经转正方向），视频取封面图的宽高。写进 `media_sizes` 的总是刚存进 COS 的那个文件的尺寸。

**图片帖什么时候算“传齐”：** 每处理完一张图片，转码机先把它存进 COS，再在一个事务里执行 `SELECT status, media_sizes, ... FROM posts WHERE id=? FOR UPDATE`，把这张图的尺寸写进它的位置；如果 `media_sizes` 从此没有 `null`，就在同一条 UPDATE 里把状态改为 5、写入 `published_at`。加行锁，是为了避免多张图片同时完成时互相覆盖对方的尺寸，也保证只发布一次。锁内没有网络请求。存进了 COS 但没写成数据库的图片，按 tus 规则由转码机之后重新处理。

锁内看到的状态不是 1 时：帖子已删除或已失败，就删掉刚存的这张图；帖子已发布或已隐藏（同一 slot 的重传和最后一张图赛跑），就保留新文件并更新它的尺寸，因为它覆盖的是同一个文件名，删掉会让这个位置没有图，隐藏也就无法原样恢复。任何一张图片被判定为格式不对或处理失败，帖子 1 → 3，并删除已存的图片。

**替换。** 编辑行本该变为 5 的那一步（图片传齐、视频转码成功、不需要上传时由 API 服务执行），执行的是一个事务，设编辑行为 D，旧帖子为 O（D 的 `edit_of`），O 的文件夹为 F：

1. `SELECT id, pinned_at FROM posts WHERE folder_id = F FOR UPDATE`，结果必须是 O。
2. `SELECT status FROM posts WHERE id = D FOR UPDATE`，状态必须是替换前应有的状态（图片和不需要上传的是 1，视频是 2）。
3. `DELETE FROM posts WHERE id = O`。
4. `UPDATE posts SET status = 5, published_at = ?, folder_id = F, edit_of = NULL, pinned_at = ? WHERE id = D`，`pinned_at` 填第 1 步读到的值。

- 第 1、2 步有一步不符，就什么都不改：按并发规则 1 处理 D（D 已不存在或已失败，才删掉自己存的对象）。
- F 是不加锁读出来的：帖子的 `folder_id` 不会变。读不到 O，说明 O 已被删除，D 也随它删了。
- 确认提交成功之后删除 O 的目录（数据规则 4）。提交的应答丢失时不删，留给每日清理。
- 编辑行的图片用同一条“传齐”规则：写尺寸的事务只锁编辑行，先提交；传齐了，再单独执行替换。两件事不能放在一个事务里：替换必须先锁线上帖子、再锁编辑行（并发规则 4）。替换之前崩溃，由转码机重新处理最后一张图时补上。视频的尺寸同样在替换之前写进编辑行。
- O 的状态是 5 还是 6 都一样：新版本一律是 5。
- 编辑期间置顶或取消置顶，以替换那一刻为准：`pinned_at` 是锁住 O 之后才读的。

### 队列、重跑和清理

- 队列就是数据库里状态为 2 的视频和视频帖。转码机只运行一个实例，ffmpeg 最多同时跑 2 个任务。图片、头像和视频封面同步处理，不占视频队列。
- 转码机重启后重新处理状态为 2 的记录。如果本地原片已经不在，直接标记失败。每个任务的重跑次数记在本地文件里，超过 2 次就标记失败，这样一个能让转码机崩溃的文件，不会导致无限重启。转码工具被信号杀死（崩溃，或者内存不足被系统杀掉），或者 ffmpeg 收到信号后以 255 退出，也算一次重跑。
- 只有针对文件本身的结论才标记失败：工具拒绝了这个文件（以非 0 退出码退出，126、127、255 除外），单个任务超过 3 小时，或者工具的输出不合规（分片列表不符合预期，或者输出不是工具自己写的普通文件）。对象存储、数据库故障，以及转码机自己的文件读写出错，说明不了文件有问题：任务保持状态 2，保留原片，不计重跑次数，等下一轮轮询（最长 30 秒）再试。注意：数据盘写满时，ffmpeg 可能照常退出却写出残缺的输出，这仍按“输出不合规”判失败，所以部署时要监控数据盘余量。
- 失败不自动重试，KOL 只能删除后重新上传。
- **每日清理任务**由转码机进程在每天 04:00（北京时间）执行：
  1. 删除超过 24 小时的 tus 残片。
  2. “上传中”超过 24 小时的视频和帖子改为失败（视频 4，帖子 3）。
  3. 清理孤儿对象：按前缀遍历 COS，删掉没有数据库记录可以解释的对象，即视频不在“转码中”或“可播放”的分片、不是 KOL 当前头像的头像文件、不是视频当前封面的封面文件（包括视频已删除的）、帖子已删除或已失败的帖子媒体。帖子在“上传中”“处理中”“已发布”“已隐藏”时，媒体一律保留。路径里解析不出视频或 KOL id 的分片、头像、封面不动；帖子目录下解析不出帖子 id 的对象按孤儿删除。
  4. 保护措施，防止一个 bug 删光内容：只删创建超过 24 小时的对象；单次超过 1000 个就一个都不删，整次中止并打告警日志，等人处理（已接受的让步，见“已知让步”）；帖子还在、但对象不在它的目录 `posts/{id}-{post-dir}/` 下时，只告警不删，因为这说明转码机的 `post-dir` 密钥配错了，删下去会删光所有帖子媒体；上线后的头两周只打日志、不真删。

  编辑行就是帖子记录，第 2、3 条原样适用：“上传中”超过 24 小时变为 3（按编辑行自己的 `created_at`）；状态 1、2 的媒体保留，3 或已删除的按孤儿清理。被替换掉的旧帖子记录已删除，它的目录没删干净的部分同样按孤儿清理。

### 并发规则

1. 转码机所有的状态写入都用条件更新，例如 `UPDATE videos SET status=3 ... WHERE id=? AND status=2`。影响 0 行，说明记录已被删除或状态已变。这时转码机再读一次状态：记录已删除或已失败，才删掉自己上传的对象；处于其他状态（尤其是已完成）就一个都不删。读不到状态时也不删，交给每日清理。
2. 删除文件夹、创建视频、发帖、调整视频顺序，这四类事务的第一步都是 `SELECT ... FROM folders WHERE id=? FOR UPDATE`。删除视频和改视频标题也先锁它所在的文件夹。保存操作用 `FOR SHARE`。文件夹锁住后，里面有哪些视频就不会变，所以调整顺序不加锁读出视频，再强制走主键（`FORCE INDEX (PRIMARY)`）逐个锁住这些视频、更新 position：只锁本文件夹的行，不锁间隙。通过文件夹索引加锁会锁到和下一个文件夹之间的间隙，实测和相邻文件夹的调整顺序、每日过期死锁；不强制走主键时，表小的情况下 MySQL 会扫描整个主键，锁住所有文件夹的视频。不加锁的读在 REPEATABLE READ 下是事务里第一次一致性读，发生在拿到文件夹锁之后；在 READ COMMITTED 下读的是最新提交的数据。两种隔离级别下都成立。
3. `admin user extend` 用一条 UPDATE 完成：`member_expires_at = GREATEST(COALESCE(member_expires_at, ?), ?) + INTERVAL N DAY`，两个 `?` 都是程序注入时钟的当前时间（UTC，截到秒）。用程序时钟而不是 `UTC_TIMESTAMP()`，是为了和 `/me` 判定会员用同一个时钟，并且测试可控。
4. 同时涉及一条帖子和它的编辑行的事务（编辑、删除帖子、替换），加锁顺序固定为：先 `SELECT ... FROM posts WHERE folder_id = ? FOR UPDATE` 锁住线上帖子，再锁编辑行。从 `folder_id` 进入，是因为保存操作也是先经 `folder_id` 的唯一索引、再到主键；替换如果先锁主键再删唯一索引项，会和保存以相反的顺序加锁。转码机没有 folders 表的权限，不能用第 2 条的文件夹锁，posts 的唯一索引是它权限内的替代。编辑行的 id 在锁住线上帖子之后不加锁读出（`SELECT id FROM posts WHERE edit_of = ?`，它必须是事务里第一次不加锁的读），再按主键删除：带 `edit_of` 条件的加锁读、UPDATE 或 DELETE，在帖子还没有编辑行时会锁住索引上的间隙，挡住别的帖子插入编辑行。隐藏、置顶、取消置顶、过期，以及转码机对单条记录的状态更新，只锁主键，不碰这两个索引。

### 转码机安全

1. 先用 ffprobe 检查文件，格式不在白名单里就返回 415。
2. 视频用 ffmpeg：转加密 HLS 时必须加 `-protocol_whitelist file,crypto`；转视频帖 mp4 时只加 `-protocol_whitelist file`，因为用不到 crypto，越少越安全。图片用 `vips` 命令行（依赖 libheif 和 libwebp）。
3. ffmpeg 和 vips 都以一个独立的低权限系统用户运行，传入空的环境变量，不继承任何密钥。alpha 阶段所有任务共用这一个用户，并且这个用户可以联网（两条都是已知让步）；公开上线前改成每个任务槽一个用户。
4. 硬性限制：视频时长不超过 4 小时；单个任务超过 3 小时即终止并标记失败；图片不超过 5000 万像素。
5. 转码机使用单独的数据库账号，只授予 videos、posts、kols 三张表的 SELECT 和 UPDATE 权限，外加 posts 表的 DELETE：只在“替换”里删除被新版本取代的那一条帖子。

## 接口契约 v1

一共 38 个 HTTP 接口，外加一个转码机上传入口（tus）、六条 postMessage 消息和一组管理员命令。每个接口只列特有的错误码。

### 公共对象

| 名称 | 字段 |
| --- | --- |
| `Me` | `id`, `is_member`, `member_expires_at`（可为 null）, `member_days_left`（非会员为 0，会员为剩余时间向上取整的天数）, `discover_token` |
| `KolBrief` | `id`, `name`, `avatar_url` |
| `Post` | `id`, `kol: KolBrief`, `text`, `media_type`, `image_urls[]`, `video_url`（可为 null）, `video_poster_url`（可为 null）, `media_sizes[]`, `folder: {id, name}`, `published_at`, `pinned` |
| `SavedFolder` | `folder_id`, `name`, `kol: KolBrief`, `saved_at`, `video_count`（可播放的视频数）, `pinned`, `has_update`, `seen_at` |
| `Video` | `id`, `title`, `duration_sec`, `cover_url`（可为 null）, `ready_at` |
| `KolVideo` | `Video` 除 `ready_at` 外的全部字段，加上 `status`, `size_bytes`, `created_at` |
| `KolPost` | `Post` 的全部字段，加上 `status`, `edit_status`（可为 null） |
| `Upload` | `url`, `token`, `max_bytes`, `expires_at` |

- `Post.id` 在媒体编辑完成后会改变，旧 id 从此返回 `NOT_FOUND`。`published_at` 是最近一次发布的时间。
- `Post.pinned` 是布尔值：这条帖子是不是被它的 KOL 置顶了（`pinned_at` 大于 0）。所有 feed 里都如实返回，只有 KOL 主页按置顶排序，前端也只在 KOL 主页显示“置顶”标记。
- `Post.media_sizes` 每项是 `{width, height}`，和 `image_urls` 一一对应；视频帖只有一项，是封面图的（比例和视频相同）；纯文字帖是 `[]`。发布了的帖子每一项都有值；只有 `KolPost` 在媒体处理完之前会有 `null`。v1.9 之前发布的图片帖和视频帖没有尺寸和封面图，页面画不出来，这一版不回填。部署前先查 `SELECT COUNT(*) FROM posts WHERE media_count > 0`：现在还没有上线，应该是 0；不是 0，就让 KOL 先删掉这些帖子，部署后再重发。
- `SavedFolder.has_update`：用户上次打开这个文件夹（`seen_at`）之后，有没有视频变为可播放。只看新的可播放视频：改名、换封面、调顺序、删除都不算。
- `Video.ready_at` 是它变为可播放的时间。前端用它和进入文件夹时的 `seen_at` 比，标出新视频。
- `KolPost.edit_status` 是这条帖子的编辑行的状态：`null` 没有进行中的编辑；1 新文件上传中；2 新视频处理中；3 上一次编辑失败或超过 24 小时没传完，帖子仍是原来的版本。3 会保留到下一次编辑或删除帖子为止。

### M1 用户（域名2）

| 接口 | 鉴权 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- | --- |
| `POST /api/v1/users` | 无 | 无 | `201 {recovery_code, session_token, me: Me}` |  |
| `POST /api/v1/sessions` | 无 | `{recovery_code}` | `{session_token, me: Me}` | `UNAUTHENTICATED`, `USER_BANNED` |
| `GET /api/v1/me` | 登录凭证 | 无 | `Me` |  |

- **首次打开：** 本地没有恢复码时调 `POST /users`，把恢复码和登录凭证都存在本地。【我的】页面展示本地存的恢复码（第 3 条）。
- **切换用户：** 前端必须先二次确认，并提示“请先抄下当前恢复码，否则将无法回到当前账号”。确认后调 `POST /sessions`，成功才替换本地的恢复码和凭证，失败则保持不变（第 4 条）。成功后外壳要重新向 iframe 发送 `auth`。
- **被踢下线：** 本地有凭证但收到 401 时，前端提示“账号已在其他设备登录”，并提供“重新登录”按钮，点击后用本地恢复码调 `POST /sessions`。**前端绝不能自动新建用户**，否则用户会在不知情的情况下丢失会员。

### M2 保存（域名2）

| 接口 | 鉴权 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- | --- |
| `GET /api/v1/folders/{folder_id}` | 登录凭证 | 无 | `{kol: KolBrief, video_count, videos: Video[]}`，`videos` 是前 20 个可播放的视频，按 KOL 定的顺序 | `NOT_FOUND` |
| `POST /api/v1/saves` | 登录凭证 | `{folder_id}` | `204`，新保存和重复保存都一样 | `NOT_FOUND`, `NOT_SAVABLE` |
| `GET /api/v1/saves` | 登录凭证 | 分页 | `SavedFolder[]` |  |
| `DELETE /api/v1/saves/{folder_id}` | 登录凭证 | 无 | `204`；记录不存在也返回 204 |  |
| `GET /api/v1/saves/{folder_id}/videos` | 登录凭证 | 分页 | `Video[]`，只含可播放的，按 KOL 定的顺序 | `NOT_FOUND`（没保存过） |
| `PUT /api/v1/saves/{folder_id}/pin` | 登录凭证 | 无 | `204`，已经置顶的也返回 204 | `NOT_FOUND`（没保存过） |
| `DELETE /api/v1/saves/{folder_id}/pin` | 登录凭证 | 无 | `204`，没有置顶的也返回 204 | `NOT_FOUND`（没保存过） |

- 能保存的文件夹才能预览：`GET /folders/{id}` 要求它的帖子是“已发布”，或者这个用户已经保存过它；否则返回 `NOT_FOUND`，不区分“不存在”和“没有发布”。它只用来画浮窗，所以不分页：超过 20 个时浮窗只写“还有 n 个”。
- 保存时先判断是否已保存：已保存就只更新 `saved_at`，这个文件夹回到“最近保存”的第一位（第 7 条）。这一步在帖子状态检查之前，所以帖子隐藏后，已保存的用户再保存仍然成功。
- 没保存过时，文件夹的帖子必须是“已发布”，否则返回 `NOT_SAVABLE`（第 9 条）。
- `video_count` 只数可播放的视频，和 `GET /saves/{folder_id}/videos` 能取到的条数一致。它和 `has_update` 都是实时算的，不建字段；在列文件夹的同一条 SQL 里一次扫描完成，不逐个查询。
- `GET /saves/{folder_id}/videos` 的第一页就是“用户打开了文件夹”：服务器先把 `seen_at` 改为当前时间，再读视频。先改后读：读完之后才变为可播放的视频，下次会提示（同一秒内的除外，见“已知让步”）。
- 置顶不改 `GET /saves` 的顺序：排序本来就在前端做（外壳一次取完所有页），由外壳把置顶的排到最前，用户选的排序在置顶的和没置顶的里面分别生效。

### M3 播放（域名2）

| 接口 | 鉴权 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- | --- |
| `GET /api/v1/videos/{id}/play` | 登录凭证 | 无 | `{url, expires_at}` | `NOT_FOUND`, `MEMBER_REQUIRED` |
| `GET /api/v1/hls/{id}.m3u8?uid&sid&exp&sig` | URL 签名 | 无 | m3u8 文本 | `SIGNATURE_INVALID`, `USER_BANNED`, `NOT_FOUND` |
| `GET /api/v1/hls/{id}.key?uid&sid&exp&sig` | URL 签名 | 无 | 16 字节密钥 | `SIGNATURE_INVALID`, `USER_BANNED`, `NOT_FOUND` |

**`/play` 的判定顺序：**

1. 封禁检查，已由中间件完成。
2. 视频必须存在，并且状态是“可播放”。
3. 用户必须保存了这个视频所在的文件夹，否则返回 `NOT_FOUND`。这样做是为了防止会员遍历自增 ID，看到所有文件夹的视频。
4. 用户必须是会员，否则返回 `MEMBER_REQUIRED`，前端据此弹窗引导购买会员。这一步排在第 2、3 步之后：非会员点一个已被删除的视频，得到的是 `NOT_FOUND`，而不是被引导去为一个不存在的视频买会员；非会员也探测不到自己没保存的视频是否存在。
5. 通过后返回 `url` 和 `expires_at`。`url` 是带签名的 m3u8 地址，6 小时后失效，`expires_at` 就是失效时间。

**m3u8 和密钥接口的校验：**

1. 校验签名和过期时间。
2. 按 uid 做一次主键查询：uid 不存在返回 `SIGNATURE_INVALID`；用户被封禁就返回 `USER_BANNED`（B）；`sid` 和当前 `session_hash` 的前 8 字节不一致，就返回 `SIGNATURE_INVALID`（N4，被踢下线的设备不能再开始新的播放）。
3. 视频不存在或已删除时返回 `NOT_FOUND`。
4. 这里不重新判定会员身份，从而保证 6 小时的宽限：会员在 `/play` 之后到期，已经拿到的链接能用到失效为止，再次调 `/play` 才会得到 `MEMBER_REQUIRED`。

**m3u8 的生成：** 以 `playlist` 为基础，插入一行 `#EXT-X-KEY:METHOD=AES-128,URI="<带签名的密钥地址>"`，并把每个分片改写为域名3 上带 CDN 签名的绝对地址。分片全部列出，末尾加上 `#EXT-X-ENDLIST`。

以上三个接口都返回 `Cache-Control: no-store`。会员状态每次都从数据库实时读取，所以后台改了到期时间后，下一次播放就按新状态判定（第 15 条）。

### 外壳网页（域名2）

外壳是用户端的网页，Android 壳和 iOS Web Clip 打开的都是它。这里只写它和服务器之间的约定，以及不能改动的规则；页面上有什么，以验收标准 28–37、40、41、51–56 为准。

- **本地存储：** localStorage 里只有四项：`recovery_code`、`session_token`，以及两个列表各自的排序选择 `sort_folders`、`sort_videos`。启动时向浏览器申请持久化存储：恢复码一旦被系统清掉，用户就会在不知情的情况下变成新账号。
- **启动：** 本地没有恢复码才调 `POST /users`，否则调 `GET /me`，成功之后才显示页面。
  - 401：显示“账号已在其他设备登录”和【重新登录】（见 M1）。用恢复码登录也返回 401，说明恢复码已被管理员重置，显示“登录已失效，请联系管理员”。
  - `USER_BANNED`：显示“账号不可用，请联系管理员”。
  - 其他失败：显示原因和【重试】。**任何失败都不清除本地凭证。**
  - 使用中任何接口返回 401 或 `USER_BANNED`，同样处理。
- **列表：** 文件夹和文件列表都用 `limit=100` 一次取完所有页，在前端排序。每次回到列表都重新取，刷新期间显示旧内容，这样 KOL 的改名、增删下一次看就生效（第 6、10、11 条）。
- **保存浮窗：** 发现页发来 `save` 后打开，占一条浏览器历史（`/save/{folder_id}`）。先调 `GET /folders/{id}` 显示内容，用户点【立即保存】才调 `POST /saves`；完成后按钮变为【立即查看】，点了切到【网盘】、排序改为“最近保存”、高亮这个文件夹，不自动打开它。`NOT_FOUND` 和 `NOT_SAVABLE` 都显示“内容已下架，无法保存”。
- **更新提示：** 文件夹里的红点按进入时列表给的 `seen_at` 判断，存在这一条历史记录里：打开文件夹的请求已经把服务器上的 `seen_at` 改掉了，这一次停留期间（包括看完一个视频回来）红点要保持不变。
- **播放：** 点视频、换视频、重试，都先调 `/play`，前端不记会员身份（第 15 条）。返回 `MEMBER_REQUIRED` 时弹窗引导开通会员，不进入播放页。播放出错时显示【重试】，重新调 `/play` 拿新链接，从出错的位置继续；链接过期、断网、被踢下线都走这一条路。
- **安全：** 恢复码明文存在本地，页面上任何一次脚本注入都等于账号被盗。所以模板里禁止 `v-html`；Nginx 必须给网页下发 CSP，脚本只允许本域名（内容见 README）。
- **缓存：** `index.html` 不缓存，文件名带哈希的静态资源长期缓存。Web Clip 和 Android 壳没有刷新按钮，否则发版后用户会一直停在旧版。
- **兼容下限：** iOS 15、Android 系统 WebView 内核 90。
- **Android 壳必须支持网页全屏**（`onShowCustomView`），返回键先退出全屏、再在网页里后退。不支持的话，在 App 里点【全屏】没有反应。

### M5 发现（域名1）

| 接口 | 鉴权 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- | --- |
| `GET /api/v1/feed` | 无；带 `following=1` 时要 `discover_token` | 分页，可选 `kol_id` 或 `following=1` | `Post[]`，只含“已发布” | `USER_BANNED`（`following=1`） |
| `GET /api/v1/follows` | `discover_token` | 无 | `{items: KolBrief[]}`，后关注的在前 | `USER_BANNED` |
| `GET /api/v1/kols/{id}` | 可选 `discover_token` | 无 | `{id, name, avatar_url, bio, fans, followed}` | `NOT_FOUND` |
| `PUT /api/v1/kols/{id}/follow` | `discover_token` | 无 | `204`，重复关注也返回 204 | `NOT_FOUND`, `USER_BANNED` |
| `DELETE /api/v1/kols/{id}/follow` | `discover_token` | 无 | `204` | `USER_BANNED` |

- `fans = fans_base + 关注人数`。
- `discover_token` 放在 `Authorization: Bearer` 里。校验签名后，还要按 uid 查一次封禁状态（第 5 条）；令牌无效或 uid 不存在返回 `UNAUTHENTICATED`，计入 401 限流。可选鉴权的接口，遇到无效或已封禁的令牌时按匿名处理，`followed` 返回 false。
- 发现域名的接口不做 Origin 校验，也不返回 CORS 头。
- KOL 主页的帖子列表复用 `GET /feed?kol_id=`。
- **关注：** `GET /feed?following=1` 只含这个用户已关注的 KOL 的帖子，严格按发布时间倒序，不受 KOL 置顶的影响。`following` 只能是 `1`，不能和 `kol_id` 一起用，否则返回 `INVALID_ARGUMENT`（`field` 为 `following`）。【推荐】就是不带参数的 `GET /feed`，推荐策略以后再定（T11）。
- **置顶：** 带 `kol_id` 时按 pinned\_at 倒序、published\_at 倒序、id 倒序排：这个 KOL 所有“已发布”的置顶帖在最前，后置顶的在上；其余帖子跟在后面，按发布时间排。置顶帖和普通帖在同一个顺序里，用同一个游标翻页：每页最多 `limit` 条，一条帖子只出现一次，置顶帖超过一页就接着排到下一页。置顶帖被隐藏时不返回，取消隐藏后回到原来的位置。不带 `kol_id` 的 feed 顺序不变。置顶在两次翻页之间变了，读者可能重复看到或漏掉一条。

### 发现网页（域名1）

外壳【发现】tab 里的 iframe。页面上有什么，以验收标准 48–50、56、57 为准；这里只写约定。

- **凭证：** 只有外壳用 `auth` 发来的 `discover_token`，只放在内存里。localStorage 里什么都不存。收到 `auth` 之前也能看【推荐】，只是没有关注按钮。
- **关注状态：** 只有一个来源，就是 `GET /follows` 的名单，每条帖子和 KOL 主页的关注按钮都从它算。名单没拿到时不显示按钮：显示错的“关注”会被点。点了先改名单、再发请求，失败就改回去并提示。同一个 KOL 一次只发一个请求，这期间又点了，就等它回来再发：两个请求可能不按顺序到达，而最后一次点的必须算数。
- **视频：** 离开屏幕、或者被别的页面盖住就放掉，再滑到时从头播。只暂停的话，它会在后台一直下载，还占着播放器：手机给一个网页的播放器数量有限，用完之后所有视频都播不了。
- **保存：** 页面不能保存，只能用 `save` 请外壳打开浮窗。
- **浏览器历史：** KOL 主页、大图、全屏视频各占一条，手机的返回键能逐个关掉。
- **安全：** 几乎所有文字都是 KOL 写的，模板里禁止 `v-html`。Nginx 必须下发 CSP（内容见 README），其中 `frame-ancestors` 只允许 `https://域名2`：别的网站不能把它嵌进去骗用户点关注。
- **刷新：** 在列表顶部下拉，或者再点一次当前的 tab。Web Clip 和 Android 壳没有刷新按钮，而这一页会在后台留很多天。
- **长文字：** 超过 6 行先折叠，点【展开】看全部：一条帖子最长 2000 字，全部展开会把后面的帖子推走。
- **缓存、兼容下限：** 和外壳相同。

### postMessage 协议（外壳 ↔ 发现页 iframe）

| 方向 | 消息 | 什么时候发，收到后做什么 |
| --- | --- | --- |
| iframe → 外壳 | `{type: "ready"}` | 页面加载完。外壳回 `auth`。10 秒内没收到就显示“加载失败”和【重试】 |
| 外壳 → iframe | `{type: "auth", discover_token}` | 收到 `ready` 之后 |
| iframe → 外壳 | `{type: "save", folder_id}` | 点了【获得资源】。外壳打开保存浮窗，**不直接保存** |
| iframe → 外壳 | `{type: "cover", on: true \| false}` | 打开或关掉 KOL 主页、大图、全屏视频。外壳收起或放回底部的 tab |
| 外壳 → iframe | `{type: "resume"}` | 浮窗关掉了，用户还在【发现】。因为浮窗而暂停的视频接着播 |
| 外壳 → iframe | `{type: "home"}` | 用户点了【立即查看】，已经去了【网盘】。iframe 退回列表：里面打开的页面占着浏览器历史，不退回的话，用户在【网盘】按返回键会没有反应 |

- 外壳只处理 `event.origin` 等于 `https://域名1`、并且 `event.source` 是这个 iframe 的 window 的消息；`folder_id` 必须是数字；`save` 只在用户正看着【发现】、没有别的页面打开时才处理。不符合的直接忽略（第 25 条）。
- 外壳发消息时 `targetOrigin` 指定为 `https://域名1`，绝不能用 `*`。iframe 只接受来自 `https://域名2` 的消息，发给外壳时 `targetOrigin` 同样指定为 `https://域名2`。
- 保存的结果不回传给 iframe。iframe 只隐藏、不销毁，所以切回【发现】时页面位置不变（第 24 条）。
- iframe 带 `sandbox="allow-scripts allow-same-origin"`，不给 `allow-top-navigation`：发现页被注入脚本时，不能把外壳带到仿冒的网页去。另外带 `allow="autoplay"`：按 HTML 标准，别的域名的 iframe 默认没有自动播放的权限，浏览器可以据此拒绝。

### M4 KOL 后台（kol.域名2，除登录外都需要 KOL 凭证）

所有带 `{id}` 的接口，都要校验资源属于当前 KOL，不属于时返回 `NOT_FOUND`（第 19 条）。

| 接口 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- |
| `POST /api/v1/kol/login` | `{account, password}` | `{token}` | `KOL_LOGIN_FAILED` |
| `GET /api/v1/kol/me` | 无 | `{id, account, name, bio, avatar_url, fans_base, fans}` |  |
| `PATCH /api/v1/kol/me` | `{name?, bio?}` | 同上 | `INVALID_ARGUMENT` |
| `POST /api/v1/kol/me/avatar-upload` | 无 | `{upload: Upload}` |  |
| `GET /api/v1/kol/folders` | 分页 | `{id, name, post_id, created_at}[]` |  |
| `POST /api/v1/kol/folders` | `{name}` | `201 {id, name}` | `INVALID_ARGUMENT` |
| `PATCH /api/v1/kol/folders/{id}` | `{name}` | `{id, name}` | `NOT_FOUND` |
| `DELETE /api/v1/kol/folders/{id}` | 无 | `204` | `NOT_FOUND`, `FOLDER_HAS_POST` |
| `GET /api/v1/kol/folders/{id}/videos` | 分页 | `KolVideo[]`，包含所有状态 | `NOT_FOUND` |
| `POST /api/v1/kol/folders/{id}/videos` | `{title, size_bytes}` | `201 {video: KolVideo, upload: Upload}` | `NOT_FOUND`, `INVALID_ARGUMENT` |
| `PATCH /api/v1/kol/videos/{id}` | `{title}` | `KolVideo` | `NOT_FOUND` |
| `DELETE /api/v1/kol/videos/{id}` | 无 | `204` | `NOT_FOUND` |
| `POST /api/v1/kol/videos/{id}/cover-upload` | 无 | `{upload: Upload}` | `NOT_FOUND` |
| `PUT /api/v1/kol/folders/{id}/video-order` | `{video_ids: [...]}` | `204` | `NOT_FOUND`, `INVALID_ARGUMENT`, `INVALID_STATE` |
| `GET /api/v1/kol/posts` | 分页 | `KolPost[]`，包含所有状态 |  |
| `POST /api/v1/kol/posts` | `{folder_id, text, media_type, media_count}` | `201 {post: KolPost, uploads: Upload[]}` | `NOT_FOUND`, `FOLDER_HAS_POST`, `INVALID_ARGUMENT` |
| `PUT /api/v1/kol/posts/{id}` | `{text, media_type, media_count, keep: [...]}` | `{post: KolPost, uploads: Upload[]}` | `NOT_FOUND`, `INVALID_ARGUMENT`, `INVALID_STATE`（只有 5 和 6 能编辑） |
| `PUT /api/v1/kol/posts/{id}/hidden` | `{hidden: true \| false}` | `KolPost` | `NOT_FOUND`, `INVALID_STATE`（只能在 5 和 6 之间切换） |
| `PUT /api/v1/kol/posts/{id}/pinned` | `{pinned: true \| false}` | `KolPost` | `NOT_FOUND` |
| `DELETE /api/v1/kol/posts/{id}` | 无 | `204`；同时删掉进行中的编辑 | `NOT_FOUND` |

**参数校验：**

- 所有名称、标题、正文先去掉首尾空白再校验。名称和标题不能为空。纯文字帖的正文不能为空；带媒体的帖子正文可以为空。
- `media_type=0` 时 `media_count` 必须为 0；`media_type=1` 时必须为 1–9；`media_type=2` 时必须为 1（第 20、21 条）。
- 文件夹视频 `size_bytes` 超过 4GB 时返回 `INVALID_ARGUMENT`。
- 空文件夹允许发帖，视频可以后续再补。
- `video_ids` 是这个文件夹里全部视频（任何状态）的 id，按新的顺序排列，每个出现一次。不是 id 字符串数组时返回 `INVALID_ARGUMENT`（`field` 为 `video_ids`）。和文件夹当前的视频不完全一致（缺、多、重复、别的文件夹的）时返回 `INVALID_STATE`，顺序不变：说明后台的列表已经过时，要刷新后重排。

**编辑（`PUT /kol/posts/{id}`）：**

- `text`、`media_type`、`media_count` 是新版本的内容，校验和发帖相同；`media_count` 是新版本的文件总数。文件夹不能改，请求里没有它。
- `keep` 是要保留的现有文件，写它们在当前 `image_urls` 里的下标（从 0 开始），必须严格递增（不能调换顺序），个数不超过 `media_count`。保留的排在前面，新上传的 `media_count − keep 的个数` 个文件排在后面。只有新旧都是图片时才能保留图片；新旧都是视频时 `keep` 是 `[0]`（保留）或 `[]`（换一个）；其他情况必须是 `[]`。不符合时返回 `INVALID_ARGUMENT`（`field` 为 `keep`）。
- **媒体不变**（类型相同，保留了全部现有文件，没有新文件）：在一个事务里丢弃之前的编辑行、更新这一行（并发规则 4），id 不变，状态变为 5，`published_at` 变为当前时间。只改正文、或者什么都没改，都是这一种。响应里 `uploads` 为 `[]`。
- **媒体有变、不需要上传**（只删了图片，或改成纯文字）：API 服务新建编辑行、复制保留的图片、立即替换。响应里的 `post` 是新帖子（新 id，状态 5），`uploads` 为 `[]`。
- **媒体有变、需要上传：** API 服务新建编辑行、复制保留的图片，然后才返回凭证。响应里的 `post` 是旧帖子，内容原样，`edit_status` 为 1；`uploads[i]` 对应新版本的第 `keep 的个数 + i` 个文件。传齐并处理完后由转码机替换；在那之前读者看到、保存到的都是旧版本，`published_at` 不变。
- 任何一次编辑都先丢弃这条帖子之前的编辑行（进行中的或失败的）：新的编辑取代旧的。编辑期间可以照常隐藏、删除、置顶；隐藏了的帖子，编辑完成后仍会变为“已发布”。
- 复制保留的图片或立即替换失败时返回 `INTERNAL`，编辑行被删除，帖子不变。
- 帖子已被删除或被另一次编辑替换（id 已变），或者立即替换时这次编辑已被更新的编辑取代，返回 `NOT_FOUND`，后台刷新列表。
- 接口允许新的编辑取代进行中的编辑（换设备、页面重开、上传断掉之后都要用到）。KOL 后台的页面在编辑上传或处理期间禁用“编辑”按钮，只有上传已经断掉、或上一次编辑失败时才能再编辑。

**置顶（`PUT /kol/posts/{id}/pinned`）：** `true` 置顶这条帖子，排到这个 KOL 所有置顶帖的最上面；已经置顶的帖子再置顶，什么都不变，位置也不动。`false` 取消置顶；本来就没置顶的照样返回 200。置顶的条数不限。任何状态的帖子都可以置顶，不是“已发布”时只是不显示。

### 管理员命令（在服务器上执行，不对外暴露）

| 命令 | 作用 |
| --- | --- |
| `admin kol create --account --name --fans-base` | 创建 KOL，密码从标准输入读取，至少 12 个字符（KOL 后台对公网开放） |
| `admin kol set --id [--password] [--fans-base]` | 重置密码（同时让当前登录失效，密码从标准输入读取，至少 12 个字符），或修改冷启动粉丝数 |
| `admin user extend --id --days N` | 到期时间 = max(当前时间, 原到期时间) + N 天，用一条 UPDATE 完成，当前时间取程序时钟。将来支付模块调用的是同一个函数 |
| `admin user set-expiry --id --at <时间>` | 直接设置到期时间，用于纠错 |
| `admin user ban --id` / `unban --id` | 封禁或解封 |
| `admin user reset-recovery --id` | 生成新恢复码并只打印这一次，同时清空 `session_hash`，所有设备下线（N6） |

### 已知让步

| 让步 | 为什么接受 |
| --- | --- |
| 恢复码可以被多人轮流使用，只是同一时刻只有一台设备在线 | 彻底防共享需要绑定设备，已被否决 |
| 被踢下线的设备，正在播放的这一次会播完，之后无法开始新的播放 | AES-128 只在开始播放时取一次密钥，播放途中的设备无法拦截 |
| 帖子隐藏后公开文件不删除，已经拿到链接的人仍可访问 | 隐藏可以撤销，删文件就撤销不了了 |
| `discover_token` 不过期、不能吊销 | 权限只有关注、取关和读自己关注了谁，并且每次都检查封禁 |
| 发现页如果被注入脚本，可以收起外壳底部的 tab、替用户关注或取关、打开保存浮窗 | 它不能保存、读不到网盘和登录凭证：保存只能由用户在外壳的浮窗里点，浮窗里显示的 KOL 名和视频由外壳自己向服务器要。发现页的文字禁止 `v-html`，并且有 CSP |
| `seen_at` 由 API 服务的时钟写，`ready_at` 由转码机的时钟写，都只精确到秒 | 打开文件夹的那一两秒里恰好有视频变为可播放，可能少提示一次。视频仍在列表里，只是没有红点。两台机器都要开时间同步 |
| 【有更新】不告诉用户新视频在哪：红点标在新视频上，但它按 KOL 的顺序排，通常在最后 | 你的决定（12-24）：红点够用。自动滚动或把新视频排到前面，都会改掉 KOL 定的顺序 |
| 重新登录或刷新网页之后，发现页里原来打开的主页或大图已经关掉，但它占的那条浏览器历史还在 | 之后按返回键，会有一下没有反应。要清掉它，就得在重新登录时不重建页面，不值得为少见的情况加这套逻辑 |
| `follows.created_at` 只精确到秒 | 一秒之内连续关注的几个人，重新加载后先后可能对调 |
| KOL 凭证没有过期时间 | 重新登录或重置密码就会失效 |
| 孤儿清理单次超过 1000 个对象就整体中止，一个不删 | 宁可停下等人处理，也不冒险删光付费内容。代价：一个超过约 33 分钟的视频删除失败，就足以让每天的清理一直中止，直到人工处理 |
| 转码沙箱在 alpha 阶段共用一个系统用户 | 被攻破的工具如果用 setsid 脱离进程组，超时后不会被杀，并且能读到同时在跑的另一个任务的原片。alpha 阶段内容都来自手工创建的 KOL，风险可控；公开上线前改成每个任务槽一个用户 |
| 视频封面放公开桶，拿到地址的人都能看，不限于保存了文件夹的用户 | 封面是 KOL 自己选的公开图片，和帖子图片同类。文件名随机，无法按视频 id 猜出地址 |
| 超过约 2500 个视频的文件夹无法调整顺序 | 请求体上限 32KB。单个文件夹到这个量级时，再改成分段提交 |
| 转码沙箱账号可以联网 | 你的决定（12-21）。代价：恶意 KOL 的特制文件一旦攻破 ffmpeg 或 vips，就能把同时在转码的其他任务的未加密原片和视频密钥发到外网。alpha 的 KOL 都由你亲手开号，风险自担。只要有不是你亲手开号的 KOL 拿到账号，就必须重新评估；关掉它只需部署时加一条防火墙规则，禁止沙箱账号出网 |
| 换了媒体的编辑完成后，帖子 id 会变；只改正文的不变 | 公开文件的地址由 id 推导，新 id 才有不被 CDN 缓存污染的新地址。没有任何数据按帖子 id 引用帖子：保存指向文件夹，关注指向 KOL |
| 替换后旧版本的文件立即删除，正开着旧页面的读者可能看到加载失败的图片 | 和删除帖子时一样。留给每日清理的话，一天内一百多次编辑就会触发 1000 个对象的中止线 |
| `edit_status` 为 3 的提示没有“知道了”按钮，会保留到下一次编辑或删除 | 多一个接口只为消掉一行提示，不值。重新编辑一次即可 |
| 极少数情况下，同一瞬间的两个请求会被数据库判为死锁，其中一个返回 `INTERNAL`。只有两种：编辑全库编号最小的那个有帖子的文件夹，同时有人保存或编辑它；一个文件夹删掉帖子后马上重新发帖，同时编号相邻的文件夹也在发帖或替换（第二种在 v1.7 就有） | 根源是 `folder_id` 的唯一索引：插入时会锁住相邻的间隙，加锁顺序消除不了。回滚是完整的，再点一次就好，转码机的替换会自动重试。API 自动重试要改每一处写帖子的事务，不值 |
| 保留图片的编辑要在请求里同步复制最多 8 个文件，这一个接口可能超过 200ms | 很少调用。异步复制就要多一个状态 |

## HLS 参数（待 T9 实测后写入）

已确定的部分：

- 编码统一转为 H.264 + AAC，单一清晰度，短边最多 1080；`libx264 -preset veryfast -crf 23 -maxrate 5M`，音频 128k 双声道。
- 每 2 秒强制一个关键帧，保证分片等长。
- IV 等于分片序号，`MEDIA-SEQUENCE` 从 0 开始。ffmpeg 必须加 `-hls_flags periodic_rekey` 才会按序号写 IV，否则所有分片都用 IV=0。转码机入库前校验每个分片的 IV；数据库里存的分片列表每行 `#EXT-X-KEY` 都带 `IV=`，下发 m3u8 时丢掉，由播放器按序号推导。
- **T9 实测必须用转码机产出的文件**，手工跑 ffmpeg 得到的结论不适用。
- CDN A 型签名暂按：时间戳 = 失效时间 − 6 小时，控制台鉴权有效期设为 6 小时，rand 和 uid 固定为 0。

待实测确定：

- CDN A 型签名的公式、参数名，以及时间戳和有效期的关系。
- “缓存时忽略查询参数”的设置。

这一节剩下的部分只影响 CDN 签名这一个函数，不改变任何接口和表结构。

## 验收标准映射

每条验收标准至少对应一个集成测试，测试名为 `TestAC编号_行为`。本契约里的安全和并发规则，也要有对应的 `TestRule_*` 测试。**两类测试都是合并代码的前提。** 第 2、28–37、40、41 条是外壳网页的行为，测试是 `web/shell/e2e` 里的端到端测试，名为 `AC编号_行为`，规则测试名为 `Rule_名称`。第 48–57 条的接口部分在后端测试，页面部分在 `web/shell/e2e`（51–56）和 `web/discover/e2e`（48–50、56、57）。第 24、25 条的前端部分在 `web/shell/e2e`。第 3、4 条的前端部分，等【我的】接入外壳时，在同一处补测试。

| # | 实现位置 |
| --- | --- |
| 1 | `POST /users` |
| 2 | 外壳把恢复码和凭证持久化到本地；测试在 `web/shell/e2e` |
| 3 | 前端展示本地存的恢复码 |
| 4 | `POST /sessions`，失败时本地不变 |
| 5 | 中间件封禁检查；HLS 和关注接口按 uid 查封禁 |
| 6 | `user_saves` 只存引用，实时联查文件夹名 |
| 7 | 主键 (user\_id, folder\_id)：重复保存不产生重复记录，只更新 `saved_at`，文件夹回到“最近保存”的第一位，不提示“已保存” |
| 8 | `DELETE /saves/{folder_id}` |
| 9 | 保存时检查帖子状态；已保存的用户访问时不检查 |
| 10 | `GET /saves/{id}/videos` 实时查询 |
| 11 | 硬删除 + 级联 |
| 12 | `Me.is_member` / `member_days_left`，用服务器时间计算 |
| 13 | 会员调 `/play` 得到带签名的 m3u8 地址；m3u8、密钥、分片签名 6 小时；`/hls/` 允许跨域 |
| 14 | 非会员调 `/play` 返回 `MEMBER_REQUIRED`，拿不到任何播放地址；会员判定排在 `NOT_FOUND` 之后 |
| 15 | 每次签发都实时读取到期时间；`admin user set-expiry` |
| 16 | KOL 凭证只查 `kols.token_hash` |
| 17 | `PATCH /kol/me`、头像上传；`fans = fans_base + COUNT(follows)` |
| 18 | tus 上传到转码机 → 加密 HLS → 可播放 |
| 19 | 所有 KOL 接口校验归属 |
| 20 | `posts.folder_id UNIQUE` + 媒体参数校验 |
| 21 | 媒体参数校验 + 上传凭证里的 `max_bytes` |
| 22 | 帖子状态机：处理完成前不可见 |
| 23 | 处理完成即变为 5；`GET /feed` 只返回 5 |
| 24 | postMessage 协议 + 外壳浮窗：保存中 → 保存成功 → 【立即查看】，点击后到【网盘】；iframe 不销毁 |
| 25 | 外壳校验 `event.origin` 和 `event.source` |
| 26 | 域名路由白名单 + Origin 校验 |
| 27 | `PUT` / `DELETE /kols/{id}/follow` |
| 28 | 空白页；【去发现】切换 tab |
| 29 | `SavedFolder.video_count`，和 `GET /saves/{id}/videos` 取完所有页的条数一致 |
| 30 | 前端排序；选择存在本地 |
| 31 | `DELETE /saves/{folder_id}`，确认后才调 |
| 32 | `Video.cover_url`，为 null 时显示占位卡片；`duration_sec` |
| 33 | 前端排序；默认顺序就是接口返回的顺序；选择存在本地 |
| 34 | 每次开始播放都先调 `/play`；`MEMBER_REQUIRED` 弹窗（后端部分见第 14 条） |
| 35 | `GET /saves/{id}/videos` 和 `/play` 返回 `NOT_FOUND` 时提示并刷新列表（`/play` 的判定顺序见第 14 条） |
| 36 | 重新调 `/play`，从出错的位置继续 |
| 37 | 文件夹页和播放页各占一条浏览器历史；换视频不新增历史 |
| 38 | 封面上传：转码机转成 960×540 webp，`cover_url` 出现在 `Video` 和 `KolVideo` 里 |
| 39 | `PUT /kol/folders/{id}/video-order`；两个视频列表按 (position, id) 排序；新建视频取最大 position 加 1 |
| 40 | 播放页自己的控件；iPhone 全屏用系统播放器 |
| 41 | 播放页下方的列表，和文件列表共用数据和排序 |
| 42 | `PUT /kol/posts/{id}` 媒体不变：原地更新，id 不变，状态 5，`published_at` 为当前时间；“已隐藏”的帖子也变为“已发布” |
| 43 | 媒体有变的编辑：上传和处理期间 `GET /feed` 和 `POST /saves` 看到的是完整的旧版本，`published_at` 不变；完成后一步换成新版本，`published_at` 更新 |
| 44 | 保留、删除、追加图片，换视频，换媒体类型；文件夹不变 |
| 45 | 编辑失败（文件不合格、转码失败）或超过 24 小时没传完：帖子原样，`KolPost.edit_status` 为 3 |
| 46 | `PUT /kol/posts/{id}/pinned` 置顶多条：`GET /feed?kol_id=` 先是全部置顶帖，后置顶的在上，再是其余帖子按发布时间排；已置顶的再置顶，顺序不变；不带 `kol_id` 的 feed 和 `GET /kol/posts` 的顺序不受置顶影响 |
| 47 | 隐藏置顶帖后不显示，取消隐藏后回到原位；编辑后仍是置顶、位置不变，换了 id 的媒体编辑也一样；删除帖子后，同一个文件夹重新发的帖子不是置顶 |
| 48 | 【推荐】是全部帖子，【关注】只有已关注的 KOL 的帖子，两个都严格按发布时间倒序。每条帖子有头像、名字、名字下面的发布时间（今天 14:30、昨天 14:30、2025/09/10 14:30）、关注按钮、正文、媒体：`GET /feed`、`GET /feed?following=1` |
| 49 | 发现页顶部横排显示已关注的 KOL，后关注的在前，点击进入主页；关注、取关后立即变；一个都没关注时不显示：`GET /follows` |
| 50 | 图片横排，高度固定、保持原始比例，点击全屏浏览。两个例外：只有一张、而且比屏幕宽的，缩到整张放得下，因为旁边没有别的图，横着滑没有意义；极窄的长图至少 44px 宽，否则手指点不中，多出的高度裁掉下面。视频滑到后静音循环播放，点击全屏、有声：`Post.media_sizes`、`video_poster_url` |
| 51 | 【获得资源】打开浮窗：“xxx 给你分享了 n 个视频”、“保存后，即可观看”、横排的视频、【立即保存】：`GET /folders/{id}`、`POST /saves` |
| 52 | 【立即查看】：切到【网盘】，排序变为“最近保存”，刚保存的文件夹高亮；没有置顶的文件夹时它在第一位。重复保存也一样 |
| 53 | 置顶文件夹：排在最前，有底色和【置顶】标识，列表不断开；不限个数，四种排序在置顶的里面同样生效：`PUT` / `DELETE /saves/{id}/pin` |
| 54 | 保存的文件夹有新的可播放视频时，“n 个视频”后面显示红点和“有更新”，打开之后消失：`SavedFolder.has_update` |
| 55 | 打开有更新的文件夹，新视频的标题前有红点，播放页的列表里也有；看完视频回来还在，下次再打开就没有了：`Video.ready_at`、`SavedFolder.seen_at` |
| 56 | 大图和全屏视频里也有【获得资源】，打开同一个浮窗；浮窗打开时视频暂停，关掉后接着播；点【立即查看】后，回到【发现】时大图、视频和主页都已关掉 |
| 57 | KOL 主页：头像右边是名字和粉丝数（满 1 万写成 1.2万、23万，只舍不入），简介下面是关注按钮，然后是帖子，置顶的在前并有【置顶】标识：`GET /kols/{id}`、`GET /feed?kol_id=` |

| 规则测试 | 内容 |
| --- | --- |
| `TestRule_SingleSession` | 新登录让旧凭证返回 401，旧 sid 签发的 m3u8 和密钥返回 `SIGNATURE_INVALID` |
| `TestRule_BanOnHLS` | 封禁后，已签发的 m3u8 和密钥立即返回 `USER_BANNED` |
| `TestRule_DiscoverTokenScope` | `discover_token` 在域名2 上返回 401；在域名1 上只能用于关注和读自己的关注 |
| `TestRule_HostWhitelist` | 域名1 上访问网盘路径返回 404；域名2 上访问 KOL 路径、kol.域名2 上访问网盘路径同样 404 |
| `TestRule_ConditionalUpdate` | 转码中删除视频，转码机收尾时清理已上传的对象 |
| `TestRule_UploadToken` | 凭证篡改、过期、超长、状态不是“上传中”时都被拒 |
| `TestRule_PostComplete` | 多张图片同时完成时，帖子只进入 5 一次 |
| `TestRule_CommitFindsRowChanged` | 转码提交时影响 0 行：记录已删除就删对象，记录已完成就一个不删 |
| `TestRule_SettledJobSurvivesRerun` | 已完成的视频或视频帖被队列再启动一次，对象原样保留 |
| `TestRule_LostCommitAnswerKeepsVideo` | 转码提交已生效但应答丢失，视频保持可播放，对象一个不删 |
| `TestRule_TransientFailureRetriesJob` | 分片上传或提交时出故障，任务留在状态 2，保留原片，不计重跑次数，下次启动完成 |
| `TestRule_UploadFinishSurvivesDatabaseFailure` | 上传收尾时数据库出故障，已收到的文件不丢；续传查询显示已完成；转码机重启后仍能收尾 |
| `TestRule_VideoOrderMustMatchFolder` | 提交的顺序和文件夹当前的视频不一致（缺、多、重复、别的文件夹的）时返回 `INVALID_STATE`，顺序不变 |
| `TestRule_CoverObjectsFollowVideo` | 换封面后旧文件被删；封面处理到一半视频被删，刚存的文件被删；删除视频或文件夹后封面文件被删 |
| `TestRule_EditSwapOnce` | 编辑行的多张图片同时完成，只替换一次；替换前后任何时刻文件夹都恰好挂着一条“已发布”的帖子 |
| `TestRule_NewerEditWins` | 编辑进行中再次编辑：旧编辑行被删，它迟到的上传返回 `NOT_FOUND`，已存的对象被删；最后一张迟到也不会发布旧编辑 |
| `TestRule_DeleteDuringEdit` | 编辑的视频转码中删除帖子：两条记录都不在，转码机收尾时删掉自己存的对象，旧目录和新目录都被清空 |
| `TestRule_SaveDuringSwap` | 保存、两种编辑、替换、置顶、隐藏、删除帖子并发：不死锁（“已知让步”里的两种除外），文件夹始终最多一条帖子，一条帖子最多一个编辑行 |
| `TestRule_EditNeverOverwrites` | 编辑后的每个媒体地址都是此前没出现过的；保留的图片是新目录下的副本 |
| `TestRule_LostSwapAnswer` | 替换已提交但应答丢失：新帖子保持“已发布”，它的对象一个不删 |
| `TestRule_SwapRollsBack` | 替换时编辑行已失败或已删除：旧帖子原样保留 |
| `TestRule_SweepKeepsEditMedia` | 每日清理不删线上帖子和进行中编辑的媒体；删失败的编辑行和被替换的旧帖子的媒体 |
| `TestRule_EditRowInvisible` | 编辑行不出现在 `GET /kol/posts`、`GET /feed`、`GET /kol/folders`；用它的 id 调隐藏、删除、置顶、编辑都返回 `NOT_FOUND` |
| `TestRule_PinnedFeedPaging` | 置顶帖少于一页、正好一页、多于一页，`limit=1`，以及有置顶帖被隐藏时，翻完所有页每条帖子恰好出现一次，顺序和一次取完相同 |
| `TestRule_FollowingFeed` | 【关注】翻完所有页，每条帖子恰好出现一次，严格按时间，不受置顶影响；`following` 的错误取值被拒 |
| `TestRule_FolderPreview` | 没有发布、已隐藏、已删除帖子的文件夹返回 `NOT_FOUND`，已保存的用户仍能看；预览不算打开过 |
| `TestRule_RepeatSaveKeepsPinAndUpdate` | 重复保存只改保存时间，置顶和“有更新”不变；删除后再保存是全新的记录 |
| `TestRule_UpdateMark` | 只有新的可播放视频触发 `has_update`；改名、换封面、调顺序、删除不触发 |
| `TestRule_UpdateMarkWhileOpening` | 正在打开文件夹的那一刻变为可播放的视频，不会漏掉“有更新”（同一秒内的除外，见“已知让步”） |
| `TestRule_PosterHasColoursOfVideo` | 高清视频的封面图和视频第一帧颜色一致 |
| `TestRule_MediaSizesMatchFiles` | `media_sizes` 等于实际存下的文件的宽高：带方向的照片、缩小过的大图、竖拍的视频、像素不是正方形的视频 |
| `TestRule_PublishedPostHasAllSizes` | 多张图片同时完成，发布时每一项都有值；存进 COS 但没写成数据库的图片重新处理后才发布 |

## 开发规范

一句话原则：**契约里没有的东西就不写；要写，就先改契约。**

### 技术栈

- **Go 1.27**，路由只用标准库 `net/http`。
- **MySQL 8.0（阿里云 RDS）**，手写 SQL，不用 ORM。表结构变更用 golang-migrate 管理编号的迁移文件。
- **转码机**：ffmpeg 和 vips，运行在一台 16 核 32G、500GB 数据盘的阿里云机器上，与 API 服务和 RDS 在同一个 VPC。断点续传用 tusd 的 Go 库。
- **存储和分发**：腾讯 COS + CDN，两个桶，不使用任何云媒体处理服务。
- **前端**：Vue 3 + TypeScript + Vite。iPhone 用系统原生 HLS 播放（它没有 hls.js 需要的 MediaSource），其他平台用 hls.js。发现页的大图用 photoswipe：左右滑、双指缩放、双击放大、下拉关闭这几个手势自己写不可靠。Android 壳用 Kotlin，只包含一个 WebView。
- **部署**：GitHub Actions 构建，通过 SSH 发布。
- 配置全部通过环境变量传入，密钥不进代码仓库。

### 目录结构

```
cmd/server/         API 服务：读配置、组装、按域名分路由
cmd/worker/         转码机：tus 上传入口、任务处理、每日清理
cmd/admin/          管理员命令
internal/httpx/     路由白名单、Origin 校验、限流、错误输出、请求日志、分页游标（不碰数据库）
internal/user/      M1 用户、会话、用户鉴权中间件、会员判定和续费
internal/drive/     M2 保存、M3 播放（/play、m3u8、密钥）
internal/kol/       M4 KOL 后台
internal/discover/  M5 发现页、关注
internal/posts/     编辑行替换旧帖子的事务（API 服务和转码机共用）
internal/sign/      子密钥派生和各类签名
internal/media/     路径推导、内容密钥的加解密
internal/transcode/ ffmpeg 和 vips 调用、队列、COS 上传
web/shell/          外壳网页（Vue 3 + TypeScript + Vite），部署到 https://域名2/
web/kol/            KOL 后台网页（Vue 3 + TypeScript + Vite），部署到 https://kol.域名2/
web/discover/       发现网页（Vue 3 + TypeScript + Vite），部署到 https://域名1/，显示在外壳的 iframe 里
migrations/         0001_users.up.sql ...（golang-migrate 命名；只写 up，回滚靠新迁移）
docs/contract.md    本契约的定稿副本，和代码一起提交
```

每个模块里只有 `handler.go`（解析请求、调用业务、输出响应）和 `store.go`（SQL）两类文件。纯计算的逻辑写成不碰数据库的普通函数。例外有两个：`internal/transcode` 按职责分成上传入口、队列、外部工具调用、沙箱和清理几个文件；`internal/posts` 只有一个 `replace.go`，因为那个事务两个进程都要执行。

### 配置

全部通过环境变量传入，详细说明见 README。

| 进程 | 变量 |
| --- | --- |
| API 服务 | `MYSQL_DSN`, `DRIVE_HOST`, `DISCOVER_HOST`, `STATIC_HOST`, `CDN_HOST`, `CDN_AUTH_KEY`, `SIGN_MASTER_KEY`, `CONTENT_MASTER_KEY`, `COS_VIDEO_BUCKET`, `COS_PUBLIC_BUCKET`, `COS_SECRET_ID`, `COS_SECRET_KEY` |
| 转码机 | `MYSQL_DSN`, `DRIVE_HOST`, `UPLOAD_SIGN_KEY`, `POST_DIR_SIGN_KEY`, `CONTENT_MASTER_KEY`, `COS_VIDEO_BUCKET`, `COS_PUBLIC_BUCKET`, `COS_SECRET_ID`, `COS_SECRET_KEY`, `ORPHAN_DELETE` |

外壳和发现网页在构建时要知道对方的地址：`web/shell` 用 `VITE_DISCOVER_URL`（`https://域名1/`），`web/discover` 用 `VITE_SHELL_ORIGIN`（`https://域名2`）。

API 服务只用 COS 凭证删除已删视频的分片和封面、已删或被替换的帖子的媒体，以及在编辑帖子时把保留的图片复制到新目录。转码机只拿 `upload` 和 `post-dir` 两把子密钥，由运维在 API 服务器上派生后填入。

### 命名

| 对象 | 规则 | 例子 |
| --- | --- | --- |
| 表 | 复数，snake\_case | `user_saves` |
| 字段和 JSON | snake\_case；时间字段以 `_at` 结尾 | `member_expires_at` |
| URL | 小写复数名词，动作用 HTTP 方法表达 | `DELETE /saves/{folder_id}` |
| 错误码 | 大写 snake\_case | `NOT_SAVABLE` |
| 测试 | `TestAC编号_行为` 或 `TestRule_名称`；外壳网页和发现网页的端到端测试是 `AC编号_行为` 或 `Rule_名称` | `TestAC07_RepeatedSaveMovesToTop` |

### 错误处理与日志

- 全局只有一个错误类型 `AppError{Code, Status, Message, Field}`（`Field` 只用于 `INVALID_ARGUMENT` 的 `error.field`），由一个地方统一转成 HTTP 响应。其他错误一律按 `INTERNAL` 处理，完整信息只写日志。
- 跨表的写操作必须放在一个事务里。不吃掉错误；唯一的例外是对象存储的异步删除。
- 每个请求输出一行 JSON 日志：`request_id, user_id 或 kol_id, method, path, status, 耗时`。**path 不带查询串**，因为里面有签名。绝不记录凭证、恢复码、密码和密钥。

### 测试

- 集成测试用真实的 MySQL（Docker 里运行），不 mock 数据库。
- 单元测试只覆盖纯函数：会员天数、续费规则、恢复码规范化、游标、签名、状态流转。
- 外壳网页和发现网页用 Playwright 做端到端测试：在无头 Chromium 里打开正式构建的网页，接口用内存里的替身；网盘的视频用真的加密 HLS，发现页的用真的 mp4。iPhone 的系统播放器测不了，留给 T9 真机。
- 时间通过一个可注入的时钟获取。这是“只有一个实现就不写接口”这条规则的唯一例外，因为“6 小时后失效”必须能被测试。
- 测试不通过就不能合并。禁止通过跳过或删除测试让流水线变绿。

### 提交

- 格式为 `类型(模块): 一句话`，类型只有 feat、fix、refactor、test、docs、chore 六种。一次提交只做一件事。
- 修改契约单独提交，写成 `docs(contract): v1.3 加上 xxx`，并且必须在实现它的代码之前提交。

### “简洁”的具体含义

1. 只有一个实现的东西，不写接口（interface）；只有一个取值的东西，不做成配置项。例外有两个：可注入的时钟，以及对象存储 `media.Bucket`，因为测试连不上腾讯 COS，要用内存替身。
2. 同样的代码出现第三次才抽象。
3. 一个函数只做一件事，超过 50 行就要检查是不是做了两件事。
4. 不为“将来可能用得上”加字段、参数或接口。
5. 不留死代码，不留注释掉的代码。注释只写“为什么”。
6. 引入第三方依赖，必须在提交说明里写一句理由。

### 性能

视频流量走 CDN，上传传到转码机，API 服务只处理小的 JSON 请求。按 DAU 5 万估算，高峰约 100 QPS。

1. 接口 p95 延迟小于 200ms。
2. 上线前压测到 500 QPS，压测时仍要满足第 1 条。
3. 每条 SQL 都要用 EXPLAIN 检查，不允许全表扫描。分页只用游标。已知两处要额外排序。一处是【关注】：每一页都要把已关注的 KOL 的全部帖子在索引里排一次，4 万条帖子、关注了全部 KOL 时约 40 毫秒，关注得少就更快。另一处：`GET /kol/posts` 按 COALESCE(published\_at, created\_at) 排序，用 `(kol_id, ...)` 索引定位后，要对这一个 KOL 的帖子再排一次序。单个 KOL 的帖子量很小，可以接受。
4. 列表接口不允许 N+1 查询，关联数据批量查询。
5. 在指标真的不达标之前，不加缓存层。
