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
| `drive`、`find`、`backup`，每一个备用的 drive 和 find | 主服务器，各用自己的弹性 IP |
| `kol.backend`、`review.backend` | 主服务器，两个合用一个弹性 IP |
| `admin.backend` | 不解析，见“管理后台只走 SSH 隧道” |
| 换下来的 drive | 主服务器，用它原来的 IP，或者几个换下来的合用一个 |
| `upload.backend` | 转码机 |
| `static` | 阿里云 CDN 给的 CNAME |
| `oss.static` | 静态桶的外网域名（OSS 控制台“域名管理”里绑定） |
| `video` | 腾讯云 CDN 给的 CNAME |

先办最慢的两件。**弹性 IP：** AWS 每个区域默认只给 5 个，一开始就不够，去 Service Quotas 申请提高。每个弹性 IP 绑在主服务器网卡的一个内网 IP 上（控制台“管理 IP 地址”里添加），系统里也要配上，`ip a` 看得到才算；Nginx 监听的是这些内网 IP。**static 和 video 的备案：** static 没备案，`oss.static` 就绑不上，转码机一张图片都存不进去。在那之前内部测试可以先建一个香港地域的桶（不要备案），`OSS_HOST` 填 `<桶名>.oss-cn-hongkong.aliyuncs.com`，`OSS_REGION` 填 `cn-hongkong`，`static` 的 CDN 加速区域选“全球（不包含中国内地）”（也不要备案），代码不用改；换回大陆的桶时按“恢复”里的命令把文件拷过去。

每个域名单独申请证书，不要合成一张：证书是公开可查的，合成一张等于公布这几个域名是一家的。没有备用域名时一共 10 张（`admin.backend` 不解析，也要一张），每个备用域名再加一张（备用的 static 是两张，它也要有 `oss.<备用 static>`）。用 DNS 验证签发；放在服务器上的让签发工具自动续期，传到控制台的（`oss.static`、`static`、`video` 和它们的备用）要自己记到期日，过期的那天所有图片或视频一起打不开。换下来的 drive，证书也要一直续。

### 数据库（AWS RDS 香港，MySQL 8.4）

安全组只放行主服务器和转码机。用 RDS 的管理员账号执行。装过旧版本的测试环境，先停掉两个程序，执行 `DROP DATABASE niuniu;`，再清空视频桶和静态桶（为什么见契约“版本记录”的 v1.13）。`CREATE USER IF NOT EXISTS` 遇到已经有的账号不会改密码，要换密码用 `ALTER USER … IDENTIFIED BY '…'`。

```sql
CREATE DATABASE niuniu CHARACTER SET utf8mb4;
CREATE USER IF NOT EXISTS app IDENTIFIED BY '…';     -- 主服务器和管理员命令用。表由 API 启动时自己建
GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, DROP ON niuniu.* TO app;  -- DROP：建表的迁移 0010 要丢掉前面几个迁移建的旧表
CREATE USER IF NOT EXISTS backup IDENTIFIED BY '…';  -- 每日备份用
GRANT SELECT ON niuniu.* TO backup;

-- 下面的要等 API 第一次启动、把表建好之后再执行
CREATE USER IF NOT EXISTS worker IDENTIFIED BY '…';  -- 转码机用
REVOKE ALL PRIVILEGES, GRANT OPTION FROM worker;     -- 装过旧版本的，先收回以前给的；GRANT 只会加，不会减
GRANT SELECT, UPDATE ON niuniu.videos TO worker;
GRANT SELECT, UPDATE ON niuniu.versions TO worker;
GRANT SELECT (id, avatar_key), UPDATE (avatar_key) ON niuniu.kols TO worker;  -- 别的列里有密码和二步验证的密钥
GRANT SELECT (id, front_key), UPDATE (front_key) ON niuniu.posts TO worker;   -- 只换文件夹的封面，读不到等级、价格和审核原因
```

### 静态桶和 static（阿里云）

1. 建桶：大陆地域，读写权限“私有”，打开“阻止公共访问”。这个阿里云账号里不要放别的桶：下面第 4 步会让 CDN 能读这个账号的所有桶。
2. 建一个 RAM 用户给两台服务器用，只授权这一个桶的 `oss:PutObject`、`oss:GetObject`、`oss:DeleteObject`、`oss:ListObjects`。
3. 桶上绑定 `oss.static` 并上传它的证书。
4. 加 CDN 域名 `static`，源站选这个桶，打开“阿里云 OSS 私有 Bucket 回源”（STS 方式），打开 HTTPS 并上传 `static` 的证书。
5. CDN 的“修改出站响应头”加 `Access-Control-Allow-Origin: *`，“是否允许重复”选不允许。先加这一条再放流量：对已经缓存的文件，要刷新缓存才生效。没有它，所有网页里的图片都是空白。
6. 缓存时间不用设，桶里的文件自带 `Cache-Control`（一年）。“状态码过期时间”里 404 设为 0 秒，否则一个文件在存好之前被人访问过，之后一段时间都打不开。
7. 打开“忽略参数”：不然在地址后面随便加个 `?1`，就能绕过缓存去刷 OSS 的回源流量。
8. 设“用量封顶”（按天的流量）和费用预警。封顶会把域名下线，所有图片一起消失，所以要设得比正常用量高一个数量级，只用来挡盗刷；监控有约 10 分钟延迟，这段时间照样计费。

