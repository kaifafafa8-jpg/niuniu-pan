# 牛牛网盘

接口和数据模型以 [docs/contract.md](docs/contract.md) 为准；契约里没有的东西不写。

## 运行测试

集成测试连真实 MySQL，没有数据库时测试直接失败（不跳过）。转码相关的测试调用真实的 ffmpeg 和 vips，同样不跳过。

```sh
sudo apt-get install -y ffmpeg libvips-tools libheif-plugin-libde265
docker run -d --name mysql-test -e MYSQL_ROOT_PASSWORD=test -p 3306:3306 mysql:8.4
TEST_MYSQL_DSN='root:test@tcp(127.0.0.1:3306)/' go test -count=1 ./...
```

测试会删除并重建 `niuniu_test` 库。

## API 服务的环境变量

| 变量 | 说明 |
| --- | --- |
| `MYSQL_DSN` | 例如 `app:pw@tcp(rds-host:3306)/niuniu`；时区参数由程序强制设为 UTC |
| `DRIVE_HOST` | 域名2，例如 `pan.example.com`，同时决定允许的 Origin，并推导出 `kol.域名2`（KOL 后台）和 `upload.域名2`（转码机） |
| `DISCOVER_HOST` | 域名1，发现页 iframe 和它的接口（`/api/v1/feed`、`/api/v1/kols/...`） |
| `STATIC_HOST` | static.域名1，例如 `static.example.com`，公开媒体（头像、视频封面、帖子媒体）的 CDN 域名 |
| `SIGN_MASTER_KEY` | 签名主密钥，十六进制，至少 32 字节 |
| `CDN_HOST` | 域名3，付费视频分片的腾讯 CDN 域名（私有桶） |
| `CDN_AUTH_KEY` | 域名3 的 A 型鉴权密钥。CDN 控制台的鉴权有效时间必须设为 6 小时（签名时间戳 = `/play` 签发时间）；公式待 T9 实测确认 |
| `CONTENT_MASTER_KEY` | 内容主密钥（版本 1），十六进制，恰好 32 字节，用于解开 `videos.enc_key`；转码机用同一把加密 |
| `COS_VIDEO_BUCKET` | 私有桶（付费 HLS 分片）的访问地址，例如 `https://name-1250000000.cos.ap-shanghai.myqcloud.com`。API 只用它删除已删视频的分片 |
| `COS_PUBLIC_BUCKET` | 公开桶（头像、视频封面、帖子媒体）的访问地址。API 用它删除已删或被替换的帖子的媒体、已删视频的封面，以及编辑帖子时复制保留的图片，所以密钥在这个桶上要有读、写、删权限 |
| `COS_SECRET_ID`、`COS_SECRET_KEY` | 腾讯云子账号的密钥 |

服务监听 `127.0.0.1:8080`，由同机 Nginx 终止 TLS 并设置 `X-Real-IP`。启动时自动执行数据库迁移。

## 管理员命令

`go build ./cmd/admin`，在服务器上用同一个 `MYSQL_DSN` 运行，用法见 `cmd/admin/main.go` 文件头。密码从标准输入读取。

## 转码机（`cmd/worker`）

运行在 upload.域名2 那台机器上，直连同一个数据库，监听 `127.0.0.1:8081`。数据目录固定为 `/data/niuniu`（500GB 数据盘）。

| 变量 | 说明 |
| --- | --- |
| `MYSQL_DSN` | 转码机自己的数据库账号：只授予 `videos`、`posts`、`kols` 三张表的 SELECT 和 UPDATE，外加 `posts` 的 DELETE（帖子编辑完成时删除被取代的旧记录）。从 v1.7 升级时依次：执行 `GRANT DELETE ON <库名>.posts TO <转码机账号>`，停转码机，部署 API（它启动时加新字段），再启动新的转码机。旧转码机不认识编辑，会把新版本当成新帖子发布，却不替换旧帖子 |
| `DRIVE_HOST` | 域名2。tus 入口在 `upload.域名2`，只允许 `https://kol.域名2`（KOL 后台）跨域 |
| `UPLOAD_SIGN_KEY` | `upload` 子密钥（十六进制）。转码机不持有签名主密钥，在 API 服务器上用下面的命令派生后填入 |
| `POST_DIR_SIGN_KEY` | `post-dir` 子密钥（十六进制），帖子公开目录名用它推导；派生方法同上，把 `info:upload` 换成 `info:post-dir` |
| `CONTENT_MASTER_KEY` | 与 API 相同 |
| `COS_VIDEO_BUCKET`、`COS_PUBLIC_BUCKET` | 私有桶（付费分片）和公开桶（头像、视频封面、帖子媒体）的访问地址 |
| `COS_SECRET_ID`、`COS_SECRET_KEY` | 腾讯云子账号的密钥 |
| `ORPHAN_DELETE` | 设为 `1` 后每日清理才真正删除孤儿对象；上线后头两周不设，只打日志 |

