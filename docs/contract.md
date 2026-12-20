# 牛牛网盘 数据模型与接口契约 v1.1

Dec 20, 2026 · @Niubility

## 状态与待确认项

**契约 v1.1（在 v1 重写版基础上的工程修订，见“版本记录”）。** 这一版经过 Fable 两轮审查后整体重写，全文只有一个版本的事实，没有“后文优先”这类规则。唯一没写完的是“HLS 参数”一节，要等实测 T9 后写入。这一节只影响转码参数和 CDN 签名这两个函数，T9 必须在 M3 播放模块做集成验收之前完成。

契约里没写的接口、字段和行为，一律视为不存在。任何改动都必须先提契约变更，版本号依次升为 v1.1、v1.2。

### 版本记录

| 版本 | 改动 | 原因 |
| --- | --- | --- |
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
| A | 发现页 iframe 只拿“只能关注/取关”的 `discover_token`，不拿恢复码或登录凭证 | 已定 |
| B | 封禁立即生效：所有接口包括 m3u8 和密钥接口都检查封禁 | 已定 |
| C | 恢复码与登录凭证分离，一次只允许一台设备在线 | 已定 |
| D | `/me` 返回 `id`，页面在 T7 上线前不显示 | 已定 |
| E | 删除 `users.last_active_at` 和帖子状态 4 | 已定 |
| N4 | 登录状态绑进播放签名：被踢下线的设备不能再开始新的播放 | 按推荐写入，待你确认 |
| N6 | 增加管理员命令 `admin user reset-recovery` | 按推荐写入，待你确认 |

## 架构与视频链路

### 域名与入口

| 入口 | 域名 | 路径 | 调用方 | 鉴权 |
| --- | --- | --- | --- | --- |
| 网盘 | 域名2（阿里云） | `/api/v1/` | 外壳 H5 | 登录凭证 |
| HLS | 域名2 | `/api/v1/hls/` | 任何播放器 | URL 签名 |
| KOL 后台 | 域名2 | `/api/v1/kol/` | KOL 后台网页 | KOL 凭证 |
| 发现 | 域名1（阿里云） | `/api/v1/` | iframe 里的发现页 | 公开，或 `discover_token` |
| 上传 | upload.域名2（转码机） | `/files/`（tus 协议） | KOL 后台网页 | 上传凭证 |
| 付费视频分片 | 域名3（腾讯 CDN，私有桶） | `videos/` | 播放器 | CDN A 型签名 |
| 公开媒体 | static.域名1（腾讯 CDN，公开桶） | `posts/`、`kols/` | 发现页、KOL 后台 | 无 |

- 域名1 和域名2 由同一台服务器上的同一个 Go 程序提供（API 服务，只部署一个实例）。转码机是同一份代码的另一个启动入口，直连同一个数据库，两者之间没有内部接口。
- **每个域名都有显式的路由白名单，不在名单里的路径一律返回 404。** 例如在域名1 上访问 `/saves`、`/me`、`/play` 必须得到 404。

### 付费视频链路（方案 B）

1. KOL 的浏览器用 tus 协议把原片断点续传到转码机。
2. 转码机用 ffmpeg 转成 HLS，并用这个视频独有的随机密钥做 AES-128 加密。
3. 转码机把密文分片上传到腾讯 COS 私有桶，把密钥（用主密钥加密后）和分片列表写进数据库，然后删除本地的原片和明文。
4. 用户点击播放时调 `/play`。服务器判定权限后，返回一个由域名2 动态生成的 m3u8 地址。
5. m3u8 里每个分片都是域名3 上带 CDN 签名的地址，密钥地址指向域名2，同样带签名。
6. 非会员拿到的 m3u8 只列出前 10 秒的分片。

云厂商只接触密文和公开内容。**内容审核必须由我们在加密前自己完成（风险 R5）。**

具体的 HLS 参数和 CDN 签名规则由实测 T9 确定，见文末“HLS 参数”一节。T9 必须在 M3 播放模块做集成验收之前完成。

## 全局约定

### 四种凭证

| 凭证 | 格式 | 数据库存什么 | 用途 |
| --- | --- | --- | --- |
| 恢复码 | 10 字节随机数，编成 16 位 Crockford Base32，展示时每 4 位一组，例如 `7K3Q-M9XD-2HTW-B4NP` | `users.recovery_hash = SHA-256(规范化后的恢复码)` | 只用于 `POST /sessions` 登录。永久不变，只有管理员能重置 |
| 登录凭证 | 32 字节随机数，base64url 编码 | `users.session_hash = SHA-256(凭证)` | 网盘接口的 `Authorization: Bearer`。每次登录都会覆盖，所以同一时刻只有一台设备在线 |
| discover\_token | `uid.签名`，签名用途为 `discover`，见“签名” | 不存 | 只用于发现域名上的关注和取关 |
| KOL 凭证 | 32 字节随机数，base64url 编码 | `kols.token_hash` | KOL 后台。重新登录或重置密码后失效，没有过期时间 |