验证：`curl -sD - -o /dev/null https://static/<任意一个文件>` 应该有 `access-control-allow-origin: *` 和 `cache-control: public, max-age=31536000, immutable`；直接访问 `https://oss.static/<同一个文件>` 应该是 403。

### 视频桶和 video（腾讯云）

桶私有，CDN 打开 HTTPS 并上传 `video` 的证书，打开回源鉴权和 A 型鉴权，有效时间必须设为 6 小时（签名时间戳就是 `/play` 签发的时间），返回 `Access-Control-Allow-Origin: *`。签名公式待 T9 实测确认。

### 备份桶（腾讯云）

drive 连不上时，手机从 backup 域名和这个桶里找新地址。

1. 单独建一个桶，大陆地域，“公有读私有写”，用默认地址，不绑自己的域名，只放程序写的 `list` 这一个对象。
2. 桶的“跨域访问 CORS”加一条：来源 `*`，方法 GET。
3. 视频桶的那个子账号，加上对 `<这个桶>/list` 的 `PutObject`、`GetObject`，别的不给。

验证（API 服务启动之后）：`curl -sD - -H 'Origin: https://drive' https://<桶的默认地址>/list`，要有一个 `access-control-allow-origin: *`。

### 主服务器

`go build ./cmd/server`。监听 `127.0.0.1:8080`，由同机 Nginx 终止 TLS。启动时自动执行数据库迁移。

第一次部署：先启动一次，它建好表就退出，因为还不知道当前用哪几个域名；用下面的命令告诉它，再启动。

```sh
admin domain set --drive <drive 域名> --find <find 域名> --static <static 域名> --video <video 域名> --mail <求助邮箱>
# 启动 API 服务，把 Nginx 也配好（见下面），然后：
admin domain show   # 三处都要是 same list as the table。把显示的 key 记下来，以后每次部署之后核对它没有变
```

| 变量 | 说明 |
| --- | --- |
| `MYSQL_DSN` | 例如 `app:pw@tcp(rds-host:3306)/niuniu`；时区参数由程序强制设为 UTC |
| `DRIVE_HOSTS`、`FIND_HOSTS`、`BACKUP_HOSTS` | 域名名单，用逗号分隔，例如 `pan.example.com,pan2.example.com`，不带 `https://`。备用的、换下来的 drive 都写进去。`BACKUP_HOSTS` 的第一个写进给手机的清单。改名单要重启 |
| `HELP_MAILS` | 求助邮箱名单，用逗号分隔，用外面的邮箱服务。`admin domain set --mail` 只能换成这里面的 |
| `BACKEND_HOST` | backend 域名本身，程序由它推导出 `kol.backend`、`review.backend`、`admin.backend` 和 `upload.backend` |
| `VIDEO_AUTH_KEY` | video 的 A 型鉴权密钥 |
| `SIGN_MASTER_KEY` | 签名主密钥，十六进制，至少 32 字节。上线之后不能直接换，见契约“部署”第 7 条 |
| `CONTENT_MASTER_KEY` | 内容主密钥（版本 1），十六进制，恰好 32 字节。解开 `videos.enc_key`，并推导图片的密钥；转码机用同一把 |
| `COS_VIDEO_BUCKET` | 视频桶的访问地址，例如 `https://name-1250000000.cos.ap-shanghai.myqcloud.com`。API 只用它删除已删视频的分片 |
| `COS_SECRET_ID`、`COS_SECRET_KEY` | 腾讯云子账号的密钥，只授权这一个桶的 `GetBucket`、`PutObject`、`DeleteMultipleObjects`，备份还要 `GetObject`、`HeadObject`；备份桶见上面 |
| `BACKUP_BUCKET` | 备份桶的默认地址，例如 `https://name-1250000000.cos.ap-guangzhou.myqcloud.com` |
| `OSS_HOST` | `oss.static`，不带 `https://` |
| `OSS_REGION`、`OSS_BUCKET` | 例如 `cn-hangzhou`（前面没有 `oss-`）、桶名。API 用这个桶删除已删或被替换的媒体，以及编辑帖子时复制保留的图片 |
| `OSS_ACCESS_KEY_ID`、`OSS_ACCESS_KEY_SECRET` | 上面那个 RAM 用户的密钥 |