```sh
# 在 API 服务器上执行（主密钥会出现在本机进程参数里，不要在共享机器上执行）
# 派生 upload 子密钥（HKDF-SHA256，info=upload），与 internal/sign 的 Key 一致，有测试锁定
openssl kdf -keylen 32 -kdfopt digest:SHA256 -kdfopt hexkey:$SIGN_MASTER_KEY -kdfopt info:upload HKDF | tr -d : | tr A-F a-f
```

部署要求：

- 安装 `ffmpeg`、`libvips-tools` 和 `libheif-plugin-libde265`。Ubuntu 24.04 默认不装这个 HEVC 解码插件（它只是 libheif 的“建议”依赖）。缺了它 vips 不报错，而是把每张 heic 转成纯黑图照常发布；CI 有测试拦，生产机只能靠安装时装上。
- 建一个不能登录、不拥有任何文件的系统用户 `niuniu-sandbox`。ffmpeg、ffprobe、vips 都经 `setpriv`（util-linux）切换到它运行：清空 ambient 和 inheritable 能力、设 no_new_privs、环境变量为空。
- 转码机自身以普通服务用户运行，只额外授予切换用户和改属主的能力（systemd：`AmbientCapabilities=CAP_SETUID CAP_SETGID CAP_CHOWN`）。这些 ambient 能力在普通 setuid 后会被子进程继承，所以必须经 setpriv 清掉；超时后由沙箱身份执行 `kill` 杀掉整个进程组（转码机没有 CAP_KILL，也不需要）。转码机启动时自检：沙箱进程的 uid/gid、附加组、no_new_privs 和全部能力集，四个媒体工具能否启动，以及超时的沙箱进程能否被杀掉；任何一项不对就拒绝启动。
- 已知局限：所有任务共用一个沙箱用户，被攻破的工具若用 setsid 脱离进程组，不会被杀，且能读到同时在跑的另一个任务的原片。彻底解决需要每个任务槽一个沙箱用户。沙箱用户可以联网，同样是契约“已知让步”里接受的风险。
- 监控数据盘余量：盘满时 ffmpeg 可能照常退出却写出残缺的输出，任务会被判失败（见契约“转码队列”）。
- Nginx 反代 upload.域名2 时关闭请求缓冲、不限请求体大小（`proxy_request_buffering off; client_max_body_size 0;`），否则 4GB 的分片会先落到 Nginx 的临时目录。
- 从契约 v1.8 升级到 v1.9，依次：
  1. 查 `SELECT COUNT(*) FROM posts WHERE media_count > 0`，应该是 0。不是 0，就让 KOL 先删掉这些帖子，第 2 步做完之后再重发：旧的转码机处理的帖子没有图片尺寸，发现页画不出来，也不会报错。
  2. 停转码机，上线 API（启动时迁移数据库），再启动新的转码机。旧的转码机在迁移之后转好的视频没有可播放时间，`GET /saves/{id}/videos` 和 `GET /folders/{id}` 会返回 500。
  3. 在域名1 部署 `web/discover` 和它的 CSP，再在域名2 换上新的 CSP（多了 `frame-src`）和新的 `web/shell`。不换 CSP，【发现】会一直显示加载失败。
- 停止时发 SIGTERM：正在转码的任务被中止但保持“转码中”，下次启动重做，不计入重跑次数。

## KOL 后台网页（`web/kol`）

Vue 3 + TypeScript + Vite。`npm ci && npm run build`（先做类型检查），产物在 `web/kol/dist`。

