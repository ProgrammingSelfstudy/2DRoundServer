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
chmod 600 configs/prod.yaml
chown -R 2dround: /opt/2dround

cp 2dround-*.service /etc/systemd/system/
cp Caddyfile /etc/caddy/Caddyfile
systemctl daemon-reload
systemctl enable --now 2dround-loginhttp 2dround-gateway 2dround-admin
systemctl reload caddy
```

管理员的初始密码只在 admin 第一次启动时打印一次：

```sh
journalctl -u 2dround-admin | grep -i password
```

## 3. 传 H5 页面和资源（本机）

```sh
rsync -az --delete ~/Documents/code/2DRoundClient/mini/build/web-mobile/ root@服务器IP:/opt/2dround/h5/
rsync -az          ~/Documents/code/2DRoundAssets/build/dev54/           root@服务器IP:/opt/2dround/cdn/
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
- 新建版本 `dev54`，清单地址 `https://你的域名/cdn/manifest.web.json`，然后发布

## 5. 检查

```sh
curl "https://你的域名/loginapi/client/config?platform=h5&ver=0.1"   # 有 cdn_base 和已发布的 release
curl -I "https://你的域名/cdn/manifest.web.json"                     # 200
```

手机用移动数据打开 `https://你的域名`，注册登录，进主城。测试的人都有账号后，把 `configs/prod.yaml` 里的
`auto_register` 改成 `false` 并 `systemctl restart 2dround-loginhttp`，这会关闭首次登录时的自动开户，显式注册接口仍可使用。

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
