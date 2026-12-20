# 牛牛网盘

接口和数据模型以 [docs/contract.md](docs/contract.md) 为准；契约里没有的东西不写。

## 运行测试

集成测试连真实 MySQL，没有数据库时测试直接失败（不跳过）。转码相关的测试调用真实的 ffmpeg 和 vips，同样不跳过。

```sh
sudo apt-get install -y ffmpeg libvips-tools
docker run -d --name mysql-test -e MYSQL_ROOT_PASSWORD=test -p 3306:3306 mysql:8.0
TEST_MYSQL_DSN='root:test@tcp(127.0.0.1:3306)/' go test -count=1 ./...
```

测试会删除并重建 `niuniu_test` 库。

## API 服务的环境变量

| 变量 | 说明 |
| --- | --- |
| `MYSQL_DSN` | 例如 `app:pw@tcp(rds-host:3306)/niuniu`；时区参数由程序强制设为 UTC |
| `DRIVE_HOST` | 域名2，例如 `pan.example.com`，同时决定允许的 Origin |
| `STATIC_HOST` | static.域名1，例如 `static.example.com`，公开媒体（头像、帖子媒体）的 CDN 域名 |
| `SIGN_MASTER_KEY` | 签名主密钥，十六进制，至少 32 字节 |
| `CDN_HOST` | 域名3，付费视频分片的腾讯 CDN 域名（私有桶） |
| `CDN_AUTH_KEY` | 域名3 的 A 型鉴权密钥。CDN 控制台的鉴权有效时间必须设为 6 小时（签名时间戳 = `/play` 签发时间）；公式待 T9 实测确认 |
| `CONTENT_MASTER_KEY` | 内容主密钥（版本 1），十六进制，恰好 32 字节，用于解开 `videos.enc_key`；转码机用同一把加密 |
| `COS_VIDEO_BUCKET` | 私有桶（付费 HLS 分片）的访问地址，例如 `https://name-1250000000.cos.ap-shanghai.myqcloud.com`。API 只用它删除已删视频的分片 |
| `COS_SECRET_ID`、`COS_SECRET_KEY` | 腾讯云子账号的密钥 |

服务监听 `127.0.0.1:8080`，由同机 Nginx 终止 TLS 并设置 `X-Real-IP`。启动时自动执行数据库迁移。

## 管理员命令

`go build ./cmd/admin`，在服务器上用同一个 `MYSQL_DSN` 运行，用法见 `cmd/admin/main.go` 文件头。密码从标准输入读取。

## 转码机（`cmd/worker`）

运行在 upload.域名2 那台机器上，直连同一个数据库，监听 `127.0.0.1:8081`。数据目录固定为 `/data/niuniu`（500GB 数据盘）。

| 变量 | 说明 |
| --- | --- |
| `MYSQL_DSN` | 转码机自己的数据库账号：只授予 `videos`、`posts`、`kols` 三张表的 SELECT 和 UPDATE |
| `DRIVE_HOST` | 域名2，tus 入口只允许 `https://域名2` 跨域 |
| `UPLOAD_SIGN_KEY` | `upload` 子密钥（十六进制）。转码机不持有签名主密钥，在 API 服务器上用下面的命令派生后填入 |
| `CONTENT_MASTER_KEY` | 与 API 相同 |
| `COS_VIDEO_BUCKET`、`COS_PUBLIC_BUCKET` | 私有桶（付费分片）和公开桶（头像、帖子媒体）的访问地址 |
| `COS_SECRET_ID`、`COS_SECRET_KEY` | 腾讯云子账号的密钥 |
| `ORPHAN_DELETE` | 设为 `1` 后每日清理才真正删除孤儿对象；上线后头两周不设，只打日志 |

```sh
# 在 API 服务器上执行（主密钥会出现在本机进程参数里，不要在共享机器上执行）
# 派生 upload 子密钥（HKDF-SHA256，info=upload），与 internal/sign 的 Key 一致，有测试锁定
openssl kdf -keylen 32 -kdfopt digest:SHA256 -kdfopt hexkey:$SIGN_MASTER_KEY -kdfopt info:upload HKDF | tr -d : | tr A-F a-f
```

部署要求：

- 安装 `ffmpeg` 和 `libvips-tools`（含 libheif、libwebp）。
- 建一个不能登录、不拥有任何文件的系统用户 `niuniu-sandbox`。ffmpeg、ffprobe、vips 都经 `setpriv`（util-linux）切换到它运行：清空 ambient 和 inheritable 能力、设 no_new_privs、环境变量为空。
- 转码机自身以普通服务用户运行，只额外授予切换用户和改属主的能力（systemd：`AmbientCapabilities=CAP_SETUID CAP_SETGID CAP_CHOWN`）。这些 ambient 能力在普通 setuid 后会被子进程继承，所以必须经 setpriv 清掉；转码机启动时以沙箱身份读 `/proc/self/status`，uid 不对或任何能力不为 0 就拒绝启动。
- Nginx 反代 upload.域名2 时关闭请求缓冲、不限请求体大小（`proxy_request_buffering off; client_max_body_size 0;`），否则 4GB 的分片会先落到 Nginx 的临时目录。
- 停止时发 SIGTERM：正在转码的任务被中止但保持“转码中”，下次启动重做，不计入重跑次数。
