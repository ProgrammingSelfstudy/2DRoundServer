# 英雄技能系统技术方案对比（反编译原版、当前 H5 与改造方案）

沿用原版分工，由**服务端决定命中谁，客户端按战报演出**。后台已能分别配置伤害和附加效果的目标，并从配置生成说明。正式 H5 已移除角色回位后的固定等待。三星 Galaxy A16 主线实战中，艾斯五人群攻回位到下一人启动攻击动画从 201.5 ms 降至 1.7 ms。

文中“原版”依据 APK 还原的 Cocos2d-x Lua 客户端和原服抓包。改造前的基线是本地 Go 服务端 `23a9f08` 与 Cocos Creator 客户端 `840963d`。“改造方案”是对照用的目标设计，已落地内容和验证结果见下文。原服后台如何配表、如何发布、选敌随机算法和完整伤害公式，现有材料无法还原。[原版还原工程][restoration] · [原服战斗协议记录][flow]

## 本次接入与验收

本机使用原有管理员账号登录。当前五人示例绑定至五星艾斯的主动技能，第 2 回合起可用，冷却 3 回合。[原游戏后台的技能配置](http://127.0.0.1:18890/#/skills) · [正式 H5 游戏](http://127.0.0.1:8793/)

原游戏管理后台的「技能配置」已接入 Claude 调参台的 76 条技能配置和自动说明。修改目标人数、排序、倍率或冷却后，草稿说明会重新生成。选择游戏英雄的技能编号并发布后，新开的 H5 战斗读取对应版本。在后台点「测试预览」可以先看未发布的草稿。[管理端](../web/admin/src/views/skills/index.vue) · [配置与版本](../internal/store/skill_publication.go)

以「燎原」绑定五星艾斯主动技能 `151101` 为例。后台预览使用六个存活敌人，主线实战使用第 10180 关的五个敌人。表中人数按实际扣血的不同站位计数。

| 后台伤害人数上限 | 正式 H5 预览中掉血的站位 | 主线实战战报中掉血的站位 | 追加灼烧 |
| --- | --- | --- | --- |
| 5 | 10、11、12、13、14 | 13、14、15、16、18 | 两名已命中的存活目标 |
| 3 | 10、11、12 | 13、14、15 | 两名已命中的存活目标 |

预览由 Go 生成战报，正式 H5 主线战斗画面播放。后台收到的是画面播放前后的血量差。实测也用正式 H5 登录验收服并挑战第 10180 关，分别收到五人和三人扣血战报，画面完成第二回合后发出 `20005` 确认。主线回归测试从网关发起挑战、解码 `20004`，把技能设为首回合可用并降低倍率，便于同时核对人数和灼烧。预览另外验证了只剩两人和零个敌人的情况。本次验收覆盖配置、说明、选敌和演出，群攻收尾的帧耗时仍以本文后面的独立测量为准。[实战与预览适配](../internal/game/skill_publication.go) · [网关回归测试](../internal/game/skill_publication_test.go)

本机重启后，可在 `2DRoundServer` 目录的两个终端分别启动游戏服务和正式 H5。下面的配置文件沿用本机原数据库和管理员账号。

```sh
go run ./cmd/devall -config data/h5-skills-local/dev.yaml
```

```sh
python3 ../2DRoundClient/mini/serve.py 127.0.0.1 8793 http://127.0.0.1:18891 ../2DRoundAssets/build/h5-20261127-campaign-status
```

## 三种方案有什么区别

| 比较项 | 原版（反编译与抓包） | 改造前的 Go / H5 | 改造方案与收益 |
| --- | --- | --- | --- |
| 谁决定打几个人 | 原服逐目标下发结果。“影骑线”的说明分别约定了伤害和偷取的范围 | Go 从提取后的技能表选人。中文中的多个范围容易被压成一个 `how / n` | 每个效果引用指定的目标组。策划能分别配置“全体伤害”和“随机三人偷取” |
| 描述和数值 | 技能详情读取本地技能行的 `des`，可直接还原原版措辞 | Go 读规则表，H5 详情读独立导出的 `hero_skill_info.json`。当前公会减伤还在施法时查描述中的“魔法伤害”等词。[H5 数据加载][tip-data] | 同一份定义用于战斗结算和生成说明。人数、倍率、伤害类型可校验，改措辞也能维持原有结算 |
| 正式战斗与图鉴 | 战报给出施法者和逐目标效果，Lua 按效果 ID 选择动作与特效 | 正式 H5 已能按站位播放。图鉴最多摆一个敌方木桩，难以发现三人、五人之间的差别 | 复用现有 Go 结算器，为多木桩阵容产生示范战报。策划在发布前就能看到实际选中的站位 |
| 播放节奏与资源加载 | 动作队列按完成回调推进，支持速度档位，开场按参战技能排入异步资源队列 | 正式 H5 每次行动回位后固定再等 200 ms。已有单技能预热入口，正式回合直接进入播放 | 按必要动画事件衔接下一招，统一播放速度，提前分批准备即将用到的动作和特效。分别改善招间停顿与首次命中的长帧 |
| 内容生产与维护 | 原版动作、命中事件、效果编号和实战战报都是可复用的还原依据。原服后台流程未知 | 现有提取表已覆盖 2,052 条技能记录，代码已有选敌、护盾、结算和录像能力 | 后台草稿可试算、按版本发布和回滚。已有机制改参数只改配置，新增玩法仍需执行器、测试和相应表现支持 |

## 速度和性能

### 艾斯五人群攻后的停顿

第一组测量单独验证移除固定等待的效果。在三星 Galaxy A16（SM-A165F，Android 16，Chrome 156）上，专用测试角色在正式 H5 主线第 10180 关第 2 回合释放「燎原」`151101`。艾斯位于站位 9，下一位出手的是站位 18 的敌人。两人的行动已随同一条 `20004` 战报到达手机。

| 从艾斯完成回位开始计时 | 修复前 | 修复后 |
| --- | ---: | ---: |
| 主线实战，到播放器取出下一人的行动 | 200.4 ms | 0.1 ms |
| 主线实战，到下一人的攻击动画启动 | 201.5 ms | 1.7 ms |
| 在该手机上重放同一份实战战报 3 次，到下一人的攻击动画启动 | 203.5、202.0、201.6 ms | 1.0、0.7、1.0 ms |

修复前的 H5 在弹道命中、伤害处理和角色回位完成后，对每次行动再执行一次 `wait(200)`。修复后正式战斗在回位完成时直接处理下一次行动。真机修复前后的实战都记录到站位 13、14、15、16、18 五条血条扣血，战报分别给其中两人施加 2 回合灼烧，客户端均发出第二回合的 `20005` 播放完成确认。相同战报的重放使用正式主线播放器，计时终点是下一位角色启动攻击动画的位置。[播放收尾][tail] · [战报与回合确认][flow-h5]

最后一次扣血与回位之间还有一次贴图上传。手机原始实战在这段出现过 133.4 ms 的长帧，单独移除固定等待后仍观察到 111.1 ms，约在回位前 0.54 秒开始。另一次采样里，96.0 ms 的主线程任务有 86.9 ms 落在 WebGL 的 `texSubImage2D`。逐张记时查到三张敌人的受击贴图和一张命中特效在此时首次上传。

正式 H5 现在用浏览器的 `createImageBitmap` 提前解码角色和特效的普通 Spine 贴图，保留原来的非预乘 Alpha。解码器不可用或拒绝图片时，使用 Cocos 原有的图片加载器。四张贴图在同一台手机的两次对照试验中，上传调用合计从 127.4 ms 降到 33.6 ms。这个数字只统计这四次上传，整招还包括动作和受击演出。[贴图加载实现][spine-images]

### 最终构建的电脑网页验收

在电脑 Chrome 158、Intel UHD 630、390 × 844 视口下，用同一份五目标战报在改动前后的正式主线播放器各重放三次。表内两行分别记录启动角色攻击动画和随后浏览器的首次帧回调，两者均从艾斯回位完成时计时。

| 同一份战报的三次重放 | 修改前 | 最终构建 |
| --- | ---: | ---: |
| 回位到下一人启动攻击动画 | 201.9、201.3、202.3 ms | 1.7、1.0、0.2 ms |
| 回位到启动攻击后的首次帧回调 | 210.7、246.5、208.2 ms | 12.9、7.6、54.7 ms |

电脑浏览器直接登录正式 H5 并挑战第 10180 关，实战测得回位到下一人启动攻击动画为 **1.2 ms**，到随后的首次帧回调为 **10.6 ms**。艾斯命中五个站位，两人获得两回合灼烧。另用本机直接提供的正式构建完整播放第二回合，也收到五条伤害和客户端播放完成确认。首次命中后的受击演出仍有波动。一次实战在回位前记录到 383.3 ms 的帧间隔，另一次同关 CPU 采样在扣血到回位之间的最长帧为 16.8 ms。

电脑 Chrome 还校对了三张受击贴图和一张命中特效，共 7,340,032 个像素。两种加载方式在 WebGL 读回的透明度和可见颜色一致。关闭位图解码接口、模拟解码被浏览器拒绝，两种情况均成功通过 Cocos 原有加载器创建贴图。[贴图加载实现][spine-images]

### 桌面播放同一份战报的 8 次行动要多久

取原服海底监狱第 36 层第 2 回合。原始战报 `20004` 有 8 次行动，其中包括五目标“影骑线”。把第一次抓包的开场、第 1 回合和第 2 回合依次送进当前 H5 海底监狱的正式播放器，从第 2 回合收到战报 `20004` 计时，到客户端发出播放完成确认 `20005` 为止。两端都包含 8 次演出和回合末状态。原服用抓包时间戳，H5 用本地协议队列和真实画面，排除了网关往返。[原服开场][opening] · [原服战报][five] · [回合确认][round-ack] · [H5 海底监狱入口][tower] · [H5 回合计时边界][flow-h5]

| 播放条件 | 第 2 回合耗时 | 这个数字能说明什么 |
| --- | ---: | --- |
| 原版客户端，原服首次抓包 | **6.316 秒** | 这一份战报的原始参照。另一次同层同回合记录为 6.711 秒，8 次行动里有一个技能不同。[第二次战报][repeat] · [第二次确认][repeat-ack] |
| 修复前的正式 H5，桌面重放首份战报 2 次 | **11.982、12.167 秒** | 每次都走了 8 次收尾等待，等待累计分别为 1.605、1.609 秒 |
| 同一 H5，实验中仅将收尾等待从 200 ms 设为 0，重放 2 次 | **10.382、10.383 秒** | 相同的 8 次行动和回合确认都走完。单改收尾就能解释约 1.6 秒，剩余差距还需核对播放倍速和各动作时长 |

H5 在同一浏览器会话内交替测“现状、零等待、现状、零等待”。每次重置战场并先播第 1 回合。第二轮对照在已有资源缓存的条件下，整回合由 11.982 秒降至 10.382 秒。重放使用原服下发的目标站位与数值，因此结算差异不会混入这组播放时间。

原版两次开场的 `play_speed` 都是 3。Lua 把这个档位映射到动作表中的 `270 / 100 = 2.7`，用于角色动画。当前 Go 的塔玩法开场固定发 1。即使重放带 3 的原包，H5 正式角色动作仍使用基础倍率 1 乘以个别动作的校正值。原服和桌面浏览器的设备、运行时和倍速条件不同，表中秒数可对照玩家等了多久，要判断两种渲染器谁更快，还需要同设备、同倍速的帧数据。[原版速度档][speed-map] · [动作速度表][speed-table] · [换算方式][speed-read] · [Go 开场速度][speed-go] · [H5 动作速度][speed-h5]

### 玩家感觉的两种“卡”发生在哪里

| 测量位置 | 修复前的桌面实测 | 单项对照实验 | 为什么改 |
| --- | --- | --- | --- |
| 动作主体结束至本次行动播放完成 | 同一招“炎戒·阳火”打 1 人为 200.7–202.1 ms（4 次），打 5 人为 200.5–201.5 ms（6 次）。这段画面仍在刷新，收尾附近的帧间隔中位数约 16.5–16.9 ms | 五目标只把末尾等待临时设为 0，动作结束后 0.3–0.6 ms 即可进入下一次行动（4 次） | 与“群攻播完停一下”最吻合。消除回位后的空等，同时保证弹道命中、受击和死亡按序播出 |
| 第一次五人群攻的命中瞬间 | 两个新浏览器上下文中，命中附近的最长单帧分别为 98.3、85.5 ms | 另两个新上下文中，在施法前预热同一招，最长帧为 44.6、23.9 ms。预热本身分别花了 475.7、205.9 ms | 资源准备会占时间。应在开场或上一动作期间分批进行，限制并发与每帧主线程工作，同时测量从进场到可操作的耗时 |

两组桌面对照均在 Chrome 上运行，使用 Cocos Creator 3.8.8、Intel UHD 630、390 × 844 视口和 DPR 1。单招测试使用“炎戒·阳火” `151101`，场上始终是 1 名施法者和 5 个木桩，只改变战报命中的人数。样本无死亡或附加触发，以动画完成、命中回调及渲染帧时间戳计时。命中窗口取回调前 80 ms 到后 230 ms。持续连放的 P95 帧时间和线上网络耗时仍待验证。[H5 播放收尾][tail] · [单技能资源准备][prepare]

### 服务端结算花了多久

| 当前 Go 基准 | 每次操作耗时 | 每次分配 |
| --- | ---: | ---: |
| 同一随机伤害技能从 6 人中取 1 人，施法并编码 `20004` | 6.43–6.82 µs | 3,208 B，83 次 |
| 同一技能从 6 人中取 5 人，施法并编码 `20004` | 16.14–16.92 µs | 10,200 B，216 次 |
| 6 对 6 合成战斗，演算 15 回合并编码每回合的 `20002 / 20004` | 3.09–3.25 ms / 场 | 约 1.66 MB / 场 |

Intel i7-8700B，Go 1.27.1。每项做 3 轮、每轮 300 ms 的微基准，区间取 3 轮的单次平均耗时。计入本地结算和协议编码，数据库、网络、并发排队另计。五目标确实增加了约 10 µs 和分配量。对于这次播完停顿，桌面客户端的固定等待可以直接解释约 200 ms。原服服务端 CPU、线上吞吐和新设计的耗时都缺少同条件测量值。[现有选敌][select] · [现有施法][cast]

改造后，规则校验和说明生成放在发布阶段。每次施法只读内存中的版本快照，每个被引用的目标组只抽取一次。机制还原得越完整，结算成本也可能越高，例如“影骑线”从实际伤害三人恢复到五人就多了两笔伤害。新方案的服务端开销应在迁移后用相同阵容、种子、编码和分配指标复测。

## 一个能说明为什么要改的技能

多弗朗明哥的 **“影骑线”** `517301` 一级描述写了两件事。对敌方全体造成 104% 魔法伤害，从随机 3 个目标身上各偷取 1 个增益，排除援护、结界等效果。原版技能行的 `count` 却是 1。把这个字段或描述里出现的第一个数字当作整招的人数，都会得到错误结果。[原版技能行][shadow] · [原表字段][fields]

| 同一招的证据 | 结果 |
| --- | --- |
| 原服第 36 层第 2 回合，施法者站位 13，对面 5 人存活 | 外层首要目标是 5，内层有 5 条 `effect_bid=5173011` 的伤害。按战报顺序，站位为 **5、9、4、2、6**，HP 分别减少 **1550、1456、1552、1183、1190**。[回合开场][alive] · [原始 20004][five] |
| 当前 Go，用相同技能 ID、5 个合法目标、固定随机种子 17，结算后编解码 `20004` | 提取表给整招设了 `random/3`，只生成 **9、2、6** 三个受伤站位，效果编号是 `5173001`。[当前规则表][rules] · [从中文提取规则][extract] · [施法实现][cast] |
| 拟改的后台配置 | 伤害效果引用“敌方全体”，用已验证的 `5173011` 展示这段伤害。偷取效果单独引用“敌方随机最多 3 人”，每人至多 1 个可偷增益，并配置排除类型 |

这五个目标结算后的 HP 依次为 2390、4396、511、2348、524，可用于还原回放验收。原版技能行列出的 `effect_list` 是 `[5173001]`，客户端另有战报实际使用的 `5173011` 表行。五条伤害的 `buff_list` 均为空，因此全体伤害有实战依据。偷取的候选是否要求命中、抽到没有可偷增益的人是否补选，需要有可偷增益的原服样本再定。[原版效果行][shadow-fx] · [第二次五目标战报][repeat]

“火焰龙王” `150301` 是另一种错误。描述写“随机3名敌人”，提取器识别“随机 N 个”，结果变成 `front/1`。本地用六人阵运行旧配置只伤到站位 11，临时改成 `random/5` 后伤到 16、13、11、15、12。相同的 Go 选敌器已经能打五人。这招正式迁移时应按原文配置三人，并给“目标速度较低时伤害提升 15%”单独建条件。[提取逻辑][extract] · [技能数据][rules] · [选敌器][select]

## 原版是怎样把一招播出来的

1. **角色和技能。** 星级表决定英雄各技能槽使用的技能 ID。技能表存放等级、冷却、首次释放回合和 `des`，详情窗读取说明。表现层用 `effect_bid` 查动作、特效和拆段参数。[英雄星级表][stars] · [技能详情][tips] · [效果读取][effect-read]
2. **战报和调度。** `BattleController` 处理 `20027` 开场、`20002` 回合开始和 `20004` 技能战报。客户端开场准备后发 `20001`，回合开场播完发 `20019`。随后 `BattleModel.addRoundData → initOrder → beginPlayEffectAction → playOrder` 按施法者和效果编排行动，整回合播完发 `20005`。[协议分发][controller] · [战报入队][enqueue] · [效果分组][grouping] · [行动收尾][finish]
3. **命中、动画和资源。** `SkillAct` 监听 Spine 的 `hit / attack / back`，`BattleModel.playMagic` 按战报站位处理血量和状态。`split_hurt` 可以把一笔伤害分成多次飘字。开场按参战者技能搜集资源，通过异步队列加载纹理。[协议字段][protocol] · [动画事件][events] · [血量与飘字][magic] · [开场准备][preload] · [纹理队列][texture]

主城挂机背景另走 `20061` 和本地选敌。当前 H5 挂机也有独立的单目标编排。本文的五目标对照和回合性能数字都来自正式战斗路径。[原版挂机入口][hook] · [原版挂机选敌][hook-target] · [H5 挂机][hook-h5]

## OOA 面向对象分析 · 技能的业务模型

**技能定义**按等级用 `skill_bid` 标识，包含释放条件、目标组、有序效果和描述模板。**一次施法**记录施法者、各组入选的单位和逐目标结果。当前血量、护盾、状态、冷却和随机源属于本场战斗。后台可以预先校验人数和效果引用，真正命中的站位由施法时的战场决定。

- **“随机攻击最多 5 人”**先筛存活且可被选中的敌人，按稳定站位顺序建立候选，用本场随机源无放回抽取。6 人取 5，5 人取 5，3 人取 3，0 人则该攻击段结束。“全体”对六人阵取六人。
- **人数、段数、掉血人数分别记录。** 同一目标组在本段施法中只选一次。“五人各打一次”和“一人连击五次”分别用目标上限和 `hitsPerTarget` 表达。护盾全吸收仍占一个目标，应能从战报核对站位和护盾变化。
- **附加效果明确写出从哪里选。** “攻击五人，使其中一人眩晕”从这五人中剩余的合法目标取一人。“再攻击另一名敌人”则建立新组，并按规则排除前一组。

### 后台配置示例

下面这条“群雷”是设计样例，借用已有表现资源 `2441001`。把 `count` 从 5 改为 3，发布后说明、结算和木桩预览应同时变成三人。

```json
{
  "skillBid": 990501,
  "name": "群雷",
  "kind": "active",
  "firstRound": 1,
  "cooldownRounds": 2,
  "targetGroups": {
    "victims": {
      "side": "enemy",
      "state": "alive",
      "order": "random",
      "take": { "mode": "upTo", "count": 5 }
    }
  },
  "effects": [
    {
      "kind": "damage",
      "group": "victims",
      "school": "magic",
      "attackPct": 120,
      "hitsPerTarget": 1,
      "effectBid": 2441001
    }
  ],
  "textTemplate": "targeted_damage"
}
```

模板根据字段生成 **“随机攻击最多 5 名存活敌人，对每名目标造成一次攻击力 120% 的魔法伤害。”** 策划可编辑名称、背景文案和措辞模板。人数、倍率、概率和回合数由同一份配置填入。伤害类型使用 `school` 枚举，公会减伤也读取该字段。[当前按中文判定减伤][guild]

## OOD 面向对象设计 · 模块与职责

```mermaid
flowchart LR
    A[后台草稿] --> B[校验并发布技能版本]
    B --> C[按模板生成技能说明]
    C --> D[H5 详情]
    B --> E[Go 选目标并逐项结算]
    F[实战阵容或预览木桩] --> E
    E --> G[逐目标战报 20004]
    G --> H[H5 正式战斗与预览]
```

| 模块 | 输入、输出和变更边界 |
| --- | --- |
| 技能目录与描述生成器 | 建议在 Go 的 `internal/skill` 中定义 `SkillDefinition`、版本快照和 `Describe(def)`。后台发布前验证目标组引用、人数、效果处理器、表现资源和模板占位，按字段回报错误。模板只在内容版本变化时生成或缓存 |
| 选敌器 | 从现有 `targetsOf / pickTargets` 提炼 `SelectTargets(view, rule, rng)`。输入只读战场、规则和本场随机源，输出有序且唯一的单位标识。伤害、治疗、状态复用筛选、排序和取样逻辑。[现有选敌][select] |
| 施法与效果处理器 | `fightSim.castSkill` 读取开战快照，沿用冷却、回合与已有数学公式。它缓存本次施法的目标组，依次交给伤害、治疗、施加状态、驱散或偷取处理器，记录各段对 HP、护盾、Buff 的实际变更。[现有施法][cast] |
| 战报适配器与播放器 | `CastResult` 保留每个效果及目标，适配成已有 `20004.skill_plays[].effect_play[]`，含 `target / effect_bid / hp_changed / hp / is_hit / is_dead / buff_list`。H5 逐条按站位播放。外层 `target` 用于主目标，无法表达完整名单。[H5 正式战斗][play-h5] |
| 后台试算与 H5 图鉴 | 后台可选 0、3、5、6 个木桩，固定种子预览说明、站位与 HP。发布时用同一结算器生成标准阵容的示范战报。H5 网关可按技能 ID 批量返回说明、冷却与示范引用，客户端按 `(revision, skillBid)` 缓存。现有纯动作预览会跳过 HP 更新，需要展示掉血时接入正式战报播放器。[现有详情][tip-h5] · [木桩预览][dummy] · [H5 血量播放][hp-h5] |

### 六项设计原则如何落到代码

| 原则 | 本系统里的判断标准 |
| --- | --- |
| 单一职责 | 选敌器给出站位，效果处理器改变战场，描述生成器组织句子。改文案时只触及展示层 |
| 开闭原则 | 调人数、倍率、已有状态只改配置。新增“优先攻击治疗者”时注册选择规则、校验和措辞，沿用原施法循环 |
| 里氏替换 | 随机、血量比例最低、攻击最高等选择器都履行相同契约。合法候选足够则取足上限，不足则全取，站位唯一，空集返回空 |
| 接口隔离 | 选敌器只读战场，伤害处理器只接所需状态操作，H5 详情只接展示数据。改后台发布接口不会牵连客户端播放器 |
| 依赖倒置 | 结算器依赖技能目录和可注入的随机源。运行时接已发布版本，试算可换成草稿和固定种子 |
| 迪米特法则 | H5 播放器只认识战报和资源 ID。数据库表结构和伤害公式的修改经各自模块封装 |

## 实施顺序、代价和验收

| 顺序 | 改动及代价 | 怎么验收 |
| --- | --- | --- |
| 1 · 先修播放收尾 | 必要表现完成后允许下一招开始，有意保留的停顿配在相应动作。随后让 Go 下发所选速度档，H5 在同一播放时钟下调度动作、弹道、命中与回位。代价是逐类校对动作和旧录像的节奏 | 用同一战报重放，分别切换收尾等待和速度档。逐个站位核对受击、死亡、多段伤害、弹道到达与回位，回合末状态完成后才发 `20005`。记录收尾等待及整回合耗时 |
| 2 · 缓解首次群攻长帧 | 仅准备下一次或本回合很快用到的动作、受击与特效，复用现有 `prepare`。把可提前的加载放到进场或前一动作的空隙，限制并发和每帧工作量。代价是缓存占用和作废时的回收 | 同一目标手机、同一技能分别做冷启动首次与热缓存连续释放，记录 P95 帧时间、最长帧、超过 50 ms 的帧数、进场到可操作时间及内存峰值。进场和点击也须流畅 |
| 3 · 配置跑通一个闭环 | 在现有 Go 后台和 `web/admin` 接入草稿、试算、发布。SQLite 存不可变发布版本，校验草稿基线，区服加载成功后原子切换。每场战斗固定开战版本，详情和预览按生效版本缓存。代价是维护版本、缓存和回滚 | 用“群雷”在六人阵中把 5 改为 3，核对说明、服务端主伤害站位、木桩与正式 H5 画面。另测候选不足、零目标、全护盾、全体和单体多段。战中发布时本场仍用旧版，新场读新版 |
| 4 · 分批还原真实技能 | 先迁“影骑线”“火焰龙王”“生命释放” `245301`，涵盖全体与偷取、速度条件、按生命比例选三名友军并按概率驱散。未迁移 ID 走旧路径，每个已迁移效果只执行一次。新效果执行器和原服证据核对是主要成本 | 固定种子交叉核对后台试算与实战，拿原服战报验证有证据的目标及状态，待核实效果保留标记。旧录像继续使用保存的逐帧战报。对照同阵容 Go 基准与手机帧测后再扩大覆盖。[现有录像格式][replay] |

后台发布、配置生成说明、多人预览和主线五目标战报已验收。已核实艾斯回位后的固定等待和首次受击贴图的上传耗时。原版倍速接入和更多机型的帧时间仍需单独验证。

[restoration]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/README.md
[flow]: ../testdata/captures/original-2026-10-20/NOTES.md#L17
[shadow]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/ePoCrKQkWA3vpiOwu2oNfOh02MOeNheW/skill_data1.lua#L5483
[alive]: ../testdata/captures/original-2026-11-01/followup-tower.jsonl#L22
[five]: ../testdata/captures/original-2026-11-01/followup-tower.jsonl#L24
[repeat]: ../testdata/captures/original-2026-11-01/followup-tower.jsonl#L64
[shadow-fx]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/ePoCrKQkWA3vpiOwu2oNfOh02MOeNheW/skill_data1.lua#L2181
[stars]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/ePoCrKQkWA3vpiOwu2oNfOh02MOeNheW/partner_data.lua#L27437
[fields]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/ePoCrKQkWA3vpiOwu2oNfOh02MOeNheW/skill_data1.lua#L4878
[tips]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/tips/view/skill_tips.lua#L83
[protocol]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/mmtZgQAwkKz4pG9sW05wVoadNxAlGKg9/net/proto_mate.lua#L25374
[effect-read]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/lua/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_model.lua#L463
[magic]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/lua/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_model.lua#L2341
[controller]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_controller.lua#L98
[enqueue]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/lua/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_model.lua#L804
[grouping]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/lua/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_model.lua#L401
[finish]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/lua/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_model.lua#L541
[events]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/new_view/skill_act.lua#L986
[preload]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/lua/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_model.lua#L1278
[texture]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/new_view/skill_act.lua#L1446
[hook]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_controller.lua#L765
[hook-target]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_loop2.lua#L100
[opening]: ../testdata/captures/original-2026-11-01/followup-tower.jsonl#L15
[round-ack]: ../testdata/captures/original-2026-11-01/followup-tower.jsonl#L25
[repeat-ack]: ../testdata/captures/original-2026-11-01/followup-tower.jsonl#L65
[speed-map]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/lua/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/new_view/battle_scene_view.lua#L2310
[speed-table]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/lua-restored-paths/ePoCrKQkWA3vpiOwu2oNfOh02MOeNheW/battle_act_data.lua#L4952
[speed-read]: ../../2DRound/2DRound-codex-restored-source-2026-10-18/outputs/readable-source/lua/0zWHhlnBORyiROK6lvI6VBn6vAbJRQqS/battle/battle_controller.lua#L526
[speed-h5]: ../../2DRoundClient/mini/assets/scripts/battlescene.ts#L309
[speed-go]: ../internal/game/star_tower.go#L312
[tail]: ../../2DRoundClient/mini/assets/scripts/battlescene.ts#L1107
[spine-images]: ../../2DRoundClient/mini/assets/scripts/cdn.ts#L35
[prepare]: ../../2DRoundClient/mini/assets/scripts/battlescene.ts#L858
[flow-h5]: ../../2DRoundClient/mini/assets/scripts/battleflow.ts#L89
[tower]: ../../2DRoundClient/mini/assets/scripts/startower.ts#L43
[rules]: ../internal/game/data/skills.json
[extract]: ../tools/extract_skills.py#L153
[select]: ../internal/game/fight.go#L341
[cast]: ../internal/game/fight.go#L818
[guild]: ../internal/game/guild_skill_effects.go#L62
[tip-h5]: ../../2DRoundClient/mini/assets/scripts/heroskilltip.ts#L132
[tip-data]: ../../2DRoundClient/mini/assets/scripts/skillpreview.ts#L28
[play-h5]: ../../2DRoundClient/mini/assets/scripts/battlescene.ts#L911
[hp-h5]: ../../2DRoundClient/mini/assets/scripts/battlescene.ts#L932
[dummy]: ../../2DRoundClient/mini/assets/scripts/skillplan.ts#L85
[hook-h5]: ../../2DRoundClient/mini/assets/scripts/hookplan.ts#L19
[replay]: ../internal/game/vedio.go#L93