- 恢复码的规范化：转成大写，去掉空格和 `-`，把 I、L 当成 1，把 O 当成 0。
- 为什么用 SHA-256 而不用 bcrypt：恢复码和凭证都是高熵随机数，不可能被暴力猜中；用 bcrypt 就没法按哈希值建索引查用户。
- 所有随机数一律用 `crypto/rand` 生成。所有签名和哈希的比较一律用常数时间比较。

### 请求处理顺序（中间件）

1. 按域名做路由白名单，不在名单里的返回 404。
2. **Origin 校验**，只用于域名2 上 `/api/v1/hls/` 以外的路径：带了 Origin 请求头且它不是 `https://域名2` 时，返回 `403 FORBIDDEN_ORIGIN`（第 26 条）。网盘接口不返回 CORS 头。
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
| 每个 IP 产生的 401（包括 `POST /sessions` 失败） | 30 次/分钟 | 这个窗口内，该 IP 的 `POST /sessions` 和所有带无效凭证的请求都返回 `429 RATE_LIMITED`；带有效凭证的请求不受影响 |
| 每个 IP 创建用户 | 200 次/分钟 | `POST /users` 返回 429 |
| 每个“KOL 账号 + IP”的登录失败 | 5 次/10 分钟 | 该组合的登录返回 429。账号不存在时也做一次 bcrypt 运算，使响应时间一致 |

### 时间和 ID

- 只信任服务器时间。数据库连接串带 `loc=UTC`，会话时区为 `+00:00`。接口返回 ISO 8601 的 UTC 时间，例如 `2026-12-20T15:00:00Z`。“N 天”按 N × 24 小时计算。
- 所有 ID 都是 BIGINT 自增，接口里按字符串返回，因为 JavaScript 处理超过 2^53 的整数会丢失精度。

### 响应和错误

成功时返回 HTTP 2xx，响应体直接就是数据。失败时返回 `{"error": {"code": "...", "message": "..."}}`，前端只按 `code` 判断。

| code | HTTP | 含义 |
| --- | --- | --- |
| `INVALID_ARGUMENT` | 400 | 参数不合法，`error.field` 指出是哪个字段 |
| `UNAUTHENTICATED` | 401 | 凭证缺失或无效，或者恢复码错误 |
| `KOL_LOGIN_FAILED` | 401 | KOL 账号或密码错误 |
| `USER_BANNED` | 403 | 账号不可用 |
| `FORBIDDEN_ORIGIN` | 403 | 网盘接口收到了来自其他域名的请求 |
| `SIGNATURE_INVALID` | 403 | HLS 或上传的签名无效或已过期，或者登录状态已变（被踢下线） |
| `NOT_FOUND` | 404 | 资源不存在，或者你无权访问。两者故意不区分，避免被借机探测 |
| `NOT_SAVABLE` | 409 | 帖子不在“已发布”状态，不能保存 |
| `FOLDER_HAS_POST` | 409 | 文件夹已挂了帖子，不能再发帖，也不能删除 |
| `INVALID_STATE` | 409 | 当前状态不允许这个操作 |
| `MEDIA_INVALID` | 413 / 415 / 422 | 只由转码机的 tus 入口返回：文件超过大小上限（413）、格式不在白名单里（415）、处理失败（422） |
| `RATE_LIMITED` | 429 | 请求太频繁 |
| `INTERNAL` | 500 | 服务端错误，详细原因只写进日志 |

### 分页

所有列表接口用同一种游标分页：`?cursor=<上一页的 next_cursor>&limit=20`。`limit` 不传时为 20，超过 50 按 50 处理，小于 1 或者不是数字时返回 `INVALID_ARGUMENT`。响应为 `{"items": [...], "next_cursor": "..." | null}`。游标是不透明字符串，前端不能解析。不用页码，是因为新帖子不断插到最前面，翻页时会重复或漏掉。

| 列表 | 排序 | 游标内容 |
| --- | --- | --- |
| `GET /feed` | published\_at 倒序，id 倒序 | (published\_at, id) |
| `GET /saves` | 保存时间倒序 | (created\_at, folder\_id) |
| `GET /saves/{id}/videos`、`GET /kol/folders/{id}/videos` | id 升序 | id |
| `GET /kol/folders`、`GET /kol/posts` | id 倒序 | id |

### 签名

所有签名使用同一个公式：`base64url(HMAC-SHA256(子密钥, 字段1|字段2|...))`。子密钥由环境变量里的签名主密钥按用途派生：`HKDF-SHA256(签名主密钥, info=用途)`。API 服务持有全部子密钥。**转码机只持有 `upload` 和 `post-dir` 两把**，这样转码机被攻破，也伪造不了播放链接或 `discover_token`。

