# 2DRound H5 与服务端上线风险评估

2026 年 12 月 9 日。H5 客户端 `24a703c`，服务端 `078c615`，均取自此次拉取的 `origin/main`。建议暂缓开放公网正式服。开放真实收款前先修复订单访问控制，开放玩家登录和奖励玩法前修复会话撤销与资产事务，并替换会泄露首个管理员口令的初始化流程。

原开发目录已有未提交的订单访问凭据和管理员初始化改动。可优先评审、合入，再用最终提交重新构建和测试。下列判断针对上述两个提交。

## 上线阻断项

| 风险 | 适用条件与影响 | 修复验收 |
|---|---|---|
| **P1 待支付订单的凭证可以被非所有者覆盖** | 人工收款启用时，查看订单和写入截图仅以订单号识别对象。业务日志会记录含订单号的路径，后台只读角色可查订单号。知晓订单号的人可以改变审核员所见的凭证。发货仍需管理员确认。 | 查看和上传分别校验所有者或短期、限用途授权。凭证更换保留审计历史，业务日志脱敏。用订单所有者、其他玩家、后台只读角色和过期授权验证权限矩阵。[玩家端写入](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/login/pay.go#L145) · [截图覆盖](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/store/pay.go#L297) · [请求日志](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/login/http.go#L35) · [后台角色权限](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/admin/server.go#L186) |
| **P1 封禁漏掉待选角会话** | 网关登录时检查账号状态，选角时复用缓存的账号。后台按角色查找并踢线，尚未绑定角色的连接可能在封禁生效后继续进服。控制服务调用失败时后台也会返回成功。 | 按账号撤销包括待选角在内的会话，进入或创建角色时复核有效状态。验证封禁操作与登录阶段交错时的结果，并让后台区分已撤销和待重试。[网关进入角色](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/login.go#L188) · [后台封禁](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/admin/handlers.go#L373) |
| **P1 部分玩法的余额与领取状态分开提交** | 精英赛发奖后另存领取记录，第二次写入失败可能重复发奖。购买挑战次数也可能扣钻后未加次数。回归礼包把奖励入账后推送给客户端，外层才保存领取标志，正常断线也可能造成已到账、仍可领。 | 在同一事务内复核资格、更新余额和玩法状态，提交后再通知客户端。覆盖事务回滚、重连和重复请求。[精英赛领取](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/elitematch.go#L721) · [购买](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/elitematch.go#L656) · [回归礼包](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/returnaction.go#L446) · [状态保存](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/returnaction.go#L256) · [现有事务接口](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/store/exchange.go#L12) |
| **P1 首次部署将超级管理员口令写入日志** | 全新数据库启动时会生成口令并写入常规 logger。生产配置会将其同时写到标准输出和滚动日志。读者还需能访问后台，且口令仍有效。 | 使用本机一次性初始化并通过私有输入提供凭据。新部署日志中不得包含口令。已按旧流程初始化的实例应轮换初始口令，核查日志归档的访问范围。[初始化](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/cmd/admin/main.go#L79) · [日志输出](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/config/config.go#L180) |

## 上线配置与玩法风险

| 优先级 | 发现与影响 | 修复与验证 |
|---|---|---|
| 高，取决于主机权限 | 部署步骤创建数据目录时没有指定私有模式，systemd 模板也没有设置私有 umask。数据库直接保存有效玩家令牌。用项目锁定的 SQLite 驱动在临时私有目录内创建空库，umask 0022 下主库、WAL、SHM 均为 0644。多账号主机还需结合父目录和 ACL 判断实际读取权限。 | 部署验收时以服务账号之外的身份核对数据目录、主库、WAL、SHM 和备份权限。数据目录使用 0700，私有文件使用 0600，令牌使用摘要匹配。线上文件模式待实机核对。[部署步骤](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/deploy/README.md#L18) · [服务单元](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/deploy/2dround-loginhttp.service#L6) · [令牌存储](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/store/accounts.go#L147) |
| P2 竞技公平 | 领地试炼按提交的槽位统计阵营条件，战斗使用筛选和人数限制后的阵容。未出场伙伴可能被计入门槛，结果影响奖励及新增周榜。 | 以服务端确定的同一份合法出战名单校验并结算。核对每种阵营限制下的实际出场成员。[阵营校验](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/element.go#L391) · [出场名单](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/fight.go#L1694) · [周榜结算](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/element.go#L447) |
| P2 竞猜规则 | 运营发布自定义技能时，常规巅峰赛应用当前技能库，竞猜结算使用冻结阵容却未注入对应技能库，赛果和全中任务可能偏离比赛规则。 | 生成赛程时固定技能修订，为同一阵容、规则及随机种子建立结算一致性回归。[常规比赛](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/peak.go#L189) · [竞猜结算](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/peak_predictions.go#L127) |
| P2 H5 会话持久化 | 支持记住密码的浏览器首次访问默认勾选。取消会删除保存的加密密码，登录后的会话令牌仍写入 localStorage，有效期内可自动恢复。共享设备或拥有同源脚本执行权限时影响更大。 | 让用户明确选择跨浏览器会话登录，未选择时使用临时会话。验证关闭页面、再次打开和退出撤销的行为。[登录偏好及持久化](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/mini/assets/scripts/h5login.ts#L231) · [恢复会话](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/mini/assets/scripts/h5login.ts#L319) |
| P2 发布控制 | 服务端可返回清单 SHA-256，客户端只检查版本和基本结构。同版本 CDN 内容错配时无法检出。客户端也读取强制升级标志，但启动过程仍挂载登录。 | 发布登记要求摘要，客户端先以可信配置中的摘要核验实际字节。以版本不兼容和清单错配作为发布验收项，最低可用协议版本由服务端执行。[版本配置](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/login/clientconfig.go#L39) · [清单处理](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/web/src/release.ts#L54) · [启动入口](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/mini/assets/scripts/boot.ts#L122) |

## 性能与容量

- **领地试炼的历史排名读取随全服数据增长。** 每次打开面板都计算往期每周排名，再选出当前角色。按仓库迁移建索引、运行原 SQL，在本机 SQLite 3.54.1 内存库中模拟单服 12 周，每名玩家每周一条成绩，预热 3 次后串行测 10 次。100 名玩家（1,200 行）中位数为 **2.46 ms**，1,000 名玩家（12,000 行）为 **21.68 ms**。这是单条 SQL 的耗时。宜在周结时保存角色的前三、前十累计次数，再在目标设备上验证接口 P95。[排名查询](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/store/territory_trials.go#L39) · [面板调用](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/h5_trials.go#L141)
- **精英赛持有玩法共享锁时向客户端同步发送。** 一个写入迟缓的连接会延长其他玩家等待这把锁的时间。可在锁内完成更新和回复快照，在锁外发送。[共享锁](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/elitematch.go#L325) · [网关发送](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/gateway/session.go#L114)
- **组队大厅和工单详情的返回大小随记录数增长。** 两者分别将完整列表封装为单帧。协议有固定上限，正常业务数据增长也可能造成编码失败和断线。应按编码字节预算分页，并给首页返回摘要。[组队大厅](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/arenateam.go#L793) · [工单详情](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/ticket.go#L184) · [协议上限](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/proto/frame.go#L37)
- **登录页等待整份资源清单。** 本次本地 CDN 夹具 `h5-20261127-campaign-status` 有 12,050 项，清单原始大小 2,108,493 字节，gzip 约 321 KB。可把登录必需资源独立成小清单，主城和战斗资源按需加载，再测冷缓存登录。线上 CDN 的资源版本和缓存命中率会改变结果。[登录依赖](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/mini/assets/scripts/h5login.ts#L62) · [清单加载](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/web/src/release.ts#L54)

- **外观选择界面重复读取同一玩家的数据。** 当前配置有 313 个模型，处理器逐一检查解锁条件。40 个皮肤模型分别读取皮肤，另外 273 个分别读取伙伴列表及角色。伙伴列表还会加载关联数据。宜一次读取角色等级、已拥有的皮肤和各伙伴最高星级，在内存中生成列表，用查询计数覆盖该请求。[遍历模型](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/rolemisc.go#L230) · [解锁判断](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/rolemisc.go#L180) · [伙伴查询](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/store/partners.go#L54)

## 候选包逆向暴露

用 Cocos Creator 3.8.8 从 `24a703c` 构建 Web Mobile 正式包（Debug 关闭），产物共 33 个文件，13,052,274 字节，含 17 个 JS 和 3 个 WASM。没有随包分发的 TypeScript 或独立 source map。libpag 脚本引用了一个包内不存在的外部 map。

- **普通玩家可读取业务协议和客户端常量。** 在本次编译的 `src/chunks/bundle.js` 中直接识别出登录路径和全客户端共用的签名常量。该脚本为 2,094,012 字节，本地 gzip 压缩后为 576,331 字节，SHA-256 为 `40aa7b9e7801af4edfb4b9410b0657bbf8a7b15d07a0783f26e4c3fb8ad5f8fe`。网关将此签名用于诊断，单凭常量不能证明能登录他人账号。身份、资格、价格、奖励与操作幂等性应以服务端状态决定。[客户端会话](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/web/src/session.ts#L7) · [网关签名处理](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/gateway/server.go#L367)
- **WASM 可以离线分析。** WABT 对 Bullet 和 Spine 模块生成了伪代码。libpag 的高级反编译器在本机报错，改用反汇编后成功输出 WAT，并可枚举 88 个导出符号。这三项是引擎或预览组件。
- **服务端发行物仍含符号。** Linux amd64 的登录、网关和后台程序都能读出提交 `078c615`，构建元数据均标为工作树干净。网关可列出 4,942 个项目函数或编译器生成的代码符号。这里的前提是能取得服务器二进制；H5 静态包不含这些程序。[服务端构建](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/deploy/build.sh#L9)

## 测试与放行条件

| 范围 | 当次结果 |
|---|---|
| 账号及游戏会话联机验收 | 候选 H5 对接本次受审的 Go 登录服务和网关，使用独立回环端口和新建 SQLite。浏览器一键注册、登录进入主城，刷新后自动恢复到同一角色。最终数据库为 1 账号、1 角色。首次导航到主城 9.19 秒（含注册操作），刷新到主城 10.63 秒，均为本地单样本。 |
| 主线首战 | 通过正常主城引导进入战役，客户端使用现有阵容，实际显示战斗及后续关卡奖励。停服后核实角色已升至 3 级、主线进度已落库。首战加载 1,016.6 ms，单样本，无 JS 异常。Spine 素材 3.4.02 与运行时 3.8.99 的版本提示重复出现，可选技能调参文件 404 后回退。此次浏览器联机验收覆盖主线前段，PvP 和高级试炼仅有代码及自动化测试证据。 |
| 登录首屏 | 新建 3 个 Chrome 配置分别冷启动，均到达有账号、密码和登录按钮的首页。项目的 navigation-to-login 指标为 7.730、7.215、6.748 秒，中位数 **7.215 秒**。每次记录 32 个子资源合计 9,911,117 字节（含响应头，不含主文档），无 JS 异常，站点图标返回 404。环境为桌面 720 × 1280、SwiftShader 软件渲染、本机未压缩的 CDN 夹具和合成配置响应，与生产 HTTPS 压缩及真机 GPU 有差异。 |
| H5 Web 与 Cocos | Node 22.23.4，执行 185 项，通过 185 项，跳过 0 项。先为该提交生成共享 TypeScript，再使用本机 Cocos 3.8.8 引擎夹具与 `h5-20261127-campaign-status` 资源包运行。抓包回归校验 14,620 条记录的字节往返，另报告 7 条解码值与夹具文本的差异。这 7 条仅计诊断。[断言范围](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/web/test/captures.test.ts#L68) |
| 客户端资源与预览 | Python 资源管线 12/12，预览服务与登录代理 7/7。Cocos TypeScript 检查通过。Creator 以该版本文档所述的退出码 36 返回，日志记录 Finished，复核了新生成的首页和脚本。[构建约定](https://github.com/ProgrammingSelfstudy/2DRoundClient/blob/24a703c4b473d1bd1c2d37b7983e3a5502d84c52/docs/H5_BUILD_AND_TIMING.md#L24) |
| 管理后台 | 现有 JS 单测 18/18，Vue 后台测试 52/52，类型检查及 Vite 生产构建通过。Vite 提示部分 JS 分块超过 500 kB。 |
| 服务端构建与静态检查 | Go 1.27.4，`go vet ./...` 通过，登录、网关和后台均成功交叉编译为 Linux amd64。 |
| Go 竞态检测回归 | 首次 `go test -count=1 -race -json ./...` 的游戏包触及包级 10 分钟上限。分组补齐后共执行 916 个不同的顶层用例，含游戏包 722 个。其中 914 项在取得完整结果的运行中均通过，1 项持续超时，1 项间歇失败。另有 11 个包无测试。日志未报告 `DATA RACE`。 |
| 已知依赖漏洞 | `govulncheck` v1.10.0 对本机全仓及 Linux amd64 三个服务入口均未报告已知可达漏洞，使用的数据库更新于 2026-12-04 UTC。后台 `pnpm audit` 的生产范围及含开发依赖范围均报告 0 条。 |

**两个 Go 失败项的复核**

- `TestRoleMisc` 在分组及随后 3 次单独的竞态检测中都超过外观列表夹具的 3 秒读时限，普通模式单独对照通过。应先消除按模型重复查询，再用生产构建及有代表性的角色数据测端到端延迟。[超时位置](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/rolemisc_test.go#L74)
- `TestReturnActionGiftAndSignin` 在分组运行中失败，随后 3 次独立竞态检测中 1 次失败、2 次通过，普通模式对照也失败。断言发生在领取前，测试在上一条回复后直接写入活动状态，处理器随后仍可能保存旧状态。应明确处理完成边界，隔离夹具写入，并为生产路径建立账户资产与领取状态原子持久化的回归。[测试写入及断言](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/returnaction_test.go#L91) · [处理器保存顺序](https://github.com/ProgrammingSelfstudy/2DRoundServer/blob/078c615957eb0ee3d17dab8e1fcaa81c6f262960/internal/game/returnaction.go#L256)

**放行条件。** 先把订单授权、账号撤销、奖励事务及管理员初始化修复合入同一候选版，重新跑权限、重试和断线回归，并关闭上述两项测试失败。预发布环境再核实数据库、日志、备份的实际访问权限，用目标手机、CDN 和预期在线人数验收登录、战斗与数据库 P95。生产支付渠道对账与人工确认流程需单独验收。
