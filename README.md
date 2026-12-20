# 牛牛网盘

接口和数据模型以 [docs/contract.md](docs/contract.md) 为准；契约里没有的东西不写。

## 运行测试

集成测试连真实 MySQL，没有数据库时测试直接失败（不跳过）。

```sh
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

服务监听 `127.0.0.1:8080`，由同机 Nginx 终止 TLS 并设置 `X-Real-IP`。启动时自动执行数据库迁移。

## 管理员命令

`go build ./cmd/admin`，在服务器上用同一个 `MYSQL_DSN` 运行，用法见 `cmd/admin/main.go` 文件头。密码从标准输入读取。
