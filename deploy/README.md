# 公网 HTTPS 部署

将域名指向服务器后，Caddy 通过 80、443 端口申请证书。玩家通过同一域名访问 H5、登录、支付和游戏 WebSocket。三个 Go 服务监听回环地址，管理后台通过 SSH 隧道访问。防火墙开放 SSH 和 80、443。

## 1. 本机打包

```sh
sh deploy/build.sh            # x86 服务器；ARM 服务器用 sh deploy/build.sh arm64
```

得到 `deploy/2dround-server-linux-amd64.tar.gz`（三个程序、配置样例、Caddyfile、systemd 单元）。

## 2. 服务器上安装（root）

```sh
# 装 Caddy：https://caddyserver.com/docs/install （Debian/Ubuntu 有 apt 源）
useradd --system --home /opt/2dround --shell /usr/sbin/nologin 2dround
mkdir -p /opt/2dround/{data,h5,cdn}
tar -xzf 2dround-server-linux-amd64.tar.gz -C /opt/2dround

cd /opt/2dround
cp configs/prod.example.yaml configs/prod.yaml
sed -i "s/play.example.com/你的域名/g" configs/prod.yaml Caddyfile
sed -i "s/jwt_secret: CHANGE-ME.*/jwt_secret: $(openssl rand -hex 32)/" configs/prod.yaml
chown root:root /opt/2dround Caddyfile 2dround-*.service
chmod 755 /opt/2dround
chown -R root:root /opt/2dround/{bin,configs,h5,cdn}
chown root:2dround configs/prod.yaml
chmod 640 configs/prod.yaml
chown -R 2dround:2dround data
chmod 700 data
find data -type f -exec chmod 600 {} +
# 仅在全新数据库执行。密码由私有提示直接传入初始化命令。
systemd-ask-password '首个 admin 密码（8 至 72 字节）' | runuser -u 2dround -- bin/admin -config configs/prod.yaml -init-admin

cp 2dround-*.service /etc/systemd/system/
cp Caddyfile /etc/caddy/Caddyfile
systemctl daemon-reload
systemctl enable --now 2dround-loginhttp 2dround-gateway 2dround-admin
systemctl reload caddy
```

已有管理员的数据库会拒绝重复初始化。升级旧安装时，也应把 /opt/2dround 目录本身交回 root 持有，只保留 data 为服务账号可写。

同一逻辑区服有多个网关时，请先将旧网关全部排空并停机，备份该服数据库，再启动全部新版网关并恢复接入。该区服的网关应使用同一个权威数据库。若旧版本曾在发奖途中崩溃，旧邮件缺少届次标识，需要用历史邮件及备份人工核账。

## 3. 传 H5 页面和资源（本机）

```sh
rsync -az --delete ~/Documents/code/2DRoundClient/mini/build/web-mobile/ root@服务器IP:/opt/2dround/h5/
rsync -az          ~/Documents/code/2DRoundClient/mini/build/cdn-h5-hardening/           root@服务器IP:/opt/2dround/cdn/
```

资源约 400 MB、7000 多个文件，第一次要传一会儿；以后只传变化的部分。`/opt/2dround/h5` 和 `cdn` 要让 Caddy 读得到
（`chmod -R a+rX /opt/2dround/h5 /opt/2dround/cdn`）。

## 4. 在后台发布资源版本

```sh
ssh -L 8080:127.0.0.1:8080 root@服务器IP      # 保持这个窗口开着
```

浏览器打开 `http://127.0.0.1:8080`，登录后进「客户端资源」，平台选「网页 H5」：

- 资源 CDN 地址：`https://你的域名/cdn`
- 网关 WebSocket 地址：留空（页面会自己连 `wss://你的域名/ws`）
- 用完整资源清单里的版本号登记草稿。完整清单地址填 `https://你的域名/cdn/manifest.web.json`，启动清单地址填 `https://你的域名/cdn/manifest.boot.json`。在发布目录运行 `shasum -a 256 manifest.web.json manifest.boot.json`，把两个原文件的 SHA-256 分别填入对应字段。
- 先在白名单账号上验证登录、主城和战斗，再向全部玩家发布。历史单清单发布可继续读取。