网页的产物（构建方法见后面三节）放在 `/srv/niuniu/find`、`drive`、`kol`、`review`、`admin`。都是 hash 路由，不需要回退规则。先删掉 Ubuntu 自带的 `/etc/nginx/sites-enabled/default`，否则和下面的默认站点冲突，Nginx 起不来。

每个网站只监听自己的那个 IP；认不出的域名，每个 IP 都拒绝握手，不告诉对方这里有哪些网站。否则拿 drive 的域名去连别的 IP 也连得上，备用域名的 IP 就等于提前公开了。下面的 `10.0.0.…` 换成网卡上的内网 IP，`drive`、`find` 这些换成真的域名。

```nginx
# /etc/nginx/conf.d/niuniu.conf

# index.html 和 sw.js 不缓存：App 里没有刷新按钮，缓存了就收不到新版本。
map $uri $page_cache {
  default     no-cache;
  ~^/assets/  "public, max-age=31536000, immutable";
}
gzip_types text/css application/javascript application/json;

server {
  listen 443 ssl default_server;
  # 下面每一个 IP 都要在这里写一行
  listen 10.0.0.11:443 ssl http2 default_server;
  listen 10.0.0.12:443 ssl http2 default_server;
  listen 10.0.0.13:443 ssl http2 default_server;
  listen 10.0.0.14:443 ssl http2 default_server;
  listen 10.0.0.15:443 ssl http2 default_server;
  listen 10.0.0.16:443 ssl http2 default_server;
  ssl_reject_handshake on;
}
server { listen 80 default_server; return 301 https://$host$request_uri; }

# DRIVE_HOSTS 里的每一个各一段，只有 IP、域名、证书不同。
server {
  listen 10.0.0.11:443 ssl http2;
  server_name drive;
  ssl_certificate     /etc/nginx/certs/drive.pem;
  ssl_certificate_key /etc/nginx/certs/drive.key;
  include /etc/nginx/niuniu-drive.inc;
}
server {
  listen 10.0.0.12:443 ssl http2;
  server_name drive-b;
  ssl_certificate     /etc/nginx/certs/drive-b.pem;
  ssl_certificate_key /etc/nginx/certs/drive-b.key;
  include /etc/nginx/niuniu-drive.inc;
}
# FIND_HOSTS 里的每一个，同样。
server {
  listen 10.0.0.13:443 ssl http2;
  server_name find;
  ssl_certificate     /etc/nginx/certs/find.pem;
  ssl_certificate_key /etc/nginx/certs/find.key;
  include /etc/nginx/niuniu-find.inc;
}
server {
  listen 10.0.0.14:443 ssl http2;
  server_name find-b;
  ssl_certificate     /etc/nginx/certs/find-b.pem;
  ssl_certificate_key /etc/nginx/certs/find-b.key;
  include /etc/nginx/niuniu-find.inc;
}
server {
  listen 10.0.0.15:443 ssl http2;
  server_name backup;
  ssl_certificate     /etc/nginx/certs/backup.pem;
  ssl_certificate_key /etc/nginx/certs/backup.key;
  include /etc/nginx/niuniu-proxy.inc;
  location / { return 404; }
  location = /list { include /etc/nginx/niuniu-open.inc; }
}
server {
  listen 10.0.0.16:443 ssl http2;
  server_name kol.backend;
  ssl_certificate     /etc/nginx/certs/kol.pem;
  ssl_certificate_key /etc/nginx/certs/kol.key;
  root /srv/niuniu/kol;
  include /etc/nginx/niuniu-backend.inc;
}
server {
  listen 10.0.0.16:443 ssl http2;
  server_name review.backend;
  ssl_certificate     /etc/nginx/certs/review.pem;
  ssl_certificate_key /etc/nginx/certs/review.key;
  root /srv/niuniu/review;
  include /etc/nginx/niuniu-backend.inc;
}
# 只监听本机：管理后台不对公网开放。
server {
  listen 127.0.0.1:443 ssl http2;
  server_name admin.backend;
  ssl_certificate     /etc/nginx/certs/admin.pem;
  ssl_certificate_key /etc/nginx/certs/admin.key;
  root /srv/niuniu/admin;
  include /etc/nginx/niuniu-backend.inc;
}
```