| 用途 | 字段 | 说明 |
| --- | --- | --- |
| `m3u8` | video\_id, mode, uid, sid, exp | `sid` 是该用户当前 `session_hash` 的前 8 字节（十六进制） |
| `key` | video\_id, uid, sid, exp | 同上 |
| `upload` | kind（video / post / avatar）, target\_id, slot, max\_bytes, exp | `slot` 是第几个文件，从 0 开始；视频和头像固定为 0 |
| `discover` | uid | `discover_token = uid + "." + 签名` |
| `post-dir` | post\_id | 唯一的例外：取签名结果的前 16 位十六进制，用作公开目录名 |

上传凭证 `Upload.token` 的格式为 `base64url(JSON{kind, target_id, slot, max_bytes, exp}) + "." + 签名`。转码机先验签，再从 JSON 里读出这些字段。

### 对象存储路径

所有路径都由 ID 推导，数据库不存路径。

| 内容 | 位置 | 访问方式 |
| --- | --- | --- |
| 上传的原文件 | 转码机本地磁盘，处理完就删 | 不对外 |
| 付费视频分片 | 私有桶 `videos/{id}/{n}.ts`（AES-128 密文） | 域名3，逐个分片签名 |
| 帖子图片 | 公开桶 `posts/{id}-{post-dir}/img/{n}.webp` | static.域名1 |
| 帖子视频 | 公开桶 `posts/{id}-{post-dir}/video.mp4`（faststart） | static.域名1 |
| KOL 头像 | 公开桶 `kols/{id}/{avatar_key}.webp` | static.域名1 |

帖子目录名带上签名，外人就无法通过递增 ID 猜到还在处理中或已经隐藏的帖子的文件。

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
| account | VARCHAR(64) | UNIQUE，NOT NULL | 登录账号 |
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
| folder\_id | BIGINT UNSIGNED | NOT NULL，INDEX(folder\_id, id) |  |
| title | VARCHAR(128) | NOT NULL | 默认是上传时的文件名 |
| status | TINYINT | NOT NULL，INDEX | 1 上传中，2 转码中，3 可播放，4 失败 |
| size\_bytes | BIGINT UNSIGNED | NOT NULL | 原文件大小，上限 4GB |
| duration\_sec | INT UNSIGNED | NULL | 转码完成后写入 |
| enc\_key | VARBINARY(64) | NULL | 格式为：1 字节主密钥版本 + 12 字节 nonce + AES-256-GCM 密文和校验值，AAD 为 video\_id |
| playlist | MEDIUMTEXT | NULL | ffmpeg 输出的分片列表，发放 m3u8 时在它的基础上改写。列表查询一律不读这个字段 |
| created\_at | DATETIME | NOT NULL |  |

用户端只能看到 `status = 3` 的视频，文件夹内按 id 升序排列。

### posts：帖子

为什么和文件夹分成两张表：文件夹在发帖之前就已存在，帖子有自己的媒体和展示状态。

| 字段 | 类型 | 约束 | 说明 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | PK，自增 |  |
| kol\_id | BIGINT UNSIGNED | NOT NULL |  |
| folder\_id | BIGINT UNSIGNED | UNIQUE，NOT NULL | 在数据库层面保证一对一 |
| text | VARCHAR(2000) | NOT NULL |  |
| media\_type | TINYINT | NOT NULL | 0 纯文字，1 图片，2 视频 |
| media\_count | TINYINT | NOT NULL | 图片 1–9 张，视频 1 个，纯文字 0 |
| status | TINYINT | NOT NULL | 1 上传中，2 处理中，3 失败，5 已发布，6 已隐藏（4 预留给 alpha 2.0 的人工审核） |
| published\_at | DATETIME | NULL | 第一次进入“已发布”的时间 |
| created\_at | DATETIME | NOT NULL |  |

索引：`(status, published_at, id)` 供发现页使用；`(kol_id, status, published_at, id)` 供 KOL 主页和 KOL 后台使用。

| 状态 | 发现页可见 | 可被保存 |
| --- | --- | --- |
| 1 上传中、2 处理中、3 失败 | 否 | 否 |
| 5 已发布 | 是 | 是 |
| 6 已隐藏 | 否 | 否 |

已经保存过的用户不受帖子状态影响，因为他们通过 user\_saves 访问文件夹，不经过帖子（第 9 条）。

### user\_saves：用户保存的文件夹

为什么需要：这张表就是用户的【文件】tab。它只存引用，不存副本，所以 KOL 的新增、删除和改名都会直接反映给用户（第 6、10、11 条）。

| 字段 | 类型 | 约束 |
| --- | --- | --- |
| user\_id | BIGINT UNSIGNED | PK(user\_id, folder\_id) |
| folder\_id | BIGINT UNSIGNED | INDEX(folder\_id) |
| created\_at | DATETIME | NOT NULL，INDEX(user\_id, created\_at, folder\_id) |

### 数据规则