## 5. 检查

```sh
curl "https://你的域名/loginapi/client/config?platform=h5&ver=0.1"   # 有 cdn_base 和已发布的 release
curl -I "https://你的域名/cdn/manifest.web.json"                     # 200
```

手机用移动数据打开 `https://你的域名`，用已有账号登录并进入主城。生产样例默认关闭首次登录自动开户（`auto_register: false`）。

## 新服启用艾斯的五目标技能

部署包的 `configs/ace-five-targets.json` 保存了已验收的「燎原」配置，并绑定至五星艾斯的技能 `151101`。第 2 回合起可用，最多命中 5 名敌人，再从中随机选 2 人施加灼痕。该文件使用初始修订号 0。

在初次发布技能的新服，用有技能编辑权限的管理员登录，将会话令牌设为 `ADMIN_TOKEN`，在部署目录提交这份配置。

```sh
curl --fail-with-body -X PUT http://127.0.0.1:8080/api/skills/storm \
  -H "Authorization: Bearer ${ADMIN_TOKEN}" -H 'Content-Type: application/json' \
  --data-binary @configs/ace-five-targets.json
```

发布成功后，新战斗立即读取这份配置。已有技能发布记录的区服会返回 HTTP 409，可在后台「技能配置」核对当前版本后再决定是否更新。

## 更新

```sh
sh deploy/build.sh && scp deploy/2dround-server-linux-amd64.tar.gz root@服务器IP:/tmp/
# 服务器上：
tar -xzf /tmp/2dround-server-linux-amd64.tar.gz -C /opt/2dround ./bin && systemctl restart 2dround-loginhttp 2dround-gateway 2dround-admin
```

重启网关会断开在线玩家，页面要重新登录。数据库在 `/opt/2dround/data`，admin 每天自动备份到 `data/backups`。

## 登录和支付升级

沿用旧 IP 部署的区服，请先将域名指向服务器，将 Caddyfile 替换为本版域名配置，核对 `public_base`、`ws_addr`、`ws_origins` 以及后台已发布的 CDN 和网关地址。保留现有数据库路径与 JWT 密钥。验证 HTTPS、WSS 后关闭原先对公网开放的 8767、8802 端口。

迁移会撤销原生账号及无密码游客的旧登录令牌。升级前请通过可信渠道核验老游客身份并绑定密码，或安排人工恢复。升级后，有密码的原生账号重新登录即可。新建游客应保存首次返回的令牌，在有效期内通过 `Authorization: Bearer <token>` 续期或设置密码。

网页开单可携带玩家登录令牌，或在打开的确认页输入该角色所属账号的密码。游戏内的 10947 指令继续返回付款页链接。快乐币直付客户端先向 `POST /loginapi/pay/authorize` 提交表单 `rid`、`product` 和以元计的 `money`，通过 Authorization 请求头提供玩家令牌。把 JSON 响应的 `ticket` 放在原扣费请求的 `Payment-Ticket` 请求头中。票据有效期为两分钟，每笔成功扣款仅消耗一张。请求中断后先核对余额与订单状态。

### 原生登录与历史付款链接

新原生客户端和运维工具使用表单 POST，在请求体内提交账号密码。生产示例默认关闭 `login_http.legacy_query_credentials`。仍有未改版原生 SDK 的服可明确设为 `true`，只在 TLS 链路使用，并在 CDN、代理及监控中删除登录请求的查询串。应用日志仅记录路径，付款路径统一记录为 `/pay`。H5 继续使用表单 POST。

付款链接的 `#` 片段属于订单持有人。普通订单号只用于对账。新链接可用 24 小时；到期或升级前的原链接可用所属账号密码验证。无密码 H5 游客可在旧网页选择「用本机游戏账号查看」，或在已登录游戏充值页选择「找回已有订单」并输入业务单号。客户端也可通过 `POST /pay/reopen` 在 Authorization 头提交玩家会话，在表单体提交 `order_no`；成功只返回该订单的新私密链接。迁移保留历史订单、截图和付款状态。后台核对只需订单号。