```nginx
# /etc/nginx/niuniu-drive.inc
root /srv/niuniu/drive;
# frame-src 写 FIND_HOSTS 里的每一个。
set $csp "default-src 'self'; connect-src 'self' https:; img-src 'self' blob:; media-src 'self' blob: https:; frame-src https://find https://find-b; object-src 'none'; base-uri 'none'; frame-ancestors 'none'";
include /etc/nginx/niuniu-site.inc;
location = /api/v1/domains { include /etc/nginx/niuniu-open.inc; }
```

```nginx
# /etc/nginx/niuniu-find.inc
root /srv/niuniu/find;
# connect-src、media-src 写当前的 static 和每一个备用的；frame-ancestors 写 DRIVE_HOSTS 里的每一个，漏了哪个，哪个上面的【发现】就打不开；后面三个是后台里的手机框。
set $csp "default-src 'self'; connect-src 'self' https://static https://static-b; img-src 'self' blob:; media-src https://static https://static-b; object-src 'none'; base-uri 'none'; frame-ancestors https://drive https://drive-b https://kol.backend https://review.backend https://admin.backend";
include /etc/nginx/niuniu-site.inc;
```

```nginx
# /etc/nginx/niuniu-backend.inc
# 三个后台共用。static、video、find 写当前的和每一个备用的。
set $csp "default-src 'self'; connect-src 'self' https://static https://static-b https://video https://video-b https://upload.backend; img-src 'self' blob:; media-src 'self' blob: https://static https://static-b; frame-src https://find https://find-b; object-src 'none'; base-uri 'none'; frame-ancestors 'none'";
include /etc/nginx/niuniu-site.inc;
```

```nginx
# /etc/nginx/niuniu-site.inc
include /etc/nginx/niuniu-proxy.inc;
location / {
  add_header Content-Security-Policy $csp;
  add_header Cache-Control $page_cache;
}
# 播放列表和密钥的地址里有签名，访问日志不记；API 自己记了一份不带参数的。
location /api/ {
  access_log off;
  proxy_pass http://127.0.0.1:8080;
}
```

```nginx
# /etc/nginx/niuniu-proxy.inc
# 不传 Host，所有接口都是 404；不设 X-Real-IP，所有人共用一个限流计数。
proxy_set_header Host $host;
proxy_set_header X-Real-IP $remote_addr;
```

```nginx
# /etc/nginx/niuniu-open.inc
# 旧域名上的外壳靠这两个接口找新地址。API 没起来时的 502 也要带这个响应头，否则手机当成连不上；带两个，浏览器同样不认。
proxy_pass http://127.0.0.1:8080;
proxy_hide_header Access-Control-Allow-Origin;
add_header Access-Control-Allow-Origin * always;
```

drive 的 CSP 里，`connect-src`、`media-src` 放开到任何 https 地址，因为离线网页连同它的 CSP 一起存在手机里，以后新买的域名写不进去；`img-src` 的 `blob:` 是解密后的图片，`media-src` 的 `blob:` 是 hls.js。改了 CSP，要同步改 `web/shell/vite.config.ts`、`web/discover/vite.config.ts`、`web/backend/vite.config.ts` 里测试用的那一份。

配好之后检查，每加一个备用域名也检查一次：

```sh
nginx -t
# 拿当前 drive 的域名去连别的每一个 IP，都必须是 curl: (35)，握手时就被拒绝。
# 报 (60) 不行，那是它交出了一张证书：默认站点里漏了这个 IP
for ip in <除了 drive 自己的，每一个 IP>; do curl --resolve <drive>:443:$ip https://<drive>/; done
# 两个接口都正好一个 access-control-allow-origin: *。停掉 API 服务再各来一次，502 也要有
curl -sD - -o /dev/null https://<drive>/api/v1/domains
curl -sD - -o /dev/null https://<backup>/list
# frame-ancestors 里有 DRIVE_HOSTS 的每一个，以及 kol.backend、review.backend 和 admin.backend
curl -sD - -o /dev/null https://<find>/ | grep -i content-security-policy
# 在自己的电脑上执行：管理后台从外网进不去，每一个都必须失败
for ip in <主服务器的每一个公网 IP>; do curl --resolve admin.<backend>:443:$ip https://admin.<backend>/; done
```

最后在大陆的手机上，把每一个备用域名实际打开一次。

**管理后台只走 SSH 隧道。** 为隧道单独建一个账号，它没有 shell，只能转发到本机的 443：给管理员普通账号的话，每个人都能登录这台放着两把主密钥的机器，还能绕过 Nginx 直接连 API 服务和数据库。