1. **不建计数字段。** 粉丝数用 COUNT 实时计算。DAU 5 万以下，有索引的 COUNT 只需几毫秒，而计数字段一定会和真实数据对不上。
2. **硬删除，不软删除。** 删除的数据没有任何读取场景，软删除只会让每条查询都多一个过滤条件。
3. **删除时的级联：** 删除文件夹时，有帖子就拒绝（D1）；没有帖子就在一个事务里删除它的所有视频和 user\_saves 记录。删除帖子只删帖子，不影响文件夹和已保存的用户。数据库不建外键，由应用层在事务里保证。
4. **对象存储的文件在事务提交后异步删除。** 删除失败只记日志，由每日清理任务兜底。

## 上传与处理

### 上传凭证

API 服务签发上传凭证 `Upload`：`{"url": "https://upload.域名2/files/", "token": "...", "max_bytes": ..., "expires_at": "..."}`，24 小时内有效。

| 文件 | 上限 | 格式白名单 |
| --- | --- | --- |
| 文件夹视频 | 4GB | mp4、mov、mkv、webm |
| 帖子视频 | 50MB | 同上 |
| 帖子图片 | 每张 20MB，不超过 5000 万像素 | jpg、png、webp、heic |
| KOL 头像 | 2MB | 同上 |

### tus 规则

- 凭证放在 `Upload-Metadata` 的 `token` 里。创建、续传（PATCH）、查询（HEAD）都要校验凭证。
- 禁止“延迟声明长度”。`Upload-Length` 超过 `max_bytes` 时返回 413。
- 创建上传和上传完成时，都要查库确认目标仍然存在，并且处于“上传中”。头像例外，只校验 KOL 是否存在。
- 帖子的同一个 slot 再次上传时，覆盖之前的文件。
- CORS 只允许 `https://域名2`，暴露 `Location`、`Upload-Offset`、`Upload-Length`、`Tus-Resumable` 这几个响应头。
- 未完成的上传残片 24 小时后清理。

### 各类文件的处理和状态流转

| 对象 | 状态流转 | 处理方式 |
| --- | --- | --- |
| 文件夹视频 | 1 →（上传完成）2 →（转码成功）3，或 →（失败）4 | 上传完成后进队列，由 ffmpeg 转成加密 HLS |
| 视频帖 | 1 →（上传完成）2 →（转码成功）5，或 →（失败）3 | 上传完成后进队列，由 ffmpeg 转成 faststart 的 mp4（公开，不加密） |
| 图片帖 | 1 → 5，或 1 → 3 | 每张图片上传完成后立即同步转成 webp。任何一张失败，帖子直接变为 3 |
| 纯文字帖 | 创建时就是 5 | 无 |
| 头像 | 无状态 | 上传完成后同步转成 webp。成功就更新 `avatar_key`；失败就由 tus 返回 422，头像不变 |

**图片帖什么时候算“传齐”：** 每处理完一张图片，转码机就在一个事务里执行 `SELECT ... FROM posts WHERE id=? FOR UPDATE`，然后列出 COS 里该帖子 `img/` 目录下的文件数。文件数等于 `media_count` 就把状态改为 5。用 COS 计数，而不是在数据库里存计数，是因为 COS 里的文件本身就是事实。加行锁，是为了避免多张图片同时完成时互相抢。

### 队列、重跑和清理

- 队列就是数据库里状态为 2 的视频和视频帖。转码机只运行一个实例，ffmpeg 最多同时跑 2 个任务。图片和头像同步处理，不占视频队列。
- 转码机重启后重新处理状态为 2 的记录。如果本地原片已经不在，直接标记失败。每个任务的重跑次数记在本地文件里，超过 2 次就标记失败，这样一个能让转码机崩溃的文件，不会导致无限重启。
- 失败不自动重试，KOL 只能删除后重新上传。
- **每日清理任务**由转码机进程在每天 04:00（北京时间）执行：
  1. 删除超过 24 小时的 tus 残片。
  2. “上传中”超过 24 小时的记录改为失败。
  3. 清理孤儿对象：按前缀遍历 COS，把没有对应数据库记录的对象删掉。为了防止一个 bug 删光付费视频，只删创建超过 24 小时的对象；单次最多删 1000 个，超出就中止并打告警日志；上线后的头两周只打日志、不真删。

### 并发规则

1. 转码机所有的状态写入都用条件更新，例如 `UPDATE videos SET status=3 ... WHERE id=? AND status=2`。影响 0 行，说明记录已被删除或状态已变，这时转码机删掉自己刚上传的对象。
2. 删除文件夹、创建视频、发帖，这三类事务的第一步都是 `SELECT ... FROM folders WHERE id=? FOR UPDATE`。保存操作用 `FOR SHARE`。
3. `admin user extend` 用一条 UPDATE 完成：`member_expires_at = GREATEST(COALESCE(member_expires_at, UTC_TIMESTAMP()), UTC_TIMESTAMP()) + INTERVAL N DAY`。