部署在独立子域名 `kol.域名2`（由 `DRIVE_HOST` 推导，不另设变量）：Nginx 把 `web/kol/dist` 放在根路径（hash 路由，不需要回退规则），把 `/api/` 反代到 API 服务，和域名2 的站点一样原样传 `Host` 并设置 `X-Real-IP`（不传 `Host` 所有 KOL 接口都是 404；不设 `X-Real-IP` 所有 KOL 共用一个限流计数）。`kol.域名2` 需要自己的 DNS 记录和证书。KOL 接口只在这个域名上，只接受 `https://kol.域名2` 这个来源；这样后台和用户端外壳的浏览器本地存储互相隔离。

- 依赖：`vue-router`（页面路由和浏览器后退），`tus-js-client`（tus 断点续传，契约指定 tus 协议）。
- 列表每页 100 条，底部“加载更多”；刷新和轮询会重读屏幕上已有的全部分页。发帖时的文件夹下拉框例外，它要读完 KOL 的全部文件夹。
- 文件夹里的视频按上传先后排列，新的在最后：上传后会展开全部分页。超过 100 个视频的文件夹里，上次关页面留下的未完成上传要点“加载更多”才能看到。

## 外壳网页（`web/shell`）

用户端网页，Vue 3 + TypeScript + Vite。`npm ci && VITE_DISCOVER_URL=https://域名1/ npm run build`（先做类型检查），产物在 `web/shell/dist`。

部署在 `https://域名2/`：Nginx 把 `web/shell/dist` 放在根路径（hash 路由，不需要回退规则），`/api/` 反代到 API 服务。要求：

- 所有网页响应带上下面这个 CSP。`blob:` 是 hls.js 播放必需的，`frame-src` 是发现页的 iframe。改了它，要同步改 `web/shell/vite.config.ts` 里测试用的那一份。

```
Content-Security-Policy: default-src 'self'; connect-src 'self' https://域名3; img-src 'self' https://static.域名1; media-src 'self' blob: https://域名3; frame-src https://域名1; object-src 'none'; base-uri 'none'; frame-ancestors 'none'
```

- `index.html` 返回 `Cache-Control: no-cache`；`/assets/` 下的文件名带哈希，返回 `Cache-Control: public, max-age=31536000, immutable`。

端到端测试（验收标准 2–4、28–37、40、41、58–63，以及 24、25、51–56、66 的页面部分）在无头 Chromium 里跑正式构建的网页，接口是内存里的替身，视频由 ffmpeg 生成。`npm test` 自己构建一份，发现页的地址换成测试用的，不碰 `dist`：

```sh
npx playwright install --with-deps chromium
npm test
```

- 依赖：`vue-router`（页面路由和浏览器后退），`hls.js`（契约指定），`qr`（画恢复码的二维码，也从相册图片里读它）。开发依赖 `@playwright/test`（端到端测试）。
- `preview/` 是给人验收用的演示页，不进正式构建：`node preview/build.mjs <输出.html>`，需要 ffmpeg 和文泉驿正黑字体；照片和短片不在仓库里，第一次构建时联网下载（来源见 `preview/media.mjs`）。

## 发现网页（`web/discover`）

外壳的 iframe 里的网页，Vue 3 + TypeScript + Vite。`npm ci && VITE_SHELL_ORIGIN=https://域名2 npm run build`（先做类型检查），产物在 `web/discover/dist`。

部署在 `https://域名1/`：Nginx 把 `web/discover/dist` 放在根路径（hash 路由，不需要回退规则），`/api/` 反代到 API 服务。缓存规则和外壳相同。所有网页响应带上下面这个 CSP，其中 `frame-ancestors` 只允许外壳嵌入它。改了它，要同步改 `web/discover/vite.config.ts` 里测试用的那一份。

```
Content-Security-Policy: default-src 'self'; img-src 'self' https://static.域名1; media-src https://static.域名1; object-src 'none'; base-uri 'none'; frame-ancestors https://域名2
```

端到端测试（验收标准 48–50、56、57 的页面部分）在无头 Chromium 里跑正式构建的网页，外壳和接口是内存里的替身，视频由 ffmpeg 生成。和外壳一样，`npm test` 自己构建一份：

```sh
npx playwright install --with-deps chromium
npm test
```

- 依赖：`vue-router`（KOL 主页、大图、全屏视频各占一条浏览器历史，手机返回键能关掉它们），`photoswipe`（大图的左右滑、双指缩放、双击放大、下拉关闭）。开发依赖 `@playwright/test`（端到端测试）。