```sh
useradd --create-home --shell /usr/sbin/nologin tunnel
install -d -o tunnel -g tunnel -m 700 /home/tunnel/.ssh
# 每个管理员在自己的电脑上 ssh-keygen -t ed25519 -f ~/.ssh/niuniu，把 niuniu.pub 发来。一人一行；人走了就删掉他那一行
echo '<niuniu.pub 的内容>' >> /home/tunnel/.ssh/authorized_keys
cat > /etc/ssh/sshd_config.d/niuniu.conf <<'EOF'
Match User tunnel
  AuthenticationMethods publickey
  ForceCommand /usr/sbin/nologin
  AllowTcpForwarding local
  PermitOpen 127.0.0.1:443
  AllowStreamLocalForwarding no
  AllowAgentForwarding no
  X11Forwarding no
  PermitTTY no
EOF
sshd -t && systemctl reload ssh
```

SSH 只在 kol.backend 的那个 IP 上应答。不关掉别的，每个公网 IP 的 22 端口都会拿出同一把主机密钥，扫一遍就知道这些域名（包括还没启用的备用域名）是同一台机器。用防火墙挡，不用 sshd 的 `ListenAddress`：Ubuntu 24.04 由 systemd 替 sshd 监听，配置里有 `Match` 时，旧一点的 openssh 会不理它。你自己和部署程序的 SSH 也要改用这个 IP。`/etc/nftables.conf` 就是这台机器全部的防火墙规则，加载时会清掉别的，所以不要同时用 ufw；别的端口由 AWS 安全组管。

```sh
apt-get install -y nftables
cat > /etc/nftables.conf.new <<'EOF'
flush ruleset
table inet ssh_only_here {
  chain input {
    type filter hook input priority 0;
    ip daddr <kol.backend 的内网 IP，ip a 里看到的那个> tcp dport 22 accept
    tcp dport 22 drop
  }
}
EOF
# 先定好两分钟后自动换回原来的规则，再加载新的：IP 写错了会把自己关在外面
nft -c -f /etc/nftables.conf.new && systemd-run --unit=ssh-undo --on-active=2min /usr/sbin/nft -f /etc/nftables.conf && nft -f /etc/nftables.conf.new
# 两分钟内另开一个窗口，用 kol.backend 的公网 IP 登录，在那里执行下面这条，新规则才留下来。登不上就等它换回去，改好重来
systemctl stop ssh-undo.timer && mv /etc/nftables.conf.new /etc/nftables.conf && systemctl enable --now nftables
# 在自己的电脑上执行：每一个都必须连不上
for ip in <主服务器别的每一个公网 IP>; do nc -vz -w 5 $ip 22; done
```

管理员的电脑（Mac）：第一条只做一次，第二条每次用之前执行，窗口开着就是连着。然后用浏览器打开 `https://admin.<backend>`。Windows 上把同一行写进 `C:\Windows\System32\drivers\etc\hosts`，第二条不用 `sudo`。

```sh
echo '127.0.0.1 admin.<backend>' | sudo tee -a /etc/hosts
sudo ssh -i ~/.ssh/niuniu -N -L 443:127.0.0.1:443 tunnel@<kol.backend 的 IP>
```

**换域名。** 哪个域名连不上了，就换哪个，不用重启。备用域名没有提前接好就换不过去（见契约“部署”第 10 条）。

```sh
admin domain set --drive <备用的 drive>   # find、static、video、求助邮箱同理：--find、--static、--video、--mail
sleep 10; admin domain show                # 三处一致才算换好
```

换了 drive 之后：重新出描述文件和安装包，换掉下载页和求助邮箱里的；旧的 drive 永远不放手（契约“部署”第 9 条）；再接一个新的备用域名。换下来的 find、static、video 要放手，先从契约“部署”第 9 条列的每一处删掉，三个后台的 CSP（`niuniu-backend.inc`）也在内。换了 static 之后，把两台机器的 `OSS_HOST` 换成 `oss.<当前的 static>` 并重启两个程序，转码机上 `ossutil config` 的 endpoint 也换成它；做完之前旧的 static 不能放手，否则图片存不进去，备份也停了。

换 backup 不用这条命令，两个不能同时换，要隔 30 天（契约“部署”第 11 条）。backup 域名：新的先解析到自己的 IP、申请证书、在 Nginx 里加一段和 `backup` 一样的（默认站点里也加上这个 IP），再写在 `BACKUP_HOSTS` 的第一个，旧的留在后面，重启 API 服务。备份桶：改 `BACKUP_BUCKET`，重启。换完用 `admin domain show` 看，三处一致才算换好。

**拨测。** 域名在大陆连不连得上，从服务器上看不出来。上线时买一个从大陆多个省、三家运营商发起拨测的服务，盯住当前的 drive、find、static、video 和两个 backup，连不上就报警，收到之后由人来换。换了域名，盯的地址也跟着换。

### 转码机