### 转码机安全

1. 先用 ffprobe 检查文件，格式不在白名单里就返回 415。
2. 视频用 ffmpeg，必须加 `-protocol_whitelist file,crypto`。图片用 `vips` 命令行（依赖 libheif 和 libwebp）。
3. ffmpeg 和 vips 都以一个独立的低权限系统用户运行，传入空的环境变量，不继承任何密钥。
4. 硬性限制：视频时长不超过 4 小时；单个任务超过 3 小时即终止并标记失败；图片不超过 5000 万像素。
5. 转码机使用单独的数据库账号，只授予 videos、posts、kols 三张表的 SELECT 和 UPDATE 权限。

## 接口契约 v1

一共 30 个 HTTP 接口，外加一个转码机上传入口（tus）、三条 postMessage 消息和一组管理员命令。每个接口只列特有的错误码。

### 公共对象

| 名称 | 字段 |
| --- | --- |
| `Me` | `id`, `is_member`, `member_expires_at`（可为 null）, `member_days_left`（非会员为 0，会员为剩余时间向上取整的天数）, `discover_token` |
| `KolBrief` | `id`, `name`, `avatar_url` |
| `Post` | `id`, `kol: KolBrief`, `text`, `media_type`, `image_urls[]`, `video_url`（可为 null）, `folder: {id, name}`, `published_at` |
| `SavedFolder` | `folder_id`, `name`, `kol: KolBrief`, `saved_at` |
| `Video` | `id`, `title`, `duration_sec` |
| `KolVideo` | `Video` 的全部字段，加上 `status`, `size_bytes`, `created_at` |
| `KolPost` | `Post` 的全部字段，加上 `status` |
| `Upload` | `url`, `token`, `max_bytes`, `expires_at` |

### M1 用户（域名2）

| 接口 | 鉴权 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- | --- |
| `POST /api/v1/users` | 无 | 无 | `201 {recovery_code, session_token, me: Me}` |  |
| `POST /api/v1/sessions` | 无 | `{recovery_code}` | `{session_token, me: Me}` | `UNAUTHENTICATED`, `USER_BANNED` |
| `GET /api/v1/me` | 登录凭证 | 无 | `Me` |  |

- **首次打开：** 本地没有凭证时调 `POST /users`，把恢复码和登录凭证都存在本地。【我的】页面展示本地存的恢复码（第 3 条）。
- **切换用户：** 前端必须先二次确认，并提示“请先抄下当前恢复码，否则将无法回到当前账号”。确认后调 `POST /sessions`，成功才替换本地的恢复码和凭证，失败则保持不变（第 4 条）。成功后外壳要重新向 iframe 发送 `auth`。
- **被踢下线：** 本地有凭证但收到 401 时，前端提示“账号已在其他设备登录”，并提供“重新登录”按钮，点击后用本地恢复码调 `POST /sessions`。**前端绝不能自动新建用户**，否则用户会在不知情的情况下丢失会员。

### M2 保存（域名2）

| 接口 | 鉴权 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- | --- |
| `POST /api/v1/saves` | 登录凭证 | `{folder_id}` | `{folder_id, already_saved}` | `NOT_FOUND`, `NOT_SAVABLE` |
| `GET /api/v1/saves` | 登录凭证 | 分页 | `SavedFolder[]` |  |
| `DELETE /api/v1/saves/{folder_id}` | 登录凭证 | 无 | `204`；记录不存在也返回 204 |  |
| `GET /api/v1/saves/{folder_id}/videos` | 登录凭证 | 分页 | `Video[]`，只含可播放的 | `NOT_FOUND`（没保存过） |

- 先判断是否已保存：已保存就直接返回 `already_saved: true`，外壳据此显示“已保存”（第 7 条）。这一步在帖子状态检查之前，所以帖子隐藏后，已保存的用户再点保存，仍然得到“已保存”。
- 没保存过时，文件夹的帖子必须是“已发布”，否则返回 `NOT_SAVABLE`（第 9 条）。

### M3 播放（域名2）

| 接口 | 鉴权 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- | --- |
| `GET /api/v1/videos/{id}/play` | 登录凭证 | 无 | `{mode: "full" \| "preview", url, expires_at}` | `NOT_FOUND` |
| `GET /api/v1/hls/{id}.m3u8?mode&uid&sid&exp&sig` | URL 签名 | 无 | m3u8 文本 | `SIGNATURE_INVALID`, `USER_BANNED`, `NOT_FOUND` |
| `GET /api/v1/hls/{id}.key?uid&sid&exp&sig` | URL 签名 | 无 | 16 字节密钥 | `SIGNATURE_INVALID`, `USER_BANNED`, `NOT_FOUND` |

**`/play` 的判定顺序：**

