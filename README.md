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

## 部署

不能违反的约定（哪些域名不能套 CDN、桶为什么私有、备份怎么留）见 [契约“部署”](docs/contract.md#部署)，这里是照着做的步骤。域名用契约里的代号：`https://drive` 就是 `https://<drive 域名>`。

| DNS 记录 | 指向 |
| --- | --- |
| `find`、`drive`、`kol.backend` | 主服务器 |
| `upload.backend` | 转码机 |
| `static` | 阿里云 CDN 给的 CNAME |
| `oss.static` | 静态桶的外网域名（OSS 控制台“域名管理”里绑定） |
| `video` | 腾讯云 CDN 给的 CNAME |

先办最慢的：**static 和 video 的备案。** static 没备案，`oss.static` 就绑不上，转码机一张图片都存不进去。在那之前内部测试可以先建一个香港地域的桶（不要备案），`OSS_HOST` 填 `<桶名>.oss-cn-hongkong.aliyuncs.com`，`OSS_REGION` 填 `cn-hongkong`，代码不用改；换回大陆的桶时把文件拷过去。

每个域名单独申请证书，不要合成一张：证书是公开可查的，合成一张等于公布这几个域名是一家的。

### 静态桶和 static（阿里云）

1. 建桶：大陆地域，读写权限“私有”，打开“阻止公共访问”。这个阿里云账号里不要放别的桶：下面第 4 步会让 CDN 能读这个账号的所有桶。
2. 建一个 RAM 用户给两台服务器用，只授权这一个桶的 `oss:PutObject`、`oss:GetObject`、`oss:DeleteObject`、`oss:ListObjects`。
3. 桶上绑定 `oss.static` 并上传它的证书。
4. 加 CDN 域名 `static`，源站选这个桶，打开“阿里云 OSS 私有 Bucket 回源”（STS 方式），打开 HTTPS 并上传 `static` 的证书。
5. CDN 的“修改出站响应头”加 `Access-Control-Allow-Origin: *`，“是否允许重复”选不允许。先加这一条再放流量：对已经缓存的文件，要刷新缓存才生效。没有它，三个网页里所有图片都是空白。
6. 缓存时间不用设，桶里的文件自带 `Cache-Control`（一年）。“状态码过期时间”里 404 设为 0 秒，否则一个文件在存好之前被人访问过，之后一段时间都打不开。
7. 打开“忽略参数”：不然在地址后面随便加个 `?1`，就能绕过缓存去刷 OSS 的回源流量。
8. 设“用量封顶”（按天的流量）和费用预警。封顶会把域名下线，所有图片一起消失，所以要设得比正常用量高一个数量级，只用来挡盗刷；监控有约 10 分钟延迟，这段时间照样计费。

验证：`curl -sD - -o /dev/null https://static/<任意一个文件>` 应该有 `access-control-allow-origin: *` 和 `cache-control: public, max-age=31536000, immutable`；直接访问 `https://oss.static/<同一个文件>` 应该是 403。

### 视频桶和 video（腾讯云）

桶私有，CDN 打开 HTTPS 并上传 `video` 的证书，打开回源鉴权和 A 型鉴权，有效时间必须设为 6 小时（签名时间戳就是 `/play` 签发的时间），返回 `Access-Control-Allow-Origin: *`。签名公式待 T9 实测确认。

### 主服务器

`go build ./cmd/server`。监听 `127.0.0.1:8080`，由同机 Nginx 终止 TLS。启动时自动执行数据库迁移。

| 变量 | 说明 |
| --- | --- |
| `MYSQL_DSN` | 例如 `app:pw@tcp(rds-host:3306)/niuniu`；时区参数由程序强制设为 UTC |
| `FIND_HOST`、`DRIVE_HOST` | 两个域名，例如 `pan.example.com`，不带 `https://`。`DRIVE_HOST` 同时决定允许的 Origin |
| `BACKEND_HOST` | backend 域名本身，程序由它推导出 `kol.backend` 和 `upload.backend` |
| `STATIC_HOST`、`VIDEO_HOST` | 两个 CDN 域名，用来拼图片和视频分片的地址 |
| `VIDEO_AUTH_KEY` | video 的 A 型鉴权密钥 |
| `SIGN_MASTER_KEY` | 签名主密钥，十六进制，至少 32 字节 |
| `CONTENT_MASTER_KEY` | 内容主密钥（版本 1），十六进制，恰好 32 字节。解开 `videos.enc_key`，并推导图片的密钥；转码机用同一把 |
| `COS_VIDEO_BUCKET` | 视频桶的访问地址，例如 `https://name-1250000000.cos.ap-shanghai.myqcloud.com`。API 只用它删除已删视频的分片 |
| `COS_SECRET_ID`、`COS_SECRET_KEY` | 腾讯云子账号的密钥，只授权这一个桶 |
| `OSS_HOST` | `oss.static`，不带 `https://` |
| `OSS_REGION`、`OSS_BUCKET` | 例如 `cn-hangzhou`（前面没有 `oss-`）、桶名。API 用这个桶删除已删或被替换的媒体，以及编辑帖子时复制保留的图片 |
| `OSS_ACCESS_KEY_ID`、`OSS_ACCESS_KEY_SECRET` | 上面那个 RAM 用户的密钥 |

三个网页的产物（构建方法见后面三节）放在 `/srv/niuniu/find`、`drive`、`kol`。都是 hash 路由，不需要回退规则。先删掉 Ubuntu 自带的 `/etc/nginx/sites-enabled/default`，否则和下面的默认站点冲突，Nginx 起不来。

```nginx
# /etc/nginx/conf.d/niuniu.conf

# index.html 不缓存：App 里没有刷新按钮，缓存了就收不到新版本。
map $uri $page_cache {
  default     no-cache;
  ~^/assets/  "public, max-age=31536000, immutable";
}
gzip_types text/css application/javascript application/json;

# 用 IP 或别的域名来访问的，不告诉它这里有哪些网站。
server { listen 443 ssl http2 default_server; ssl_reject_handshake on; }
server { listen 80 default_server; return 301 https://$host$request_uri; }

server {
  server_name find;
  ssl_certificate     /etc/nginx/certs/find.pem;
  ssl_certificate_key /etc/nginx/certs/find.key;
  root /srv/niuniu/find;
  set $csp "default-src 'self'; connect-src 'self' https://static; img-src 'self' blob:; media-src https://static; object-src 'none'; base-uri 'none'; frame-ancestors https://drive";
  include /etc/nginx/niuniu-site.inc;
}
server {
  server_name drive;
  ssl_certificate     /etc/nginx/certs/drive.pem;
  ssl_certificate_key /etc/nginx/certs/drive.key;
  root /srv/niuniu/drive;
  set $csp "default-src 'self'; connect-src 'self' https://video https://static; img-src 'self' blob:; media-src 'self' blob: https://video; frame-src https://find; object-src 'none'; base-uri 'none'; frame-ancestors 'none'";
  include /etc/nginx/niuniu-site.inc;
}
server {
  server_name kol.backend;
  ssl_certificate     /etc/nginx/certs/kol.pem;
  ssl_certificate_key /etc/nginx/certs/kol.key;
  root /srv/niuniu/kol;
  set $csp "";
  include /etc/nginx/niuniu-site.inc;
}
```

```nginx
# /etc/nginx/niuniu-site.inc
listen 443 ssl http2;
location / {
  add_header Content-Security-Policy $csp;
  add_header Cache-Control $page_cache;
}
# 不传 Host，所有接口都是 404；不设 X-Real-IP，所有人共用一个限流计数。
location /api/ {
  proxy_pass http://127.0.0.1:8080;
  proxy_set_header Host $host;
  proxy_set_header X-Real-IP $remote_addr;
}
```

CSP 里 `img-src` 的 `blob:` 是解密后的图片，`connect-src` 的 static 是下载图片，`media-src` 的 `blob:` 是 hls.js，`frame-src` 是发现页的 iframe。改了 CSP，要同步改 `web/shell/vite.config.ts`、`web/discover/vite.config.ts` 里测试用的那一份。

### 转码机

`go build ./cmd/worker`。直连同一个数据库，监听 `127.0.0.1:8081`。数据目录固定为 `/data/niuniu`（500GB 数据盘）。

| 变量 | 说明 |
| --- | --- |
| `MYSQL_DSN` | 转码机自己的数据库账号：只授予 `videos`、`posts`、`kols` 三张表的 SELECT 和 UPDATE，外加 `posts` 的 DELETE（帖子编辑完成时删除被取代的旧记录） |
| `BACKEND_HOST` | 与 API 相同。tus 入口在 `upload.backend`，只允许 `https://kol.backend` 跨域 |
| `UPLOAD_SIGN_KEY` | `upload` 子密钥（十六进制）。转码机不持有签名主密钥，在 API 服务器上用下面的命令派生后填入 |
| `POST_DIR_SIGN_KEY` | `post-dir` 子密钥（十六进制），帖子媒体的目录名用它推导；派生方法同上，把 `info:upload` 换成 `info:post-dir` |
| `CONTENT_MASTER_KEY` | 与 API 相同 |
| `COS_VIDEO_BUCKET`、`COS_SECRET_ID`、`COS_SECRET_KEY` | 与 API 相同 |
| `OSS_HOST`、`OSS_REGION`、`OSS_BUCKET`、`OSS_ACCESS_KEY_ID`、`OSS_ACCESS_KEY_SECRET` | 与 API 相同 |
| `ORPHAN_DELETE` | 设为 `1` 后每日清理才真正删除孤儿对象；上线后头两周不设，只打日志 |

```sh
# 在 API 服务器上执行（主密钥会出现在本机进程参数里，不要在共享机器上执行）
# 派生 upload 子密钥（HKDF-SHA256，info=upload），与 internal/sign 的 Key 一致，有测试锁定
openssl kdf -keylen 32 -kdfopt digest:SHA256 -kdfopt hexkey:$SIGN_MASTER_KEY -kdfopt info:upload HKDF | tr -d : | tr A-F a-f
```

- 安装 `ffmpeg`、`libvips-tools` 和 `libheif-plugin-libde265`。Ubuntu 24.04 默认不装这个 HEVC 解码插件（它只是 libheif 的“建议”依赖）。缺了它 vips 不报错，而是把每张 heic 转成纯黑图照常发布；CI 有测试拦，生产机只能靠安装时装上。
- 建一个不能登录、不拥有任何文件的系统用户 `niuniu-sandbox`。ffmpeg、ffprobe、vips 都经 `setpriv`（util-linux）切换到它运行：清空 ambient 和 inheritable 能力、设 no_new_privs、环境变量为空。
- 转码机自身以普通服务用户运行，只额外授予切换用户和改属主的能力（systemd：`AmbientCapabilities=CAP_SETUID CAP_SETGID CAP_CHOWN`）。这些 ambient 能力在普通 setuid 后会被子进程继承，所以必须经 setpriv 清掉；超时后由沙箱身份执行 `kill` 杀掉整个进程组（转码机没有 CAP_KILL，也不需要）。转码机启动时自检：沙箱进程的 uid/gid、附加组、no_new_privs 和全部能力集，四个媒体工具能否启动，以及超时的沙箱进程能否被杀掉；任何一项不对就拒绝启动。
- 已知局限：所有任务共用一个沙箱用户，被攻破的工具若用 setsid 脱离进程组，不会被杀，且能读到同时在跑的另一个任务的原片。彻底解决需要每个任务槽一个沙箱用户。沙箱用户可以联网，同样是契约“已知让步”里接受的风险。
- 监控数据盘余量，静态桶的本机副本（见“每日备份”）也在这块盘上：盘满时 ffmpeg 可能照常退出却写出残缺的输出，任务会被判失败（见契约“转码队列”）。
- 停止时发 SIGTERM：正在转码的任务被中止但保持“转码中”，下次启动重做，不计入重跑次数。

```nginx
# /etc/nginx/conf.d/upload.conf
server { listen 443 ssl default_server; ssl_reject_handshake on; }
server {
  listen 443 ssl;
  server_name upload.backend;
  ssl_certificate     /etc/nginx/certs/upload.pem;
  ssl_certificate_key /etc/nginx/certs/upload.key;
  # 原片边收边交给转码机。不关缓冲，4GB 的文件会先整个落到 Nginx 的临时目录。
  client_max_body_size 0;
  proxy_request_buffering off;
  location /files/ {
    proxy_pass http://127.0.0.1:8081;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
  }
}
```

### 每日备份（转码机）

备份全部进一个 Cloudflare R2 桶。R2 的 API 令牌只给这一个桶的读写权限。桶上设两条生命周期规则：前缀 `deleted/` 30 天后删除，前缀 `db/` 30 天后删除。再给前缀 `db/` 加一条桶锁（bucket lock）29 天：令牌放在转码机上，这台机器被攻破时，至少数据库备份删不掉。视频和图片的备份不能锁，同步要能改它们。

需要 `rclone`、阿里云的 `ossutil`（2.x）、`age` 和 `mysql-client`。`rclone config` 建两个远端：`cos`（s3 类型，provider 选 TencentCOS）和 `r2`（s3 类型，provider 选 Cloudflare）。`ossutil config` 里填 `oss.static`、地域和密钥，addressing-style 选 `cname`。数据库备份用一个只有 SELECT 的账号，写在 `/root/.my.cnf` 里。

```sh
#!/bin/bash
# /usr/local/bin/niuniu-backup。每天北京时间 05:00 由 cron 以 root 运行，在 04:00 的每日清理之后（服务器用 UTC 的话写 0 21 * * *）
set -uo pipefail
trap '[ $? = 0 ] || logger -p user.err "ALERT niuniu backup failed"' EXIT
. /etc/niuniu/backup.env # COS_BUCKET（桶名）、OSS_BUCKET、R2_BUCKET、AGE_RECIPIENT（公钥）、DB
to=r2:$R2_BUCKET day=$(date +%F-%H%M) failed=0

# 先导数据库，再拷文件：反过来，两步之间新存的文件就只在数据库里有。
# 离开这台机器之前就加密好，解密的私钥不在任何服务器上。
mysqldump --single-transaction --no-tablespaces --set-gtid-purged=OFF "$DB" | gzip | age -r "$AGE_RECIPIENT" |
  rclone rcat "$to/db/$day.sql.gz.age" || failed=1

# 源文件被删时，备份里的那一份移到 deleted/，留 30 天。
# 比内容，不能只比大小：转码重跑会用新的密钥写同名的分片，大小不变。
rclone sync "cos:$COS_BUCKET" "$to/video" --backup-dir "$to/deleted/$day/video" --checksum || failed=1

# rclone 不认 OSS 的自定义域名，所以先同步到本机。这些文件存好之后内容不变，比大小就够。
ossutil sync "oss://$OSS_BUCKET/" /data/backup/static/ --size-only --delete --force &&
  rclone sync /data/backup/static "$to/static" --backup-dir "$to/deleted/$day/static" --size-only || failed=1

exit $failed
```

恢复数据库：`age -d -i <私钥文件> 2026-12-26-0500.sql.gz.age | gunzip | mysql <库名>`。上线前真的恢复一次，没恢复过的备份不算备份。

### 你离线保存的三把钥匙

`CONTENT_MASTER_KEY`、`SIGN_MASTER_KEY`，和 `age-keygen` 生成的数据库备份私钥。不放进任何服务器的备份、R2 或聊天记录。备份里没有这三把，少了会怎样见契约“部署”第 7 条。

## 管理员命令

`go build ./cmd/admin`，在服务器上用同一个 `MYSQL_DSN` 运行，用法见 `cmd/admin/main.go` 文件头。密码从标准输入读取。

## KOL 后台网页（`web/kol`）

Vue 3 + TypeScript + Vite。`npm ci && npm run build`（先做类型检查），产物在 `web/kol/dist`。

部署在 `https://kol.backend/`。KOL 接口只在这个域名上，只接受 `https://kol.backend` 这个来源；这样后台和用户端外壳的浏览器本地存储互相隔离。

- 依赖：`vue-router`（页面路由和浏览器后退），`tus-js-client`（tus 断点续传，契约指定 tus 协议）。
- 列表每页 100 条，底部“加载更多”；刷新和轮询会重读屏幕上已有的全部分页。发帖时的文件夹下拉框例外，它要读完 KOL 的全部文件夹。
- 文件夹里的视频按上传先后排列，新的在最后：上传后会展开全部分页。超过 100 个视频的文件夹里，上次关页面留下的未完成上传要点“加载更多”才能看到。

## 外壳网页（`web/shell`）

用户端网页，Vue 3 + TypeScript + Vite。`npm ci && VITE_DISCOVER_URL=https://find/ npm run build`（先做类型检查），产物在 `web/shell/dist`。

部署在 `https://drive/`。

端到端测试（验收标准 2–4、28–37、40、41、58–63，以及 24、25、51–56、66、68 的页面部分）在无头 Chromium 里跑正式构建的网页，接口是内存里的替身，视频由 ffmpeg 生成。`npm test` 自己构建一份，发现页的地址换成测试用的，不碰 `dist`：

```sh
npx playwright install --with-deps chromium
npm test
```

- 依赖：`vue-router`（页面路由和浏览器后退），`hls.js`（契约指定），`qr`（画恢复码的二维码，也从相册图片里读它）。开发依赖 `@playwright/test`（端到端测试）。
- `preview/` 是给人验收用的演示页，不进正式构建：`node preview/build.mjs <输出.html>`，需要 ffmpeg 和文泉驿正黑字体；照片和短片不在仓库里，第一次构建时联网下载（来源见 `preview/media.mjs`）。

## 发现网页（`web/discover`）

外壳的 iframe 里的网页，Vue 3 + TypeScript + Vite。`npm ci && VITE_SHELL_ORIGIN=https://drive npm run build`（先做类型检查），产物在 `web/discover/dist`。

部署在 `https://find/`。

端到端测试（验收标准 48–50、56、57、67、68 的页面部分）在无头 Chromium 里跑正式构建的网页，外壳和接口是内存里的替身，视频由 ffmpeg 生成。和外壳一样，`npm test` 自己构建一份：

```sh
npx playwright install --with-deps chromium
npm test
```

- 依赖：`vue-router`（KOL 主页、大图、全屏视频各占一条浏览器历史，手机返回键能关掉它们），`photoswipe`（大图的左右滑、双指缩放、双击放大、下拉关闭）。开发依赖 `@playwright/test`（端到端测试）。