`go build ./cmd/worker`。直连同一个数据库，监听 `127.0.0.1:8081`。数据目录固定为 `/data/niuniu`（500GB 数据盘）。

| 变量 | 说明 |
| --- | --- |
| `MYSQL_DSN` | 用 `worker` 账号 |
| `BACKEND_HOST` | 与 API 相同。tus 入口在 `upload.backend`，只允许 `https://kol.backend` 和 `https://admin.backend`（管理员替 KOL 换头像）跨域 |
| `UPLOAD_SIGN_KEY` | `upload` 子密钥（十六进制）。转码机不持有签名主密钥，在 API 服务器上用下面的命令派生后填入 |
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
- 监控数据盘余量，静态桶的本机副本（见“每日备份”）也在这块盘上：盘满时 ffmpeg 可能照常退出却写出残缺的输出，任务会被判失败（见契约“队列、重跑和清理”）。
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

需要 `rclone`、阿里云的 `ossutil`（2.x）、`age` 和 `mysql-client`。`rclone config` 建两个远端：`cos`（s3 类型，provider 选 TencentCOS）和 `r2`（s3 类型，provider 选 Cloudflare），都加上 `no_check_bucket = true`：两边的密钥都没有建桶的权限，不加会上传失败。`ossutil config` 里填 `oss.static`、地域和密钥，addressing-style 选 `cname`。数据库的 `backup` 账号写在 `/root/.my.cnf` 里。还需要 `aws` 命令行，并给转码机的 IAM 角色 `cloudwatch:PutMetricData` 权限，用来报平安。

```sh
#!/bin/bash
# /usr/local/bin/niuniu-backup。每天北京时间 05:00 由 cron 以 root 运行，在 04:00 的每日清理之后（服务器用 UTC 的话写 0 21 * * *）
set -uo pipefail
PATH=/usr/local/bin:/usr/bin:/bin # cron 给的 PATH 里没有 /usr/local/bin，aws 和 ossutil 通常装在那里
. /etc/niuniu/backup.env # COS_BUCKET（桶名）、OSS_BUCKET、R2_BUCKET、AGE_RECIPIENT（公钥）、DB
to=r2:$R2_BUCKET day=$(date +%F-%H%M) dump=/data/backup/db.sql.gz.age failed=0
mkdir -p /data/backup

# 先导数据库，再拷文件：反过来，两步之间新存的文件就只在数据库里有。
# 落盘之前就加密好，解密的私钥不在任何服务器上。导出成功才上传，否则 db/ 里会是打得开的空文件。
mysqldump --single-transaction --no-tablespaces --set-gtid-purged=OFF "$DB" | gzip | age -r "$AGE_RECIPIENT" > $dump &&
  rclone copyto $dump "$to/db/$day.sql.gz.age" || failed=1

# 源文件被删时，备份里的那一份移到 deleted/，留 30 天。
# 比内容，不能只比大小：转码重跑会用新的密钥写同名的分片，大小不变。
rclone sync "cos:$COS_BUCKET" "$to/video" --backup-dir "$to/deleted/$day/video" --checksum || failed=1

# rclone 不认 OSS 的自定义域名，所以先同步到本机。这些文件存好之后内容不变，比大小就够。
ossutil sync "oss://$OSS_BUCKET/" /data/backup/static/ --size-only --delete --force &&
  rclone sync /data/backup/static "$to/static" --backup-dir "$to/deleted/$day/static" --size-only || failed=1

# 报平安。出错、中途退出、cron 根本没跑，都收不到这一条，一样会报警。
[ $failed = 0 ] && aws cloudwatch put-metric-data --region ap-east-1 --namespace niuniu --metric-name backup --value 1
```

**报警。** 26 小时没收到平安就发邮件。不做这一步，备份坏了没人知道，30 天后好的那些也删完了（SNS 主题在控制台建，订阅你的邮箱）：

```sh
aws cloudwatch put-metric-alarm --region ap-east-1 --alarm-name niuniu-backup --namespace niuniu --metric-name backup \
  --statistic Sum --period 3600 --evaluation-periods 26 --threshold 1 --comparison-operator LessThanThreshold \
  --treat-missing-data breaching --alarm-actions <SNS 主题的 ARN>
```

两个程序的日志里，含 `ALERT` 的行也必须有人收到（金额不对的订单、每日清理中止）：把日志接进 CloudWatch Logs，建一个匹配 `ALERT` 的指标筛选器，大于 0 就发到同一个主题。

**恢复。** 上线前三样都真的恢复一次，没恢复过的备份不算备份。一律恢复到新建的空桶和空库，演练也是，不要写进正在用的。