1. 封禁检查，已由中间件完成。
2. 视频必须存在，并且状态是“可播放”。
3. 用户必须保存了这个视频所在的文件夹，否则返回 `NOT_FOUND`。这样做是为了防止会员遍历自增 ID，看到所有文件夹的视频。
4. 会员得到 `mode=full`，非会员得到 `mode=preview`。`url` 是带签名的 m3u8 地址，6 小时后失效，`expires_at` 就是失效时间。

**m3u8 和密钥接口的校验：**

1. 校验签名和过期时间。
2. 按 uid 做一次主键查询：用户被封禁就返回 `USER_BANNED`（B）；`sid` 和当前 `session_hash` 的前 8 字节不一致，就返回 `SIGNATURE_INVALID`（N4，被踢下线的设备不能再开始新的播放）。
3. 视频不存在或已删除时返回 `NOT_FOUND`。
4. 这里不重新判定会员身份，从而保证 6 小时的宽限。

**m3u8 的生成：** 以 `playlist` 为基础，插入一行 `#EXT-X-KEY:METHOD=AES-128,URI="<带签名的密钥地址>"`，并把每个分片改写为域名3 上带 CDN 签名的绝对地址。`mode=preview` 时，分片累计时长一达到 10 秒就停止，并加上 `#EXT-X-ENDLIST`。

以上三个接口都返回 `Cache-Control: no-store`。会员状态每次都从数据库实时读取，所以后台改了到期时间后，下一次播放就按新状态判定（第 15 条）。

### M5 发现（域名1）

| 接口 | 鉴权 | 请求 | 响应 | 特有错误 |
| --- | --- | --- | --- | --- |
| `GET /api/v1/feed` | 无 | 分页，可选 `kol_id` | `Post[]`，只含“已发布” |  |
| `GET /api/v1/kols/{id}` | 可选 `discover_token` | 无 | `{id, name, avatar_url, bio, fans, followed}` | `NOT_FOUND` |
| `PUT /api/v1/kols/{id}/follow` | `discover_token` | 无 | `204`，重复关注也返回 204 | `NOT_FOUND`, `USER_BANNED` |
| `DELETE /api/v1/kols/{id}/follow` | `discover_token` | 无 | `204` | `USER_BANNED` |

- `fans = fans_base + 关注人数`。
- `discover_token` 校验签名后，还要按 uid 查一次封禁状态（第 5 条）。可选鉴权的接口，遇到无效或已封禁的令牌时按匿名处理，`followed` 返回 false。
- KOL 主页的帖子列表复用 `GET /feed?kol_id=`。

### postMessage 协议（外壳 ↔ 发现页 iframe）

| 方向 | 消息 | 接收方必须做的校验 |
| --- | --- | --- |
| iframe → 外壳 | `{type: "ready"}` | `event.origin` 等于 `https://域名1`，并且 `event.source` 是这个 iframe 的 window |
| 外壳 → iframe | `{type: "auth", discover_token}` | 发送时 `targetOrigin` 指定为 `https://域名1`，绝不能用 `*`；iframe 只接受来自 `https://域名2` 的消息 |
| iframe → 外壳 | `{type: "save", folder_id}` | 与 ready 相同；校验不通过就直接忽略（第 25 条） |

收到 save 消息后，外壳调用 `POST /saves`，自己负责“保存中、成功、已保存、失败”的浮层，结果不回传给 iframe。iframe 只隐藏、不销毁，所以切回【发现】时页面位置不变（第 24 条）。

### M4 KOL 后台（域名2，除登录外都需要 KOL 凭证）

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
| `GET /api/v1/kol/posts` | 分页 | `KolPost[]`，包含所有状态 |  |
| `POST /api/v1/kol/posts` | `{folder_id, text, media_type, media_count}` | `201 {post: KolPost, uploads: Upload[]}` | `NOT_FOUND`, `FOLDER_HAS_POST`, `INVALID_ARGUMENT` |
| `PUT /api/v1/kol/posts/{id}/hidden` | `{hidden: true \| false}` | `KolPost` | `NOT_FOUND`, `INVALID_STATE`（只能在 5 和 6 之间切换） |
| `DELETE /api/v1/kol/posts/{id}` | 无 | `204` | `NOT_FOUND` |

**参数校验：**

- 所有名称、标题、正文先去掉首尾空白再校验。名称和标题不能为空。纯文字帖的正文不能为空；带媒体的帖子正文可以为空。
- `media_type=0` 时 `media_count` 必须为 0；`media_type=1` 时必须为 1–9；`media_type=2` 时必须为 1（第 20、21 条）。
- 文件夹视频 `size_bytes` 超过 4GB 时返回 `INVALID_ARGUMENT`。
- 空文件夹允许发帖，视频可以后续再补。

### 管理员命令（在服务器上执行，不对外暴露）