1. 停掉每日备份：对着空桶跑一次，会把 R2 上的备份全移进 `deleted/`。
2. 给两家云的子账号授权新桶。新的静态桶绑上域名（出了事故就把 `oss.static` 从旧桶改绑过来，演练就另用一个子域名），`ossutil config` 的 endpoint 填它。
3. 在转码机上执行下面的命令。数据库用 RDS 的管理员账号，私钥临时拷上去，用完删掉。
4. 用前面“验证”的命令看一张图和一个帖子视频：`cache-control` 要在，帖子视频的 `content-type` 要是 `video/mp4`。
5. 如果是真的换桶换库：停掉 API 服务，改两家 CDN 的源站、两台服务器的环境变量和 `backup.env`。
6. 还原了数据库，启动 API 服务之前：用 `admin domain show` 看表里的值，它们是备份那一刻的（这时三处一定不一致，不用管），再执行 `admin domain set --no-check`，不对的一起带上。值都对也要执行（为什么，见契约“部署”最后）。
7. 启动 API 服务，用 `admin domain show` 核对三处一致、key 没有变。打开每日备份。

```sh
. /etc/niuniu/backup.env
# 数据库
rclone lsf "r2:$R2_BUCKET/db/"
rclone copy "r2:$R2_BUCKET/db/<文件名>" .
age -d -i <私钥文件> <文件名> | gunzip | mysql -h <RDS 地址> -u <管理员> -p <新的库>
# 视频
rclone copy "r2:$R2_BUCKET/video" "cos:<新的视频桶>"
# 图片和帖子视频。Cache-Control 不在备份里，要重新写上
rclone copy "r2:$R2_BUCKET/static" /data/backup/restore
ossutil sync /data/backup/restore/ "oss://<新的静态桶>/" --cache-control "public, max-age=31536000, immutable"
```

桶被清空之后备份已经跑过的话，文件不在 `video`、`static` 下，在 `deleted/<那一天>/video`、`deleted/<那一天>/static` 下：把来源换成它，30 天内要拷走。

### 你离线保存的四把钥匙

`CONTENT_MASTER_KEY`、`SIGN_MASTER_KEY`，`age-keygen` 生成的数据库备份私钥，和 Android 签名密钥 `niuniu.p12` 连同它的密码（见“Android 壳”）。不放进任何服务器的备份、R2 或聊天记录。备份里没有这四把，少了会怎样见契约“部署”第 7 条。

## 管理员命令

`go build ./cmd/admin`，在服务器上用同一个 `MYSQL_DSN` 运行，用法见 `cmd/admin/main.go` 文件头。`admin domain` 要能从服务器访问外网：它会连一次新地址。

第一个管理员用 `admin staff create --account <账号> --name <名字>` 建，它打印一个临时密码，只显示这一次。用它登录管理后台，设自己的密码、绑定手机上的验证器；审核员和 KOL 之后都在管理后台里建。管理员丢了手机或忘了密码：`admin staff reset --account <账号>`。

## 三个后台的网页（`web/backend`）

一个包，三个入口：`kol`（KOL 后台）、`review`（审核后台）、`admin`（管理后台），共用的部分在 `shared`。Vue 3 + TypeScript + Vite。`npm ci && npm run build`（先做类型检查），产物在 `web/backend/<入口>/dist`。

三个入口各自部署在 `https://kol.backend/`、`https://review.backend/`、`https://admin.backend/`，每个后台的接口只在自己的域名上，只接受自己这个来源：浏览器本地存储互相隔离，一个后台的凭证另一个读不到。

端到端测试有三个文件，只测存在于页面里、后端测不到的规则：审核后台的 `held.spec.ts`（结论先留在页面里 10 秒、换下一条的时机、双击只算一次），KOL 后台的 `kol.spec.ts`（状态和文件夹两栏写什么、什么时候能点哪个按钮、应答晚到或丢了时怎么办），管理后台的 `admin.spec.ts`（操作没有成功的提示不会被重读冲掉）。其余规则都在服务器上，由 Go 测试覆盖；页面长什么样由人验收。

```sh
npx playwright install --with-deps chromium
npm test
```

- 依赖：`vue-router`（页面路由和浏览器后退），`tus-js-client`（tus 断点续传，契约指定 tus 协议），`qr`（二步验证的二维码，在浏览器里画，密钥不经过别人），`hls.js`（契约指定，审核员看文件夹里的视频）。开发依赖 `@playwright/test`（端到端测试）。
- `preview/` 是给人验收用的演示页，不进正式构建：`node preview/build.mjs <输出.html>` 生成一个文件，双击就能打开，用户手机（整个 App，【发现】在里面）和三个后台共用一份内存里的示例数据，付款是模拟的。命令后面再加一个文件名，就多生成一个只有用户 App 的版本，铺满屏幕，在手机上看。需要 ffmpeg 和文泉驿正黑字体，还要先在 `web/shell`、`web/discover` 里 `npm ci`；照片和短片第一次构建时联网下载。
- 列表每页 100 条，底部“加载更多”；刷新和轮询会重读屏幕上已有的全部分页。
- 文件夹里的视频按上传先后排列，新的在最后：上传后会展开全部分页。超过 100 个视频的文件夹里，上次关页面留下的未完成上传要点“加载更多”才能看到。