| 命令 | 作用 |
| --- | --- |
| `admin kol create --account --name --fans-base` | 创建 KOL，密码从标准输入读取 |
| `admin kol set --id [--password] [--fans-base]` | 重置密码（同时让当前登录失效，密码从标准输入读取），或修改冷启动粉丝数 |
| `admin user extend --id --days N` | 到期时间 = max(当前时间, 原到期时间) + N 天，用一条 UPDATE 完成。将来支付模块调用的是同一个函数 |
| `admin user set-expiry --id --at <时间>` | 直接设置到期时间，用于纠错 |
| `admin user ban --id` / `unban --id` | 封禁或解封 |
| `admin user reset-recovery --id` | 生成新恢复码并只打印这一次，同时清空 `session_hash`，所有设备下线（N6） |

### 已知让步

| 让步 | 为什么接受 |
| --- | --- |
| 恢复码可以被多人轮流使用，只是同一时刻只有一台设备在线 | 彻底防共享需要绑定设备，已被否决 |
| 被踢下线的设备，正在播放的这一次会播完，之后无法开始新的播放 | AES-128 只在开始播放时取一次密钥，播放途中的设备无法拦截 |
| 非会员也能拿到视频密钥 | 预览和完整版是同一套分片；只有拿到全部分片的人才能解密，本方案防的是云厂商，不是盗版 |
| 不足 10 秒的视频，非会员能看到全片 | 不值得为此单独处理 |
| 帖子隐藏后公开文件不删除，已经拿到链接的人仍可访问 | 隐藏可以撤销，删文件就撤销不了了 |
| `discover_token` 不过期、不能吊销 | 权限只有关注，并且每次都检查封禁 |
| KOL 凭证没有过期时间 | 重新登录或重置密码就会失效 |

## HLS 参数（待 T9 实测后写入）

已确定的部分：

- 编码统一转为 H.264 + AAC，单一清晰度（暂定 1080p，码率待定）。
- 每 2 秒强制一个关键帧，保证分片等长。
- 不写 IV，由分片序号推导，`MEDIA-SEQUENCE` 从 0 开始。

待实测确定：

- 完整的 ffmpeg 命令行。
- CDN A 型鉴权的有效期和签名时间戳的关系。
- “缓存时忽略查询参数”的设置。

这一节只影响转码参数和 CDN 签名这两个函数，不改变任何接口和表结构。

## 验收标准映射

每条验收标准至少对应一个集成测试，测试名为 `TestAC编号_行为`。本契约里的安全和并发规则，也要有对应的 `TestRule_*` 测试。**两类测试都是合并代码的前提。**

| # | 实现位置 |
| --- | --- |
| 1 | `POST /users` |
| 2 | 前端把恢复码和凭证持久化到本地 |
| 3 | 前端展示本地存的恢复码 |
| 4 | `POST /sessions`，失败时本地不变 |
| 5 | 中间件封禁检查；HLS 和关注接口按 uid 查封禁 |
| 6 | `user_saves` 只存引用，实时联查文件夹名 |
| 7 | 主键 (user\_id, folder\_id) + `already_saved` |
| 8 | `DELETE /saves/{folder_id}` |
| 9 | 保存时检查帖子状态；已保存的用户访问时不检查 |
| 10 | `GET /saves/{id}/videos` 实时查询 |
| 11 | 硬删除 + 级联 |
| 12 | `Me.is_member` / `member_days_left`，用服务器时间计算 |
| 13 | `/play` → `mode=full`；m3u8、密钥、分片签名 6 小时；`/hls/` 允许跨域 |
| 14 | `/play` → `mode=preview`，m3u8 只列前 10 秒 |
| 15 | 每次签发都实时读取到期时间；`admin user set-expiry` |
| 16 | KOL 凭证只查 `kols.token_hash` |
| 17 | `PATCH /kol/me`、头像上传；`fans = fans_base + COUNT(follows)` |
| 18 | tus 上传到转码机 → 加密 HLS → 可播放；完整版和预览共用同一套分片 |
| 19 | 所有 KOL 接口校验归属 |
| 20 | `posts.folder_id UNIQUE` + 媒体参数校验 |
| 21 | 媒体参数校验 + 上传凭证里的 `max_bytes` |
| 22 | 帖子状态机：处理完成前不可见 |
| 23 | 处理完成即变为 5；`GET /feed` 只返回 5 |
| 24 | postMessage 协议 + 外壳浮层；iframe 不销毁 |
| 25 | 外壳校验 `event.origin` 和 `event.source` |
| 26 | 域名路由白名单 + Origin 校验 |
| 27 | `PUT` / `DELETE /kols/{id}/follow` |

| 规则测试 | 内容 |
| --- | --- |
| `TestRule_SingleSession` | 新登录让旧凭证返回 401，旧 sid 签发的 m3u8 和密钥返回 `SIGNATURE_INVALID` |
| `TestRule_BanOnHLS` | 封禁后，已签发的 m3u8 和密钥立即返回 `USER_BANNED` |
| `TestRule_DiscoverTokenScope` | `discover_token` 在域名2 上返回 401；在域名1 上只能用于关注 |
| `TestRule_HostWhitelist` | 域名1 上访问网盘路径返回 404 |
| `TestRule_ConditionalUpdate` | 转码中删除视频，转码机收尾时清理已上传的对象 |
| `TestRule_UploadToken` | 凭证篡改、过期、超长、状态不是“上传中”时都被拒 |
| `TestRule_PostComplete` | 多张图片同时完成时，帖子只进入 5 一次 |

## 开发规范

一句话原则：**契约里没有的东西就不写；要写，就先改契约。**

### 技术栈

- **Go 1.27**，路由只用标准库 `net/http`。
- **MySQL 8.0（阿里云 RDS）**，手写 SQL，不用 ORM。表结构变更用 golang-migrate 管理编号的迁移文件。
- **转码机**：ffmpeg 和 vips，运行在一台 16 核 32G、500GB 数据盘的阿里云机器上，与 API 服务和 RDS 在同一个 VPC。断点续传用 tusd 的 Go 库。
- **存储和分发**：腾讯 COS + CDN，两个桶，不使用任何云媒体处理服务。
- **前端**：Vue 3 + TypeScript + Vite。iOS 用系统原生 HLS 播放，其他平台用 hls.js。Android 壳用 Kotlin，只包含一个 WebView。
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
internal/sign/      子密钥派生和各类签名
internal/media/     路径推导、内容密钥的加解密
internal/transcode/ ffmpeg 和 vips 调用、队列、COS 上传
migrations/         0001_users.up.sql ...（golang-migrate 命名；只写 up，回滚靠新迁移）
docs/contract.md    本契约的定稿副本，和代码一起提交
```

每个模块里只有 `handler.go`（解析请求、调用业务、输出响应）和 `store.go`（SQL）两类文件。纯计算的逻辑写成不碰数据库的普通函数。

### 命名

| 对象 | 规则 | 例子 |
| --- | --- | --- |
| 表 | 复数，snake\_case | `user_saves` |
| 字段和 JSON | snake\_case；时间字段以 `_at` 结尾 | `member_expires_at` |
| URL | 小写复数名词，动作用 HTTP 方法表达 | `DELETE /saves/{folder_id}` |
| 错误码 | 大写 snake\_case | `NOT_SAVABLE` |
| 测试 | `TestAC编号_行为` 或 `TestRule_名称` | `TestAC07_SaveTwiceIsIdempotent` |

### 错误处理与日志

- 全局只有一个错误类型 `AppError{Code, Status, Message, Field}`（`Field` 只用于 `INVALID_ARGUMENT` 的 `error.field`），由一个地方统一转成 HTTP 响应。其他错误一律按 `INTERNAL` 处理，完整信息只写日志。
- 跨表的写操作必须放在一个事务里。不吃掉错误；唯一的例外是对象存储的异步删除。
- 每个请求输出一行 JSON 日志：`request_id, user_id 或 kol_id, method, path, status, 耗时`。**path 不带查询串**，因为里面有签名。绝不记录凭证、恢复码、密码和密钥。

### 测试

- 集成测试用真实的 MySQL（Docker 里运行），不 mock 数据库。
- 单元测试只覆盖纯函数：会员天数、续费规则、恢复码规范化、游标、签名、状态流转。
- 时间通过一个可注入的时钟获取。这是“只有一个实现就不写接口”这条规则的唯一例外，因为“6 小时后失效”必须能被测试。
- 测试不通过就不能合并。禁止通过跳过或删除测试让流水线变绿。

### 提交

- 格式为 `类型(模块): 一句话`，类型只有 feat、fix、refactor、test、docs、chore 六种。一次提交只做一件事。
- 修改契约单独提交，写成 `docs(contract): v1.1 加上 xxx`，并且必须在实现它的代码之前提交。

### “简洁”的具体含义

1. 只有一个实现的东西，不写接口（interface）；只有一个取值的东西，不做成配置项。
2. 同样的代码出现第三次才抽象。
3. 一个函数只做一件事，超过 50 行就要检查是不是做了两件事。
4. 不为“将来可能用得上”加字段、参数或接口。
5. 不留死代码，不留注释掉的代码。注释只写“为什么”。
6. 引入第三方依赖，必须在提交说明里写一句理由。

### 性能

视频流量走 CDN，上传传到转码机，API 服务只处理小的 JSON 请求。按 DAU 5 万估算，高峰约 100 QPS。

1. 接口 p95 延迟小于 200ms。
2. 上线前压测到 500 QPS，压测时仍要满足第 1 条。
3. 每条 SQL 都要用 EXPLAIN 检查，不允许全表扫描。分页只用游标。
4. 列表接口不允许 N+1 查询，关联数据批量查询。
5. 在指标真的不达标之前，不加缓存层。