## 外壳网页（`web/shell`）

用户端网页，Vue 3 + TypeScript + Vite。`npm ci && npm run build`（先做类型检查），产物在 `web/shell/dist`。

部署在 `https://drive/`，每一个 drive 都是同一份产物。`public/sw.js` 是离线网页的 Service Worker，手写，没有依赖。

端到端测试（验收标准 2–4、28–37、40、41、58–63、69–76、80、81，以及 24、25、51–56、66、68 的页面部分）在无头 Chromium 里跑正式构建的网页，接口是内存里的替身，视频由 ffmpeg 生成。`npm test` 自己构建一份，不碰 `dist`：

```sh
npx playwright install --with-deps chromium
npm test
```

- 依赖：`vue-router`（页面路由和浏览器后退），`hls.js`（契约指定），`qr`（画恢复码的二维码，也从相册图片里读它）。开发依赖 `@playwright/test`（端到端测试）。
- `preview/` 是给人验收用的演示页，不进正式构建：`node preview/build.mjs <输出.html>`，需要 ffmpeg 和文泉驿正黑字体；照片和短片不在仓库里，第一次构建时联网下载（来源见 `preview/media.mjs`）。

## Android 壳（`android`）

Kotlin，只有一个 WebView，没有第三方依赖。需要 JDK 21 和 Android SDK（`ANDROID_HOME` 指向它）；Gradle 由 `./gradlew` 自己下载。

### 出正式安装包

每换一次 drive、每改一次壳，在你自己的电脑上出一次。改外壳网页不用重新出包。

```sh
cd android
./gradlew assembleRelease -Pdrive=https://<当前的 drive>
# 密码当场输入，不写进命令、文件和环境变量
$ANDROID_HOME/build-tools/36.0.0/apksigner sign --ks <离线保存的>/niuniu.p12 --out niuniu.apk build/outputs/apk/release/niuniu-pan-release-unsigned.apk
# 对上一次发出去的包也执行一遍，两个 SHA-256 要一样，不一样的包装不上去
$ANDROID_HOME/build-tools/36.0.0/apksigner verify --print-certs niuniu.apk
```

签名密钥只生成一次。证书里的名字，任何拿到安装包的人都看得见，所以不写真名：

```sh
keytool -genkeypair -alias niuniu -keyalg RSA -keysize 4096 -validity 36500 -dname CN=niuniu -storetype PKCS12 -keystore niuniu.p12
```

### 试用包和测试

`trial.sh` 做出试用包要用的东西（外壳网页、两份域名清单、两个加密的视频、给 `localhost` 用的证书），需要 node 22.18 以上、带 libx264 的 ffmpeg 和 openssl。然后出两个包，当作换 drive 之前和之后的：

```sh
cd android
./trial.sh
./gradlew assembleDebug -Pdrive=https://localhost:8441 && cp build/outputs/apk/debug/*.apk build/trial/old.apk
./gradlew assembleDebug -Pdrive=https://localhost:8442 && cp build/outputs/apk/debug/*.apk build/trial/new.apk
```

测试要连着一台模拟器，或者一台相册是空的手机（`adb devices` 里只有一台）：它会清掉试用包的数据，改手机的旋转和全屏提示设置，中间断一次网，往相册里放一张截图。结果的截图留在 `build/trial/shots`：

```sh
node --test --test-concurrency=1 e2e/*.test.ts
```

## 发现网页（`web/discover`）

外壳的 iframe 里的网页，Vue 3 + TypeScript + Vite。`npm ci && npm run build`（先做类型检查），产物在 `web/discover/dist`。

部署在 `https://find/`，每一个 find 都是同一份产物。

端到端测试（验收标准 48–50、56、57、67、68、108 的页面部分）在无头 Chromium 里跑正式构建的网页，外壳和接口是内存里的替身，视频由 ffmpeg 生成。和外壳一样，`npm test` 自己构建一份：

```sh
npx playwright install --with-deps chromium
npm test
```

- 依赖：`vue-router`（KOL 主页、大图、全屏视频各占一条浏览器历史，手机返回键能关掉它们），`photoswipe`（大图的左右滑、双指缩放、双击放大、下拉关闭）。开发依赖 `@playwright/test`（端到端测试）。
