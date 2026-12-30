# RelayIM-Go 面试讲稿

不用背接口名。先讲用户遇到什么问题，再讲我把哪件事拆开了、这么做能避免什么。面试官追问时，再翻后面的测试和实现记录。

## 开场：30 秒说清楚项目

> 这是个即时聊天项目。我主要想解决的是：网络一断，用户不知道消息到底发没发出去；重新登录后，也不知道哪些消息只是同步了，哪些自己真的看过。我的做法是把发送、送达、阅读和离线同步分开确认。这样遇到断线或重试，系统知道从哪一步接着做，界面也不会提前告诉用户“对方已读”。

## 核心设计：挑一个场景往下讲

### 对方不在线，为什么还能显示「已发送」？

> 我发一条消息，服务端先把它交给消息队列，确认写成功才回复「已发送」。这时候只是服务端接下了，不代表数据库已经存好，更不代表对方收到了。后台一边存历史，一边找对方在哪台机器在线。即使消息放进了那台机器的发送队列，也不算送达；单聊要等对方客户端真的收到并回报，才记作「已送达」。群聊不逐个人确认送达，避免一条消息跟着一堆回执。

### 断网重试，怎么避免同一句话发两遍？

> 最麻烦的不是明确发送失败，而是服务端已经收到、客户端却没等到回复。浏览器会先保存这次发送和它的编号，再发出去。断线重试时仍带原编号，服务端认得这是同一次发送，而不是用户又发了一条。界面上明确被拒绝的消息不会重连就自动刷屏，留给用户决定重试还是取消。这里不是保证网络上只投递一次，而是允许重复，按同一次操作处理。

### 为什么「同步到了」不等于「已读」？

> 比如手机一次补回 20 条消息，但我只看到前 5 条。同步位置可以走到第 20 条，阅读位置只能走到第 5 条。同步要等浏览器把数据存稳才确认；阅读要等用户在当前会话里看到消息才上报。每个人在每个会话里只存一条阅读位置，不为每条消息建一个已读记录。迟到的旧确认不能让位置退回去；前后顺序按历史消息的排序，也就是先比时间，同一时刻再比编号，不直接拿编号大小猜。

### 为什么不把所有聊天记录一次加载完？

> 打开会话先取最近的一页，往上翻再取更早的。加载新消息时，如果人正在读旧内容，就尽量让眼前那一段留在原位，只提示有新消息。这样既不用一次渲染整段历史，也不会因为一条新消息把人拉到底部，顺便把没看的内容标成已读。

## 前端四项：面试时怎么说

- **账号中心：** 登录、注册和改密沿用服务端的身份校验，改密后原登录失效，需要重新登录。头像放在私有存储里，用户查看自己的头像时拿短期有效的链接，不为预览把整个存储开放出去。
- **通知中心：** 好友申请和系统通知集中在一个入口。点「通知已读」只是把这条提醒处理掉，不等于打开并读完聊天；两件事各记各的。现在靠刷新和定时拉取，不说成实时推送。
- **会话管理：** 置顶、免打扰、隐藏、手动未读都是我在这台浏览器上的偏好，不是聊天事实。隐藏只是把会话从常用列表挪走，草稿和待发消息都还在。手动未读像夹了张书签，不会把对方已看到的「已读」撤回。
- **关系管理：** 好友可以看资料、拉黑和解除；群里只给有权限的人展示移出按钮。前端隐藏按钮只是避免误操作，后端仍要重新检查操作者身份和双方角色。

## 追问「你怎么验证的？」

> 我不只验证正常发一条。比如故意让发送确认晚到、接收方离线后再回来、刷新页面后恢复草稿，再看消息状态和本地数据是否正确。先单测容易出错的状态，再用真实浏览器配固定响应测界面，最后让浏览器连真实网关、数据库和消息队列跑一遍。这三种验证的结论分开讲。

登录页还有个小例子：以前没登录就能看到背景里的示例聊天，容易被误会成账号数据已经加载。现在首屏只显示登录页，主动点「免登录体验演示」才加载示例；退出后回登录页。已在本地浏览器验证桌面和手机布局、演示入口，以及连接本地真实后端的登录和退出；没有把这次本地检查说成新的 GitHub CI 通过。

红包已退出封版运行范围；下面提到它的段落是旧版本记录，不作为当前能力。

## 封版前的聊天体验补充

- **怎么找回原话？** 会话内搜索从最近的已存历史往前找，分批请求，不需要为封版再建搜索服务。点结果只看上下文，不默认替用户标已读。引用回复只带原消息的编号，后端确认是同一个会话；断线重试还是同一个引用。
- **长聊为什么要限制内存？** 页面少画不代表内存少存。现在保留正在看的窗口附近，旧消息仍能从本地或服务端重新翻出来，待发、失败的消息不跟着裁掉。界面分别提示连接中断、正在补消息和具体发送失败。
- **在线提示丢了怎么办？** 系统通知先存稳，再发一个“去刷新”的小提示；没有路由或提示发送失败，通知仍在，重连和定时刷新继续对账。通知已读和聊天已读是两回事。会话列表的快捷操作只改本地偏好。

验证：在不含其他会话路由改动的快照上，Go 全量、竞态检查和 vet 通过；前端 23 项单测、两套本地浏览器回归通过，翻过 850 条缓存历史后仍能回到最新消息。独立 Compose 完整联测也通过：真实浏览器验证通知提示、会话选项、历史定位和对端显示引用，之后继续跑原有协议与 Kafka、Redis、MySQL 故障恢复，输出 `full-system e2e passed`。这是本地实测，不是新的 GitHub CI 结果。

<details>
<summary>备查：实现细节、失败复盘与验证记录</summary>

维护时仍按「故障场景、设计取舍、验证结果」记证据；下面是供追问核对的原始记录，不需要照着念。

## 2026-12-13 · 消费者接管后，谁还能把消息转入死信队列？

A 拿到一条格式错误的记录后暂停，B 用 `XAUTOCLAIM` 接管。旧代码里，A 恢复后仍会先写死信，再确认并删除 B 正在处理的记录。B 按已经拿到的内容继续处理，同一个 Stream ID 就能留下两条死信。即使消费者没有换人，重复执行失败处理也会写两次。

现在只有当前持有人能完成这一步。`service/realtime/delivery_stream.go` 在一个 Lua 脚本中用 `XPENDING` 精确查询条目，已确认或已换人的请求直接返回。匹配时先写死信，再执行 `XACK` 和 `XDEL`。写死信失败会保留原条目，供后续重试。正常投递没有增加查询。死信仍只保留原条目 ID、消息 ID、原因、载荷摘要和失败时间。

这项保护依赖不同消费者使用唯一名称，按单个 Stream 条目生效。脚本涉及两个键，验证范围为单实例 Redis。Lua 阻止并发命令插入，不能回滚已成功的命令。投递仍为至少一次，Stream 确认不代表客户端送达或已读。SendAck、DeliverAck、ReadAck、Offline ACK 各自的含义都保持不变。

- 本地复现用 `go test -p 2 -count=1 -v ./service/realtime -run '^TestDeadLetter'`。修复前重放得到两条死信，接管后旧消费者把 Pending 从 1 清到 0。修复后重放只留一条，旧消费者返回时仍有一条 Pending，B 处理完才清零。写入失败后恢复、队列满且重试耗尽也通过。
- 本地回归用 `go test -p 2 -count=1 ./service/realtime ./service/message ./service/offline ./tests/contracts`，116 项顶层测试通过，另有 1 项真实 Redis 测试单独执行。网关 41 条路由契约通过。`go vet -p 2 ./service/realtime` 和 `go test -p 2 -race -count=10 ./service/realtime -run '^Test(DeadLetter|Delivery|ClaimCursor)'` 通过，后者有 macOS 链接器 LC_DYSYMTAB 警告。
- 真实依赖仅使用本地临时 Redis 8.6.2。用 Go overlay 把测试连接从 miniredis 切到独立实例，复现同样两项失败，修复后四项通过。原有 `TestRedisDeliveryEnqueueRealRedis` 单独通过。未运行完整 Compose 或 GitHub CI。

## 2026-11-17 四项前端闭环：账号、通知、会话、关系

本轮复用原有授权 HTTP、WebSocket 和持久队列，不换前端框架，不增加微服务或消息排序体系。红包保持冻结：没有改业务、资金规则、服务入口或 migration，保留原有兼容回归。

| 闭环 | 失败场景 / 原缺口 | 实现取舍 | 不能夸大的边界 |
| --- | --- | --- | --- |
| 账号中心 | 只有密码登录；私有 MinIO 直链不能被宿主浏览器访问；改密后旧身份不应继续使用 | 验证码注册/登录、脱敏资料、头像上传/私有短时签名预览、改密后重登录；开发 relay 仅允许固定对象源和头像路径，限制体积，不转发 Bearer | 无昵称编辑 API；令牌不落盘；没有多设备登录；历史外部头像不可直接签名 |
| 通知中心 | 好友申请与系统通知缺统一入口；通知已读容易误用聊天 ACK | 独立通知列表/分页、申请计数、导航和单条/批量/全部通知已读；精确 int64 数组序列化 | 仅未读列表；前台 30 秒刷新计数，不宣称实时通知 Push 或快照分页；不修改聊天 Read Cursor |
| 会话管理 | 置顶、免打扰、隐藏、手动未读若共用 cursor 会破坏服务器事实；删除 UI 会话可能丢草稿/待发 | IndexedDB v5 独立 preferences，账号/会话隔离；隐藏列表可恢复，手动未读仅本地书签；不触碰消息、draft/outbox/sync/receipt stores | 偏好不跨浏览器；免打扰仅数字徽标静默，不阻断投递/回执；手动未读不回退 Read Cursor |
| 关系管理 | 无资料卡、拉黑恢复和角色范围内的移出成员操作 | 资料卡/拉黑/解封复用已有 API；只展示较低角色移出入口；服务端仍执行最终授权；操作确认及异步账号/页面代次隔离 | 无新权限体系，无管理员任命/群主转让；保留已有群主退出限制 |

### 面试讲法

“我把 IM 客户端的状态分成服务端事实和本地偏好：发送/送达/阅读/同步四种确认仍各司其职，通知已读另走 HTTP；手动未读不能回退阅读位置。置顶、隐藏等存为账号隔离偏好，不删除未发工作。头像使用私有桶短时能力而不是改成公开桶，开发代理只连接固定端点。验证分为纯状态、真实 IndexedDB/Chromium、真实后端 Compose E2E，不能把 mock 浏览器通过说成端到端业务通过。”

### 验证入口与本轮记录

- `node --test frontend/*.test.js`：新增偏好筛选/稳定置顶/不改 cursor、三种认证意图、通知精确 int64、kick 特殊 wire 合同、非 JSON 拒绝响应、头像 relay SSRF/命名空间拒绝；共 22 项。
- `scripts/browser-management.mjs`：真实 IDB 升级/刷新、账号隔离、隐藏恢复、草稿/outbox 保留、通知三种已读、资料/拉黑/角色控制、注册/验证码/改密失效；HTTP/WS 为固定响应，不能作为真实服务证据。
- `scripts/browser-backend-e2e.mjs`：扩展现有真实链路，使用容器私有 FileSender 实际投递验证码，不 mock 验证接口；验证私有头像上传预览、改密和重新登录、通知导航/已读、偏好恢复、拉黑/解封及群主移出成员；既有回执/离线/故障回归不移除。
- Go 新增自有头像签名范围/跨用户拒绝/非法 URI、资料预览与历史头像兼容；MySQL 无 schema 改动，HTTP 增加可选 `avatarPreviewUrl`，并对齐头像/改密的既有 runtime 合同。
- 本地 Go 全量、vet、race、22 项 Node 和原有 7 组浏览器检查已通过；新增 4 组管理浏览器检查通过，并补充手机宽度无横向溢出、旧账号迟到 401 不使新账号失效、拉黑后禁用新消息发送等断言。Go 全量/vet/race 还在不含其他会话路由改动的干净 worktree 独立通过。真实后端结果见下面验收结论；主分支最终文档提交按其 SHA 另行核对 CI。

首轮真实集成暴露了有价值的合同差异：已有 `/api/group/kick` 要求字符串 `sessionId`，消息/邀请/退群则用数字。通用 wire 序列化错误转换导致群主移出请求失败；不能通过改老接口迁就前端，而是在该路径保留字符串，operator/member ID 仍精确数字序列化。原 mock 能接受任意类型，没有发现此问题；现补严格原始 wire 断言和真实后端移出成员流程。首轮 CI 的 Go、浏览器、MySQL 通过，但集成失败，不能记录为“全绿”。

第二轮已通过真实群主移出，随后发现头像 runtime handler 严格仅接受 `uri`，旧生成 DTO 中的 `userId` 提示与实际实现不同；客户端去掉多余身份字段，源合同和生成 DTO 同步为既有 runtime 契约，仍完全由认证上下文确定用户。不放宽解析器来容忍前端多传字段，并新增真实 Chromium 上传/保存/短时预览与严格请求字段断言。另补默认密码登录只展示当前模式字段的回归。失败记录保留，完整验收以之后实际通过的 SHA 为准。

第三轮真实头像上传、刷新后私有预览和验证码登录均已执行成功，改密时暴露生成层与业务层合同冲突：生成层仍必填 `account/code/password/confirmPassword`，runtime 只接受新旧两种密码字段对。移除 runtime 不接受的 account/code，将两种密码对交由原业务校验，保留旧密码对兼容，不改变身份/密码强度/撤销会话规则。新增 `TestAccountAndManagementBodiesReachGeneratedRuntimeUnchanged`，在 Gateway/User 两种 Scope 验证新旧改密、头像、踢人请求经过真实生成解析器后原字节到达 runtime；非 JSON 拒绝响应也不再显示解析器异常或原始响应正文。

### 四项闭环验收结论（2026-11-17）

功能候选 `c2bc8ecfb33075c1676303ee329bf9125d52b54a` 的 [GitHub CI](https://github.com/jiawei-wang-dev/relayim-go/actions/runs/43920404273) 四项全部通过：Go（全量/vet/race、22 项 Node）、Chromium、真实 MySQL、完整 Compose 集成。

集成日志包含 12 组真实浏览器 PASS：好友申请和跨节点回执、通知导航/已读与会话偏好刷新恢复、资料卡/拉黑/解封、阅读锚点、延迟 SendAck、草稿/已读恢复、Offline 持久同步、群本人 Read Cursor 的边界、建群/邀请/退出、群主移出及普通成员权限、永久拒绝不重放/取消、实际验证码注册/登录及私有 MinIO 头像预览/改密重登录。之后原有协议、冻结模块兼容、Kafka/Redis/MySQL 故障恢复、Canal 追赶和服务重启回归均完成，最终输出 `full-system e2e passed`。

本轮没有 MySQL migration，IndexedDB v5 无损增加 preferences store；没有修改红包业务或混入其他会话的未提交路由改动。以上为已验证候选 SHA 的证据，包含此记录的最终 main 提交仍单独检查其 CI，不把候选绿色冒充为最终版本绿色。


## 五项正确性修复与浏览器使用闭环

本轮范围：修复审查复现的五项问题，补齐轻量客户端可实际操作的社交、阅读、草稿与失败管理，并把真实浏览器接入既有 Compose E2E。红包继续冻结，未改红包业务、入口或资金规则；原有回归保留。MySQL 无新增 migration，浏览器 IndexedDB v3 升级到 v4，仅增加按账号/会话隔离的 drafts store。

| 故障场景 | 实现取舍 | 回归入口 |
| --- | --- | --- |
| `type=200` 被接受但 SQL TINYINT 拒绝，Store 一直重试 | 客户端只允许当前已实现的文本 type=1；事件层兼容既有内部类型但限制存储范围/TEXT 字节上限；永久数据错误必须先持久化 DLQ，死锁、断连和缺失 schema 仍重试 | `TestMessageHandlerRejectsUnsupportedClientTypeBeforePublish`、`TestStorePermanentDataFailureUsesDLQButTransientErrorsStillRetry`、真实 Kafka `TestPhase6PoisonDataDoesNotBlockFollowingStoreMessage` |
| 新消息把历史阅读者拉到底部，随后错误推进已读 | 保存可见消息锚点；只为原本靠近底部的读者跟随新消息，其他读者看到新消息按钮；弹窗/无焦点不发 ReadAck | 真实浏览器阅读锚点场景 |
| SendAck 等待 IndexedDB 时，后到的 DeliverAck 找不到正式 ID | FrameQueue 串行处理持久化与身份绑定；仍为真正提前到达的通知保留有界投影，绑定 ID 后再次应用累计状态，History 保留事实恢复职责 | `conversation-state.test.js`；真实浏览器故意延迟本地 SendAck 保存、由真实服务产生 DeliverAck |
| 明确业务拒绝被重连自动重发 | outbox 持久化 terminal/reason；永久拒绝不自动重放，暂态/结果未知保留原 clientMessageId；用户可在消息卡片或待发送面板手动重试/取消重试 | Node 失败分类；真实浏览器删除好友后拒绝发送、重连/刷新不重发及取消 |
| XAUTOCLAIM 空页被误当 EOF | 按非零游标继续；每轮最多 32 页，跨轮保留游标，让新消息也有处理机会 | `TestClaimCursorContinuesEmptyPagesAndResumesBudget`；真实 Redis `TestPhase6ClaimScansPastFreshPendingPrefix` 持续刷新前 20 项，验证末尾老 Pending 可回收 |

### 功能与接口

- 通讯录使用现有好友搜索（邮箱/手机号）、申请、同意/拒绝、发消息与删除接口；群聊使用现有建群、成员列表、邀请、退出接口。群主退出限制由既有服务规则决定，未新增解散/转让规则。所有异步面板绑定打开代次和账号，过期响应不能写进另一账号的界面。
- 联合测试额外暴露好友列表 SQL 的 `ESCAPE` 过度转义：MySQL 8 返回 1210，申请虽已通过却无法列出好友。改用单字符 `!` 转义并同时转义用户输入的 `!/%/_`，增加真实 MySQL 列表与字面通配符搜索回归，不以 Mock 通过代替数据库执行。
- 阅读提供未读分隔线、首条未读窗口、新消息提示及返回最新消息。新 `GET /api/offline/read-window` 从 authenticated user 的数据库 Read Cursor 找最早入站未读，再返回后续上下文；它不是 Offline Pull，也不推进任何 ACK。先检查会话成员权限，使用既有 `(created_time,message_id)` 索引；本人发出的长前缀不能掩盖第一条入站未读。
- 新 `GET /api/offline/sessions?afterSessionId=0&limit=100&idFormat=string` 返回 `items/nextSessionId/hasMore`；旧 `/offline/data` 数组响应不变。分页按稳定 session_id，而不是会随消息到达改变的最后消息时间。这里比较的是会话分页身份，**不是**用消息 ID 数值推进 Read Cursor。前端遍历全部页并检测不前进的游标。
- 草稿逐次写 IndexedDB，按账号与会话隔离。发送意图保存成功后才清空对应旧草稿；清草稿与入 outbox 共用事务，新输入不能被较早完成的发送覆盖。配额/事务失败时保留草稿，令牌不写 IndexedDB。取消重试不等于撤回服务端可能已接受的消息。
- 借鉴 Ember 的是滚动锚点、未读分隔与清晰状态边界，并未迁移 Cloudflare/Durable Objects、加入 AI 或重写为另一套前端框架。本轮不包含消息搜索、附件、多设备、群已读聚合或 Presence。

### 如何证明不是“两个独立测试都绿”

`scripts/browser-smoke.mjs` 保留真实 Chromium/IndexedDB + 固定业务响应的细粒度回归；`scripts/browser-backend-e2e.mjs` 则不 mock HTTP 业务响应或 WebSocket 帧，通过两套本地代理连接两个真实 Realtime 节点，使用独立的三个测试账号完成社交与聊天动作。测试会延迟本地存储以扩大竞态窗口，但回执由真实 Kafka、MySQL、Redis Stream 和服务端生成。三组账号与后续协议/故障测试账号分离，避免登录轮换令牌破坏其他断言。

Compose E2E 现在包含上述浏览器测试，CI integration job 安装固定 Playwright/Chromium 后执行它。测试 project 使用随机后缀；`RELAYIM_E2E_PORT_OFFSET=10000` 可以避开已有开发服务，端口预检失败就停止，不关停别的项目。测试数据和卷只在自己的 project 中清理。

真实联合测试补出的客户端边界：首条未读窗口若少于请求条数，已包含当时全部后续消息，不能继续锁成历史窗口；否则后来的消息被挡在窗口外。短页恢复普通“靠近底部才跟随”策略，满页保留显式返回最新入口。离线浏览器断言必须核对本次消息 ID 与持久同步游标相等，旧的非空游标不足以证明新消息已同步。并行开发栈下 Kafka 的 Java CLI 探针超过原 5 秒预算，E2E override 仅把 timeout 提高到 30 秒，保留真实探针及故障断言，未改生产健康配置。

SendAck 也不保证重连首次 Pull 时 Store 已完成：Route 可能已将接收者判断为离线，随后客户端先于 Store 拉到空页。客户端为**当前可见会话**每 5 秒复用一次既有 Pull/ACK，仍先提交本地事务，不扩为全会话后台 Inbox，不改变 Read Cursor。恢复互斥防止并发重叠；隐藏页面、无当前账号/会话或 Socket 未连接时不轮询。满 200 条的阅读窗口在接收新行前固定边界，避免为保持 DOM 上限而淘汰当前可见首行。浏览器细粒度测试让消息晚于首次空 Pull 出现，检查 Offline ACK 前本地消息/同步游标已提交、原窗口不变、新消息未自动已读，用户跳转后才产生 ReadAck。测试录帧也使用精确 64 位解析，不能让 `JSON.parse` 把断言中的 ID 自己舍入。

E2E 冷启动仍执行完整 MySQL 初始化（含时区表），只在测试 override 中设 3 分钟启动宽限、10 秒探针超时和 30 次失败预算；不修改生产配置，不省略初始化。群聊浏览器场景另检查真实消息的本人 `read_ack_result` 成功、没有群 `deliver_ack`，发送方也不接收群 `read_ack` 广播。

隔离 CI 还校正了联合测试自身的阶段与身份关联：气泡是乐观渲染，早于本地事务提交和 `socket.send`；立即取“最后一条已发帧”会取到上一条消息的 client ID，进而检查错消息。测试改为按本次内容关联实际发送的 client ID，等待真实发送、存储钩子就绪及同一消息的真实回执再释放。独立 headless context 不保证互斥焦点，历史阅读前提还应根据实际滚动距离判断，而非仅设 `scrollTop=0`；接收者未读断言和精确“已送达”断言均保留。失败诊断记录滚动写入栈与 ReadAck 入队时的视口，不记录令牌。测试同步依据明确阶段与消息身份，不依赖机器速度或不同浏览器的焦点假设。

本轮新增真实 MySQL 测试覆盖 105 个摘要、NULL 阅读位置、长本人消息前缀、复合排序、非成员拒绝和只读接口无游标副作用。本地 `go test ./...`、`go vet ./...`、`go test -race ./...`、16 项 Node 测试、7 项 Chromium/IndexedDB 场景、真实 MySQL 8.0.45 race 均已通过。共享 Docker 多栈环境的完整 Compose 多次遇到冷启动/登录超时，不能记为通过；完整联合 E2E 通过隔离的 GitHub CI 验收，交付前必须按最终提交 SHA 单独确认，不能用上一提交的绿灯代替。

全量复跑还暴露 `TestHandshakeAuthOriginAndRevocation` 的测试同步错误：客户端收到 Upgrade 响应不代表服务端已执行后续路由注册。测试增加注册尝试完成信号后再检查原有“先本地、后 Redis”断言；未改变生产顺序、未跳过测试，`-race -count=100` 重复验证通过。DDL/迁移故障测试使用专用 MySQL 实例，不能与持续运行的业务 E2E 共用实例进行破坏性 schema 演练。

### 本轮验收记录（2026-11-17）

功能与测试候选提交 `64179b12bf9a22286119f4d242c5ba8df2898418` 的 [GitHub CI](https://github.com/jiawei-wang-dev/relayim-go/actions/runs/43891974678) 四项全部通过：Go（含 vet、race、16 项 Node）、真实 MySQL、Chromium 细粒度回归、完整 Compose 集成。集成首轮在官方 Go Proxy 下载阶段遇到 HTTP/2 错误，尚未进入测试；同一 SHA 重跑完整失败 job 后通过，没有跳过断言或关闭 TLS。

集成日志包含八项真实浏览器 PASS：好友申请与跨节点回执、历史阅读锚点、延迟 SendAck 的 DeliverAck、草稿与已读刷新恢复、Offline 持久同步、群消息的本人 Read Cursor/无群 DeliverAck/无已读 Fan-out、建群邀请退群、永久拒绝不重放及取消。随后原有协议、真实 Kafka 毒消息隔离、Redis 空页 Pending 回收、冻结模块兼容、Kafka/Redis/MySQL 故障恢复、重启与监控检查全部完成，最终输出 `full-system e2e passed`。

另外从不含其他会话未提交路由改动的干净 worktree 独立运行 Go 全量、vet、race、16 项 Node 与 7 项浏览器检查，均通过。MySQL 无新增 migration；IndexedDB 自动升级 v4。以上链接对应已验证候选 SHA；文档提交同步到 main 后，其最终 CI 仍按最新 SHA 独立核对。

## 红包冻结后的 IM 优化

范围决定（2026-11-16）：红包保留为历史模块，本轮不新增功能、不修红包业务、不改变资金/领取/过期规则、不增加红包迁移。保留既有测试防止公共设施变更造成回归。冻结不等于删除或关闭现有接口；历史代码存在也不证明由项目介绍者本人实现。面试以 IM 核心链路和能解释、能复现的实际工作为主。

仓库根目录 `AGENTS.md` 同步记录该边界，供后续维护遵守；解除冻结必须由用户明确提出。

唯一公共接入例外：`cmd/relayim-redpacket/main.go` 沿用已有 signer，为现有 RPC 连接添加服务签名，否则 User RPC 加固会阻断它的原有资料查询。没有修改 `service/redpacket/` 业务实现。此前提出的“普通消息与红包请求 ID 冲突”和“红包同 ID 不同意图处理”均冻结，未在本轮修复。

| 项目 | 原问题 | 本轮方案 | 边界 |
| --- | --- | --- | --- |
| 毫秒时间一致性 | 事件时间 `.123800`，MySQL `DATETIME(3)` 落成 `.124`，旧比较截断为 `.123`，完全相同的重放被误判冲突 | `event.MessageTime` 统一 UTC + 毫秒四舍五入；新 IM 事件在预留/发布前规范化，Store 显式写同一精度；旧事件保留预留原字节重试，客户端投影采用 SQL 精度 | 重复比较只兼容历史舍入/截断结果，其他身份及内容字段必须完全一致；不重写旧数据 |
| 自己的阅读状态恢复 | 刷新后线程内存中的 Read Cursor、未读徽标丢失；Offline 已同步不代表已读 | 同一 SQL 快照返回自己的复合 Read Cursor、独立 `unreadMessageCount`；前端登录/刷新/重连恢复，ReadAck 成功后重新对账 | 旧 `Unread` 仍是同步积压；自己的消息不计阅读未读；单聊和群聊各成员独立，未打开的会话也恢复 |
| Stream 清理原子性 | XACK 成功、XDEL 前进程退出，条目已不在 Pending 中但仍留在 Stream | 同一个单 key Lua 执行 XACK + XDEL；重复调用幂等，失败保留重试能力 | 只适用于该节点单 Delivery Group；不是客户端送达，也不盲目裁剪 Pending |
| 内部 RPC 边界 | 除预留接口外，业务 RPC 仅校验参数；Compose 将 RPC 暴露到所有宿主机接口 | 全部七个业务方法经过 HMAC 拦截器；签名绑定服务、方法、确定性 protobuf 内容、时间；默认拒绝权限表；宿主机只绑定 127.0.0.1 | Health Check 允许探活；预留仍额外校验最终用户；共享密钥不等于服务间隔离或 TLS |

### 面试讲解路径

1. 先说明 ACK 分层：SendAck 是 broker 接受，Stream XACK 是 Enqueue，DeliverAck 是客户端收到，ReadAck 是用户阅读，Offline ACK 是持久同步。五者不合并。
2. 用真实 MySQL 例子解释为什么 mock 全绿不够：数据库的时间精度会改变幂等判断。统一精度放在事件产生边界，而不是仅修改比较函数掩盖问题。
3. 解释为什么不能用当前加载页计算全会话未读：本地页只有最多 200 条，服务端 Read Cursor 才是阅读事实；同步 cursor 即使更靠后也不能清零未读。Read 仍按 `(created_time,message_id)` 排序，不引入 conv_seq。
4. 对比“网络往返的两个 Redis 命令”和“单 Lua 阶段转换”：关闭清理窗口，但仍保留 At-least-once + 幂等，不宣称 Exactly Once。
5. 区分服务身份与用户身份：Worker 没有登录用户，使用服务 principal；Realtime 的消息发送者仍取认证 Connection，预留请求另有用户签名。服务认证不替代业务授权，也不加密流量。

### 新增验证入口

- `TestMessageTimeMatchesMillisecondSQLPrecision`：舍入点、跨秒和时区。
- `TestStoredLegacySubMillisecondReplayUsesKnownSQLProjections`：旧数据舍入/截断兼容；真正内容或时间冲突仍拒绝。
- `TestMessageHandlerCanonicalizesTimestampBeforePublishing`：预留/Publish 之前规范化。
- `TestPublisherPreservesLegacyReservationBytesAndProjectsSQLTime`：重试保留事件原字节，SendAck/缓存投影使用毫秒。
- `TestPositionUsesCanonicalSQLTimeForLegacyEvents`：History/Read 的复合位置使用同一精度。
- `TestMySQL8MigrationIntegration/sub-millisecond_replay`：真实 MySQL 旧插入重放、新 Store 写入与重复请求，包含 `.123499`、`.123500`、`.123800`、跨秒。
- `TestMySQL8MigrationIntegration/own_read_summaries`：Offline 积压 0 而阅读未读 2、同毫秒 ID、后生成小 ID、排除自己发出的消息、群成员独立 cursor、非成员隔离、未设置时间 NULL。
- `TestSQLSummaryHandlesUnsetReadTimeAndKeepsOfflineCountSeparate`、`TestSummaryReturnsOwnReadCursorAndSeparateSyncBacklogWithExactIDs`：NULL 扫描、HTTP 字段与 64 位字符串 ID。
- Node `restore own reading independently of sync, loaded pages and live duplicates`：旧响应不回退 cursor、有限本地页不吞掉服务端计数、账号隔离。
- `scripts/browser-smoke.mjs`：真实 Chromium/IndexedDB；已同步但未读、读取后刷新恢复、未打开群会话徽标保留；接口和 WebSocket 使用固定测试数据。
- `TestDeliveryAcknowledgementAtomicallyRemovesPendingAndEntry`：取消操作保留 Pending、成功后两者清空、重复操作成功；真实 Redis 的 `TestPhase6PendingIsRecoveredByXAUTOCLAIM` 同时断言 Pending 和 XLEN 归零。
- `TestServiceRPCSignatureRejectsTamperingAndStaleCredentials`：方法/内容篡改、过期、重复 metadata、错误权限拒绝。
- `TestUserRPCTransportRejectsAllUnsignedBusinessMethods`：真实 gRPC transport 上七个业务方法全部拒绝未签名调用；冻结模块的现有资料查询保持可用，跨角色调用被拒绝。

数据库变化：无新增 migration，复用既有 `user_session.last_read_*`、消息索引与 Offline 序号。本轮不是新的收件箱/会话序号体系，也没有加入多设备、群聊 DeliverAck 或大群已读聚合。精确未读计数为查询时计算，维持原有最多 100 会话摘要边界；Store/Route 在途事件下徽标是最终一致投影。默认历史 MySQL 舍入模型已验证；历史使用截断 SQL mode 的部署需先排空旧事件并用 History 对账。

验证记录：本轮本地 `go test ./...`、`go vet ./...`、`go test -race ./...`、`go mod verify`、真实 MySQL 8.0.45 race、11 项 Node 测试和 Chromium/IndexedDB 检查均通过。完整 Compose 连续两轮以 `full-system e2e passed` 结束，包含真实 Redis Pending/条目清理、现有 IM/ACK/Offline/History、冻结模块兼容回归、Kafka/Redis/MySQL 故障恢复、服务重启、注销旧 WebSocket 和监控校验。隔离测试容器及临时卷清理完毕，没有触碰已有开发数据库。凭据检查、脚本/JS 语法和 `git diff --check` 通过；macOS race 的 LC_DYSYMTAB 链接器警告不影响退出码，未报告数据竞争。

以上是本地验证结果；GitHub CI 应按对应提交的 [Actions 运行](https://github.com/jiawei-wang-dev/relayim-go/actions/workflows/ci.yml) 单独核对，不能用本地通过替代远端结论。除特别说明的环境用例外，普通 `go test ./...` 不会自动启动真实 MySQL/Compose；不能把这些测试的默认环境跳过误报成已执行集成测试。

## 历史改进记录

| 改进 | 故障场景 | 验收 |
| --- | --- | --- |
| History 分页 | Canal 滞后时，Redis 返回满页但漏掉中间消息 | 缓存缺条目及同毫秒跨页时，按 MySQL 复合游标返回完整页面 |
| Offline 游标 | 跨节点生成的较小 Snowflake ID 晚落库 | ACK 已提交的页面后，下一页仍可读取晚落库消息 |
| ACK 通知隔离 | receipt 已持久化，Redis 通知失败导致 Store Consumer 停在当前事件 | 后续普通消息仍能落库，History 可恢复已持久化状态 |
| 发送幂等 | Redis 去重键丢失后重试同一个 clientMessageId | 相同请求保留原 messageId，变更内容的请求被拒绝 |
| 浏览器 ID 精度 | JSON 数字经过 JavaScript Number 后低位丢失 | 精确字符串模式完成接收、ACK 和 History 翻页 |
| 回归与 CI | 单元测试各自通过，但 WebSocket、持久化、重连恢复缺少联合验证 | 自动执行基础检查和 Compose 端到端用例 |

## 讲解要点

### 1. History 分页

Canal 是异步投影。Redis 有足够多的行，只能证明缓存行数够，无法证明缓存没有缺口。MySQL 通过覆盖索引选出当前页的 ID，Redis 用 HMGET 批量返回正文，SQL 再补缺项。数据库返回的 ID 顺序就是最终顺序。同毫秒用消息 ID 打破平局。

验证入口：`TestHistoryCacheGapCannotSkipSameMillisecondMessage`。观察缓存中的 3、1 如何被补成第一页 3、2，第二页才出现 1。

### 2. Offline 游标

Snowflake 是身份标识。两个节点的生成顺序可以和落库顺序不同。MySQL 分配内部 `offline_sequence`，Store 先取得同一会话的事务锁，再插入消息并提交。单独使用 AUTO_INCREMENT 无法保证两个并发事务的提交顺序，锁保证同一会话按该序列可见。ACK 用公开的消息 ID 查内部序号，再以条件更新推进。

迁移 000008 会重置旧 Offline 游标，客户端清理升级前待发送的 Offline ACK，按 `messageId` 去重重拉。数字更小的消息 ID 可以对应更靠后的同步位置，客户端应 ACK 每页最后一条。迁移要停旧写入端和 Offline API，然后统一部署新版本。

验证入口：`TestMySQL8MigrationIntegration` 同时检查旧数据重拉，以及先 ACK 820 后仍能拉到晚落库的 810。

### 3. ACK 通知故障隔离

MySQL receipt/read cursor 成功后，Redis 在线通知只尝试有限时间，失败写日志，Store 可以继续处理后续 Kafka 事件。单聊 History 能恢复已提交的对端状态。ACK 结果帧也使用同样的尽力发送策略，通知失败时客户端可能错过它。

验证入口：`TestReceiptNotificationFailureDoesNotBlockFollowingStoreEvent` 和 `TestPhase6MissedACKsRecoveredThroughStringIDHistory`。

### 4. 发送重试的消息身份

Realtime 在 Kafka Publish 前，通过签名的内部 User RPC 在 MySQL 预留 canonical event。请求签名绑定身份、RPC 方法和请求内容。Redis 短租约减少并行 Publish，已接受缓存加速重试。Redis 丢键后，已落库消息直接返回原 ID，未落库请求仍沿用预留事件重试 Publish。同一个事件可能重复投递，消费者和客户端继续按身份去重。

已落库消息可以替代预留记录。User RPC 默认每 5 秒执行一轮清理，每批 500 条、最多 20 批，并受 2 秒时间预算约束；参数可配置，实际吞吐以数据库耗时为准。重试找到已落库消息时也在事务内删除预留。预留锁和当前读保障清理并发时能恢复原身份。未落库预留继续保留原事件，保持重试身份承诺。精确库存统计启动时执行一次，之后默认每 10 分钟扫描一次，单独受 5 秒超时约束，不在请求链路执行。

验证入口：`TestPublisherKeepsIdentityAfterRedisLossBeforeAndAfterStore` 和 `TestPhase6MultiNodeDelivery`。前者覆盖 Kafka 结果不明后 Redis 丢失，后者覆盖已落库后的重试和内容冲突。

### 5. 浏览器 ID 精度

WebSocket 协商 `relayim.string-ids.v1`，消息同步 HTTP 请求加 `?idFormat=string`。例如 `726913028331520001` 在 JSON 中作为字符串往返。旧连接和默认 HTTP 响应维持原数字格式。当前兼容模式覆盖消息收发、ACK、Offline Data/Pull/ACK 和 History，账户和社交 API 仍按各自契约返回。

验证入口：`TestStringIDsRoundTrip`、`TestGeneratedHistoryAcceptsMaxInt64BoundaryCursor`、`TestOfflineACKAcceptsAndReturnsExactStringID`，以及上面的 WebSocket 到 History E2E。

## 验证记录

GitHub Actions 配置包含 Go 测试、vet、race、MySQL 8 迁移检查和 Compose E2E。面试时把用例设计与实际跑通的结果区分开，后续可以在这里追加通过的 CI 运行链接。

2026-11-16 本地验证：`go test ./...`、`go vet ./...`、`go test -race ./...`、`go mod verify` 全部通过。真实 MySQL 8.0.45 的 race 集成测试通过，覆盖旧数据迁移、五个中断阶段的恢复、并发落库顺序、预留清理竞态和严格 SQL 模式的监控聚合。前端六项 Node 测试和 Chromium 浏览器检查通过，浏览器检查使用真实 IndexedDB，页面接口与消息帧采用固定测试数据。Compose 配置、脚本语法、代码格式和凭据模式检查通过。

最终版本的 `scripts/e2e_full.sh` 以 `full-system e2e passed` 结束：验证真实 WebSocket/Kafka/Redis/MySQL 消息与 ACK 链路、字符串 ID History 状态恢复、离线同步、认证与对象存储、社交与群聊、红包结算退款，以及 Kafka/Redis/MySQL 故障恢复、Canal 重启追赶、服务重启、Prometheus 指标和 Grafana 面板。测试使用隔离 Compose project 与临时卷，结束后清理，不修改已有开发数据库。macOS race 链接器存在 LC_DYSYMTAB 警告，但测试退出码为 0，未报告数据竞争。

## 本轮修正与面试追问

### 客户端何时可以发送 Offline ACK

浏览器把一页消息与本地同步位置写入同一个 IndexedDB 事务，在事务的 complete 事件之后才提交服务端 ACK。写入失败时不提交 ACK。ACK 响应丢失后重拉的重复页仍按账号、会话、消息 ID 幂等写入。刷新重新登录后先恢复本地消息，再继续 Pull。登录令牌保留在页面内存中。

测试覆盖本地写入失败、事务 abort、事务完成前不得确认，以及 ACK 响应丢失后的重试。

### Read Cursor 如何在前端体现

前端用同一个毫秒时间与精确 ID 比较函数处理排序、累计已读和阅读位置。ReadAck 通知增加目标的 `messageCreatedTime`，即使目标消息未加载，也能更新该位置之前自己发出的全部消息。History 加载、切换会话、滚动和恢复焦点时重新检查实际可见消息，只提交最大的可见入站位置。群消息接收只发送阅读位置确认。连接重建会重送当前可见阅读位置。

本地未读由入站消息和服务端确认的阅读位置计算，Offline 摘要计数继续表示同步进度。

### MySQL DDL 中途失败如何重跑

迁移 000008 和 000009 使用步骤记录及 information_schema 验证。DDL 成功但步骤记录未写入时，重跑确认字段和索引符合预期后补记步骤。Offline 游标重置和步骤记录使用同一事务，避免完成后再次清空。迁移已完成时继续校验原始文件 checksum。

测试包含每个 DDL 阶段的恢复、游标重置事务回滚，以及真实 MySQL 的逐阶段中断恢复。后者需要测试数据库。

### 如何观测预留成本

- `relayim_message_identity_duration_seconds` 记录预留成功和失败耗时。
- `relayim_message_identity_inventory{measure="rows|payload_bytes|oldest_seconds"}` 记录保留量及最老记录。
- `relayim_message_identity_cleanup_total{result="removed|failed"}` 记录清理量和失败。

未落库预留可能随失败请求累积。运维需要根据行数、体积和最老年龄追踪异常，清理机制只删除已有持久化消息支持的身份。

### GitHub 同步状态

此前的文件及网络限制已解除，GitHub 连接和登录已验证。本轮本地完整验收通过；提交包含自动执行 Go、MySQL、浏览器与 Compose E2E 的 GitHub Actions 配置。远端构建状态以该提交实际对应的 Actions 结果为准，本地通过不等于远端 CI 已通过。

### 本地运行依赖恢复

2026-11-16 验证时，原 MinIO 与 mc 预构建镜像已无法拉取。Compose 改为从原发布版本对应的固定官方提交构建，并将上游许可证包含在镜像中。应用 Dockerfile 将服务选择参数移到依赖层之后，复用依赖下载和编译缓存。

完整栈验证发现并修正了监控聚合 SQL 的别名歧义：按派生状态分组，兼容 MySQL `ONLY_FULL_GROUP_BY`，真实数据库测试覆盖待处理、有效租约、过期租约、终止失败及已发布状态。Canal v1.1.8 的 TSDB CHECK 约束解析失败，Compose 明确使用当前表结构而不开启 TSDB；保留数据库约束，不支持跨版本在线 DDL 回放，升级必须停止写入与 Canal 并处理完旧结构事件。详见依赖决策文档。

## 第二轮审查：会话、客户端恢复与可复现 CI

| 项目 | 原问题 | 本轮实现与验证入口 |
| --- | --- | --- |
| CI 环境 | `ubuntu-latest` 已使用 Ubuntu 26.04，Playwright 1.56.1 安装失败；E2E 初始化断言缺少定位 | 固定 Ubuntu 24.04，Kafka 业务 topic 验证排除内部 topic，失败报告行号而不输出展开后的凭据命令 |
| 已建立连接撤销 | 握手后仅检查 route，退出登录无法及时阻止旧 socket | 每帧及续租检查 access JTI/有效期，失效返回 Close 1008；`TestEstablishedSocketRejectsRevokedSessions` 覆盖注销、改密码、新登录、空闲连接及到期 |
| ACK 收敛 | 发布失败帧未处理，超时缺少重试，旧请求结果可能携带另一个消息 ID | 持久化回执队列、退避重试、ReadAck 最大位置合并；业务结果关联请求 ID，对端仍通知真实最大 cursor；`receipt-queue.test.js` 与 `TestOldReadAckResultCorrelatesRequestWithoutRegressingPeerCursor` |
| 待发送持久化 | 刷新丢失未确认消息及其重试身份 | IndexedDB 保存意图后发送，SendAck 事务内保存消息并删除待发送项，原账号重登后按同一 ID 重试；真实 composer 浏览器检查 |
| 资源治理 | 单批清理跟不上持续写入，每分钟全量统计，消息和 ACK 缺少专门限流 | 有界多批清理与低频统计；Redis 原子用户级独立消息/回执配额；`TestIdentityMaintenanceHasBoundedMultiBatchRounds`、`TestFrameLimitsAreSharedPerUserAndSeparateReceipts` |
| 长会话 | 本地 `getAll()`、页面全量重建 | 复合索引分页、每页与 DOM 最多 200 条、旧窗口及最新窗口切换；浏览器检查覆盖 450 条分成 200/200/50、无遗漏及旧版本升级 |

本轮不新增 MySQL migration；IndexedDB 从 v1 升到 v3，迁移保留既有消息。登录令牌仍不落本地数据库。未发送意图最多每账号 500 项；清除站点数据仍会丢失仅存在浏览器中的工作，不能宣称服务端已经接受这些消息。

Linux CI 还暴露了测试夹具的 UID 差异：容器写出的验证码文件为 `0600`，宿主 runner 不能读取。E2E 改为在 User API 容器内以应用用户读取测试投递，不改变文件权限或生产认证。注册输出先作为独立命令赋值再解析，避免 here-string 中的命令替换失败被 `read` 的成功退出码掩盖；验证码缺失时立即报错，不继续运行伪成功的后续测试。

健康检查故障测试也不再固定 sleep 6 秒后检查 `!= healthy`。Docker 有连续失败次数阈值，`starting` 更不能算故障检测成功。E2E 明确叠加 `docker-compose.e2e.yml`，仅将被测 Gateway/User API 的连续失败次数设为 2，保留原探针和间隔，不修改默认部署配置；分别验证停依赖前为 `healthy`、停机后真实进入 `unhealthy`，再恢复并验证去重及资金效果。

恢复阶段先确认 Redis/MySQL 自身健康，再按依赖顺序逐个启动既有应用并等待 `running/healthy`，允许 Docker 的既有重启退避完成；不能让 `compose up --wait` 对上一次故障遗留的 `unhealthy` 状态立即判失败，也不能把退出容器遗留的健康状态当成恢复。批量选择多个应用时，即使 `--no-deps` 也可能检查它们之间的健康条件，因此不能批量启动后才轮询。所有业务及资金断言继续保留。

严格断言进一步发现实际探针问题：本地网络代理会给不存在的主机返回 `198.18.*` Fake IP 并接受 TCP 连接；独立容器中 BusyBox 与 OpenBSD nc 都能复现“假连通”。因此推翻了最初“换 nc 即可”的判断，最终不依赖工具替换或不存在域名的断言。Gateway/User API 的 `/readyz` 通过复用 `common/health` 增加带 2 秒总超时的 Redis PING、MySQL Ping 和 MinIO 协议检查（Gateway 仅查其 Redis，MySQL 只由 User API 查询），保留原本的应用就绪条件及独立 liveness，不把纯 TCP 握手视为业务依赖就绪。不修改用户的网络代理设置。

完整回归还发现：`kq.WithSyncPush()` 只保证调用同步，底层 Writer 的默认 `RequiredAcks=0` 仍可能在 Kafka 停机时返回成功。保留现有 PusherManager 接口，使用项目已有 kafka-go 增加小型 Producer 适配器，明确 `RequireAll`、同步写及 Hash 会话分区。`TestProducerRequiresBrokerAcknowledgementAndStableKeyPartition`、`TestProducerCannotReportSuccessWithoutBroker` 与真实 Kafka 停机测试共同验证。上线需停旧 Producer、排空 Store/Route 后切换，不能混跑旧 LeastBytes 与新 Hash 并声称会话有序。单 broker 本地环境仍没有多副本故障容忍能力。

确认 Kafka 真正失败后，恢复测试进一步暴露过期红包 Outbox 的初始化死循环。现在迟到事件创建不可领取的过期标记并进入原退款调度，仍可完成历史消息 Publish；已有领取记录不覆盖，已清理的红包也不会重建可领取金额。`TestExpiredOutboxReplayPublishesWithoutResurrectingClaimableMoney` 覆盖首次过期初始化、已有领取记录及清理后的重复回放。故障恢复等待上限与既有最大 64 秒退避保持一致，不删除或跳过故障断言。

撤销语义是：后续入站帧重新校验；空闲连接在续租间隔加校验超时内断开，默认约 30s + 3s，不宣称瞬时踢下线，也不回滚已经在途的业务。限流使用一秒固定窗口，可在相邻窗口边界产生突发，不宣称严格滑动窗口。

回执重试与 Offline ACK 完全独立。`*_ack` 只表示回执请求 Publish 成功，`*_result` 表示业务持久化成功或明确拒绝；仅前者成功不能删除待确认工作。结果通知丢失时客户端重复请求，服务端保持 At-least-once + 幂等。

验证状态：本轮 `go test ./...`、`go vet ./...`、`go test -race ./...`、真实 MySQL race 集成、10 项 Node 测试及 Chromium/IndexedDB 检查已通过。完整 Compose 已输出 `full-system e2e passed`，覆盖 Kafka 实确认故障恢复、过期红包回放与注销旧 WebSocket。另补充测试确保旧版 `:accepted` 缓存不能绕过新的 broker 确认，当前缓存使用 `:accepted:v2`，不清空用户 Redis 命名空间。GitHub CI 的实际结果以本提交对应的 [Actions](https://github.com/jiawei-wang-dev/relayim-go/actions) 为准。上一提交 `44b75be` 的 CI 并非全绿，浏览器安装与集成初始化失败是本轮明确处理的问题。
</details>

# 2026-11-16 WatchOps 路由重复投递复现与修复

原镜像在同一故障条件下重复复现：暂停 message-worker 35 秒，发送 12 条，入库 12 条，故障期间送达 0，恢复后唯一送达 12，原始重复 1，严格无重复验收失败。

额外追踪证明 messageId 2122266497014308864 在 Kafka 只有一条记录，Redis Stream 执行两次 XADD，客户端收到两帧相同 eventId。Kafka broker 日志记录 09:52:44 心跳过期移除消费者、09:52:58 重新加入并完成 generation 7 分配。第一次 XADD 在 09:52:52，第二次在 09:52:58。定位为暂停触发 rebalance 后重放，路由入队缺少幂等。Realtime 两次确认的是两条独立 Stream 记录。

修复在 RedisDeliveryStream.Add 中使用 Lua，原子执行入队和七天有效期的入队凭据。凭据按 node、user、connection、message 和事件字节区分，保留到 Realtime XACK/XDEL 后，因此 Kafka 重放不会重新创建已处理的 Stream 记录。不同连接、不同回执事件保持独立。该边界仍为 at-least-once 加有限期幂等，Redis 数据丢失、凭据过期或淘汰后可重放。单实例 Redis 的多 key Lua 实现未扩展 Redis Cluster 跨 slot 支持。Realtime 不访问 MySQL，ACK 语义保持原有职责。

回归入口为 service/message/router_dedupe_test.go，覆盖已删除条目重放、20 个并发重放、TTL 不续期、合法连接/事件差异、XADD 失败可重试。router_dedupe_integration_test.go 通过 RELAYIM_DEDUPE_TEST_REDIS_ADDR 和 RELAYIM_DEDUPE_TEST_REDIS_PASSWORD 显式启用真实 Redis 测试。WatchOps 的 scripts/relayim-recovery.mjs 保留原有 12 条批次、35 秒暂停、零遗漏和零重复断言，增加去敏的入队命令与接收帧标识记录。

修复后的真实故障实验通过：12 条接受、12 条入库、故障期间 0 条送达、恢复后 12 条唯一消息送达、遗漏 0、重复 0。恢复观测 8.89 秒，包含 3 秒额外重复观测。Kafka 再次出现心跳过期和重新入组，每条消息只有一次 Stream XADD。局部单元/race、真实 Redis 和 go vet ./service/message 通过。全量测试在 tests/contracts 遇到现有其他路由改动的数量契约失败（45/44 对 43、offline 10 对 9），未改 expected。GitHub CI 未执行。WatchOps data/experiments/relayim-latest.json 保留本轮结果，relayim-before-fix-traced.json 保留修复前证据。

## 2026-11-19 v1.0.0 封版预览的去重补丁验证

WatchOps 在持久目录从 v1.0.0 标签重建时，未包含工作区上述未提交路由修复，因此同条件再现12条唯一送达但重复1帧。新增追踪复现报告为 WatchOps 的 data/observation-runs/1795078990304.json：重复消息2123341136595525632收到2帧，入队命令次数为其他消息的两倍。此轮入队计数包含消息及回执，单凭次数不能证明具体Kafka offset；结合此前同事件双XADD证据、v1.0.0的直接XADD实现及ACK后重放专项测试，定位为原路由入队缺少幂等，而非简单UI渲染重复。

本轮没有重写现有未提交router.go补丁；将其最小差异应用到持久预览的标签源码快照，仅重编译并替换message-worker。其余服务仍为v1.0.0。新增测试验证不同接收者不能互相去重、七天凭据到期后允许重新入队，明确有限期边界。真实Redis集成测试使用独立命名空间并清理测试键，已通过；日志不输出Redis密码。本轮RelayIM与WatchOps均执行go test ./...、go test -race ./...、go vet ./...，全部通过；macOS链接器有LC_DYSYMTAB警告但未导致失败。GitHub CI未执行。

同一脚本 node scripts/relayim-observation-smoke.mjs 12 --fault 修复后报告为 WatchOps data/observation-runs/1795079133178.json：暂停期间送达0、确认12、入库12、唯一送达12、遗漏0、重复0，恢复等待5825ms。故障诊断和恢复后route_lag=0、worker_up=1断言均通过。消息数、暂停等待、去重和遗漏断言未改变。未调用LLM，失败报告保留；该实验记录生成时尚未提交或推送。全量测试状态以本轮实际执行日志为准，不冒充GitHub CI。

## 通讯录、待发消息和通知中心改为独立页面

这三个页面有各自的 URL 片段和浏览器历史，不再盖住聊天。切过去时保留当前会话和草稿，但聊天不可见期间不推进阅读位置；通知的已读仍只影响通知。异步加载结束前如果切页或退出账号，旧结果不会再填进页面。免登录只展示样例，不调用真实账号接口。

验证：本机 23 项前端单测通过；`scripts/browser-management.mjs` 使用真实 Chrome 和 IndexedDB、模拟后端，覆盖桌面前进后退、手机返回消息、真实账号界面的草稿保留与通知已读隔离。真实后端联合 E2E 的页面定位已同步，未执行该套测试，未跑 GitHub CI。

## 2026-11-19 提交前功能与安全复核

保留之前未提交的前端页面、文档和路由补丁，一并检查，没有回滚或重新调整故障验收条件。真实 Redis 集成测试补充构造、查询、删除及独立测试键清理的错误检查，避免错误返回被零值掩盖；在现有预览 Redis 的全新测试命名空间运行通过，不读取或删除业务键。路由生产算法未因本次提交检查而重写。

当前源码执行 `go test -count=1 ./...`、`go test -race -count=1 ./...`、`go vet ./...` 及23项前端单测，全部通过。两套 Chrome 浏览器回归 `browser-management.mjs`、`browser-smoke.mjs` 通过，使用实际浏览器与 IndexedDB、固定后端响应。真实后端联合 Compose E2E 未重跑，不把浏览器模拟响应称作真实后端通过；此前真实故障报告仍在 WatchOps 中独立保留。本次没有调用付费模型或重新注入故障。GitHub CI 状态须以推送后的远端结果为准。

## 2026-12-14 · 双端交互演示

只有一个浏览器时，原来的演示按钮会固定向陈知夏的会话注入预设消息，难以在当前会话观察断线前后发生了什么。现在打开 `/#demo`，发送一句话，点「双端演示」打开对端。让主端离线，从对端回复两句，再重连。每条暂存回复都关联原会话，补收和模拟已读分别操作。真实登录仍走原有的 WebSocket 和同步逻辑。

面试时明确两个视图共享页面内存。这能展示收发顺序和界面反馈，不能证明 Kafka 持久化、跨节点投递、真实重连或 ACK 的正确性。蓝白版使用本地插画。刷新清空示例数据。

本机验证通过 `node --test frontend/*.test.js`（23 项）、`node scripts/browser-demo.mjs`（1440、1024、390、320 像素宽）、`node scripts/browser-smoke.mjs` 和 `node scripts/browser-management.mjs`。浏览器使用本机 Chrome，后两套测试使用固定响应和浏览器存储。本轮 Docker 未运行，未跑 Compose 端到端或 GitHub CI。


## 2026-12-14 · 聊天客户端与消息详情

原来几个小勾难以区分服务器接收、设备收到和用户阅读。现在点文字回执可以查看消息当前状态，展示已知的消息时间，不推算各阶段耗时。演示群聊明确标出模拟阅读的那位成员。真实群聊不新增个人送达或阅读回执。

真实账号仅在原有离线保存和确认完成后，对本次拉取中新出现的入站消息添加内存标记。历史加载、重复同步和正常在线消息不据此推进已读。同步时刻不用于推断真实离线时间。真实协议与服务端代码维持原状。

本地演示使用摄影素材和浏览器临时附件。两个窗口共享页面内存，不能作为真实文件传输或网络恢复证据。前端 23 项单测、固定响应的 browser-smoke 和 browser-management、browser-demo 四种视口均在本机 Chrome 通过。另检查 1440、1280、820、390、320 宽度下的登录、会话、相册、文件、联系人、通知、资料、偏好及横向溢出。没有运行真实后端全链路、实体手机或 CI。

## 2026-12-14 · 窄屏阅读、引用与模拟回执

小屏上重复的头像、姓名、时间会把相册和行程挤出首屏。现在相邻三分钟内的同人发言可以视觉归组，跨日、换人或遇到未读线时分开。每条消息依然保有独立 DOM 节点，阅读判定继续按可见的真实消息编号和原有复合顺序执行。输入框变高时保留底部最新消息，翻阅历史时维持阅读位置。桌面可点按或右键操作，手机可右滑引用。

演示消息使用页面临时标识，点击引用回到原文。演示中的文件名搜索、临时附件、输入提示和表情回应不写入账号存储，也不引入协议字段。账号模式引用仍使用服务端消息编号，查历史时保留独立的上下文视图。演示搜索只覆盖当前会话最近 200 条显示消息。

模拟断线时，对端可能已收到了刚才发出的内容。主端会保留「已发送」，直到重连后才应用延迟的送达回执。「模拟已读」独立执行。模拟补收的消息按原会话恢复，不能用它证明真实网络、消息队列或服务端的投递效果。真实会话的 SendAck、Stream XACK、DeliverAck、ReadAck 和 Offline ACK 职责不变。

回归发现平板抽屉遮住主端、桌面空提示占用网格行、小屏悬浮按钮撑宽会话。已改为平板双栏、浮层独立定位和按实际会话宽度安排操作。新增断言检查按钮中心能否命中、两端是否遮挡、长文件名与大字号、触摸引用、旧消息定位、模拟延迟回执和账号模式的演示控件隔离。内嵌浏览器从桌面宽度切换成侧栏时，直接打开的演示会话曾退回列表。现在进入演示链接时显式选择会话，连续跨过断点也会保留当前聊天和草稿。

本机通过 `node --test frontend/*.test.js` 的 23 项测试、`node scripts/browser-demo.mjs` 的 6 组场景，以及固定响应与真实 IndexedDB 的 `browser-smoke.mjs` 和 `browser-management.mjs`。运行 `node scripts/browser-layout.mjs` 及 `RELAYIM_LAYOUT_ENGINE=webkit node scripts/browser-layout.mjs`，Chrome 和 WebKit 各检查 22 个视口。`go test -mod=readonly -count=1 -p 3 ./...` 通过，37 个包报告 ok。Realtime、Offline、Message 另以 `-race` 通过，macOS 链接器产生 LC_DYSYMTAB 警告。本轮 Docker 未运行，未验证真实账号联调、实体手机、Compose 联合 E2E 或 GitHub CI。

## 2026-12-14　聊天功能封版与真实双节点验收

本节记录当前版本。之前各轮中的路由总数、仅演示附件与尚未运行真实依赖等结论保留为当时的历史记录。当前接口共 49 条。使用方法和版本边界见 [聊天功能](CHAT_TOOLS.md)，汇总见 [冻结记录](RELEASE_FREEZE.md)。

### 容易出错的场景与选择

- 上传完成后消息还没有发布，发送者关闭页面或用相同编号重试。文件先按发送人及客户端编号预留，私有 MinIO 写成功后标记就绪。Store 在保存消息的事务内绑定附件。只上传未发布、跨会话、非成员及撤回后的下载都被拦截。重试只能复用相同元数据与摘要。浏览器先持久化待传字节，用 ArrayBuffer 兼容 WebKit。为验证摘要，服务端先有界读完整文件，限制同时传输的数量，代价是占用内存且失败后重传完整文件。没有后台清理废弃对象。
- 首次 SendAck 丢失，作者已经编辑或撤回，随后旧 WS 帧、Redis 缓存、历史页和离线页相继返回。保留原发送身份和原始消息，叠加单行当前版本。变更在同会话内按事务提交顺序编号。页面与 IndexedDB 都拒绝低版本覆盖。历史页可能早于变更游标看到新内容，此时同版本补丁不能关掉已打开的菜单。更高版本会关闭过期操作。撤回属于访问和展示控制，已经下载的副本及原始事件仍可存在。
- 时间线上回复当前消息与围绕原文连续讨论有不同需求。引用沿用同会话原文编号。单层评论也通过可靠投递主链路，按根消息分页。个人收藏、提醒与上下文都检查有效成员资格。个人收藏显式提交目标状态，撤回使关联收藏失效。编辑重建提醒。群主与管理员更改公告需匹配旧版本。空字符串能清除公告，丢字段不能清除。
- 看旧收藏、搜索定位、手机资料页盖住对话时，不能把新消息算已读。定位单独读取前后文。可见阅读仍按 `(created_time,message_id)`，本地离线事务成功才发 Offline ACK。SendAck、Stream XACK、DeliverAck、ReadAck 与 Offline ACK 依然独立。Realtime 的校验依赖签名用户 RPC，无直接 MySQL 访问。Store 和 Route 仍是独立消费者，允许短时间先收到消息再获得文件下载权限。
- 无更新时只查询会话头。对可见消息检查评论数时，MySQL 原计划对每个父消息重扫会话。固定使用回复索引并跳过不能嵌套的评论行后，206 条消息夹具下每次 200 项查询的本机 p95 从 54.49 ms 降至 5.05 ms，最后另一次复测为 5.14 ms。单机每种请求各 40 次，仅作回归样本。已知长度的 10 MiB 附件读取微基准累计分配约 52.26 MB 降至 10.49 MB。该数不代表进程峰值或网络带宽。
- 000011 的 DDL 可能已经提交，迁移步骤记录尚未落盘。重跑核对外键、列和索引，回填与其检查点一同提交。MySQL 升级前暂停写入并备份。实测已有 7 条发布关系在升级和再执行后均保留。降级须整体恢复或向前修复，禁止删除撤回事实或改写已应用脚本。

### 回归入口与本次结果

- 本机 `go test -count=1 -mod=readonly ./...`、`go vet -mod=readonly ./...`、`go test -race -count=1 -mod=readonly ./...`、`go mod verify` 和 `node --test frontend/*.test.js` 通过。Go 40 个有测试的包，前端 28 项。生成器 `./scripts/generate.sh api` 重跑前后 105 个文件哈希一致。分块请求在生成的 JSON 解析器之前限读。并发检查发现真实 HTTP 契约测试关闭后尚有运行协程等待 go-zero 全局监听器，补上退出等待，`go test -race -shuffle=on -count=8 ./tests/contracts` 与全仓复测通过。macOS 链接器仍报告 LC_DYSYMTAB 警告。
- 浏览器本机运行 `scripts/browser-smoke.mjs` 9 组、`browser-management.mjs` 5 组、`browser-demo.mjs` 6 组。前两者使用固定接口与模拟连接，第三个使用演示数据。`browser-layout.mjs` 每个引擎检查 22 种视口，`browser-chat-demo.mjs` 每个引擎 6 组，在 Chrome 与 Playwright WebKit 均通过。
- 在本机独立原生进程运行 MySQL、Redis、Kafka、etcd、MinIO、Canal 及双 Realtime。`TestChatToolsRealServices`、`go test -run Phase6 -count=1 ./tests/messaging` 的 5 项、`TestPhase9LogoutRejectsEstablishedSocket` 和 `go test -run TestMySQL -count=1 ./tests/schema` 通过，包含 000011 在第 0 至 6 条语句后的恢复与重复执行。真实依赖测试需要隔离的环境变量与测试账号，普通 go test 的跳过结果不作替代。
- `scripts/browser-backend-e2e.mjs` 13 组通过。`scripts/browser-chat.mjs` Chrome 和 WebKit 各 6 组通过，包含故意中断、同键重试、取消、关页恢复、接收端离线后核对字节、收藏定位、引用评论、权限、搜索与撤回、版本竞争。另测 206 条消息、每种 65 条评论/收藏/提醒/变更各翻两页、旧位置恢复、10 MiB 边界和 4 个客户端共 240 次查询。实际预览使用已互加好友并同群的两个独立测试账号。
- `scripts/e2e_full.sh` 已接入独立的聊天夹具。Docker 守护进程不可用，未运行完整 Compose 故障演练、远端 CI 或实体手机测试。此处不推断生产容量与上线条件。

### 待发附件恢复成本

晚一步修复的场景是积压多个大文件时，登录会为列出队列反复读取所有附件内容。IndexedDB v6 将字节和元数据分开。升级、写入新意图、上传成功切换为正式元数据和取消均使用事务。重试按账号与重试键只取一个文件，取消后过期任务不能复活。同一登录恢复过程复用已取的队列。

`scripts/browser-chat-demo.mjs` 增加独立升级用例，检查原重试键、引用编号、明确拒绝状态、账号隔离及成功和取消后的字节清理。Chrome 与 WebKit 又分别用 12 个 2 MiB 文件验证，列表内联数据从 24 MiB 降为零，逐个读取文件后字节相同。实际浏览器存储开销与可用配额由环境决定。

## 2026-12-27　隔离副本的客户端交互复查

### 复现场景和取舍

- 离线拉取成功和用户读到消息是两件事。浏览器本地存储提交后，只对来源与会话对端匹配的私聊入站消息排队 DeliverAck。历史页和推送可能同时到达，重复传输靠原有消息编号与回执队列处理。Offline ACK 保持原有独立游标，ReadAck 仍要求有效窗口、前台焦点和消息可见。文件消息送达无法证明附件已下载。
- 同一个人同秒发送两个同名且同大小的附件。页面按当前加载记录的发送顺序编号，避免用文件名去重。共享列表按新到旧排列，引用相同消息的文件保留一致编号。向前加载或撤回会改变本地序号，下载仍由服务端会话和附件身份确定。
- 读旧消息时收到一批新消息，直接滚到最下方会错过第一条。客户端独立维护新消息锚点，按时间和消息编号确定顺序，点击提示先定位批次开头。用户可另行回到最新。搜索定位保留会话、首个可见消息和偏移，返回搜索时重查，避免继续展示已撤回的旧结果。
- 模拟送达时整页刷新曾让正在操作的引用附件失焦。在线送达、已读与演示回执现在局部更新按钮，保留引用节点和键盘焦点。手机上的预览和会话信息支持分层返回，历史状态仅保存深度，不写入联系人和消息内容。

### 本地验证范围

在隔离副本中执行 `node --test frontend/*.test.js` 得到 30 项通过。独立 Chrome 执行 `node scripts/browser-chat-demo.mjs` 完成存储升级和 6 种尺寸的聊天操作。旁侧验收脚本 `twin.mjs` 使用两个浏览器上下文和固定 HTTP/WebSocket 服务响应，验证离线补收、相同帧重放、两份同名文件的字节及送达和已读先后。`unread.mjs` 在三种宽度检查批次定位与草稿。`navigation.mjs` 检查移动端连续返回。这些记录只覆盖本机客户端，未运行真实服务集群、真机输入法或远程 CI。

### 重新进入和跨消息定位

切回留在内存里的会话也要重建未读分界。第一条可见消息取决于阅读游标和可见区域，不能用离线已同步的位置推断。普通消息若只露出一条边就不发送阅读回执。超长气泡允许可见部分占据阅读区四分之三，防止永远无法确认。点击跳转时先重算底部操作区高度，避免截掉最后一条。搜索上下文返回可能缺少送达和已读信息，客户端只沿用已经确认的发送状态和对端阅读游标。引用返回在内存中最多保留 12 个跳转位置，系统历史只保留界面深度。

本地运行前端单测 32 项和 browser-smoke.mjs 的 9 组断言通过。外层验收脚本 reopen.mjs 在 390 和 320 像素宽模拟客户端分别投递 24 和 48 条，threads-live.mjs 验证多层历史上下文与滞后响应。独立客户端、模拟接口，无真实后端依赖。

### 未读降级、重连和评论

- 若未读窗口请求失败，缓存末尾无法证明第一条未读在哪里。暂停推进阅读游标，保留送达与离线同步，给出重试入口。按已有 read-window 接口多取一条判断是否还有下一页，只展示当前 40 条及前文。在页尾且服务端确认本页最后一条入站阅读位置后才能继续读。不另造分页游标。
- 重连的历史刷新和 WebSocket 可能重叠，背景刷新以请求返回时的阅读状态决定是否跟随最新。读旧消息时保留锚点，首屏恢复、批次补收和主动回到最新各有独立入口。失焦、不可见、资料页或模态框遮挡期间不推进阅读。恢复后，处于最新位置时优先呈现批次起点。之前正在阅读历史则停留原处。
- 1080 像素及以上，评论与原消息并排，其他尺寸保留对话框。两边草稿独立。评论列表按消息标识复用已渲染内容，保持键盘焦点。提交评论只让讨论区跟随最新。隐藏会话本机保留内容，成功后收起对应对话，持久化失败则回滚开关。首次登录时，空列表和通讯录请求失败有不同操作。

隔离目录的 pages.mjs 验证 40、87、246 条和发送人交替的分页。interruption.mjs 验证先到历史与后到离线同步。covered.mjs、covered-batch.mjs 验证图片查看、搜索、失焦、屏外阅读及 24 条批次恢复，隐藏状态另以测试事件模拟。hidden.mjs、empty.mjs、dock.mjs、dock-stay.mjs、account-dock.mjs 验证偏好回滚、首次登录、响应式评论和回执。本机 Chrome 脚本 browser-chat-demo.mjs 7 组与 browser-management.mjs 5 组已通过，使用本地素材和模拟账号。未在此轮启动真实集群、真机或远端工作流。

### 途中抵达新消息时继续阅读

带评论侧栏的历史返回按打开顺序恢复，浏览器历史只存界面层级，焦点在同一条消息的评论入口恢复。账号模式连续阅读时，新消息计数合并到“到最新”这个次要操作中，保留“继续阅读”给下一批历史。翻页仍依据服务端已确认的阅读位置。预览启动脚本仅在隔离目录启用本机演示并禁用代理转发，保持默认服务配置和各类回执独立。

独立 Chrome 的 dock-nav.mjs、walkthrough.mjs 及 during-pages.mjs 通过。后者覆盖 87 条未读途中插入 1 条、页尾插入 24 条、246 条途中插入 2 条，持续验证每页第一条、已读进度和草稿。前两项为本地演示，最后一项为模拟 HTTP 和 WebSocket。第 28 版回归执行 32 项前端单测和 browser-smoke、browser-layout、browser-demo、browser-chat-demo、browser-management 共 49 组浏览器检查。无真实服务或远端测试。

### 会话重排的键盘焦点

会话列表因来信重绘时记住会话及所在控件。用户正在用键盘操作且原来能看到目标时，才将同一行带回视野。手动滚动到其他位置时保留滚动进度。选项名称和管理标题包含会话名称，按 Esc 返回时仅在浏览器无法恢复原控件且没有新的操作目标时介入。

独立 Chrome 的 menu-focus.mjs 使用 30 个模拟联系人，桌面与窄屏通过方向键选择、Tab 移到菜单、收信重排、Enter、管理中再收信、Esc、置顶、隐藏撤销、手动滚动和快捷键回归。仅验证前端与模拟 HTTP 和 WebSocket。

### 保存会话设置时保留键盘操作

设置与资料共用开关行。原生控件在保存时被禁用会让键盘焦点丢失，现在临时标明不可用并拦截重复激活。失败时恢复原值，保留焦点和就地重试，隐藏后撤销会把焦点带回同一个会话。会话名放在选项的辅助说明、悬停提示与对话框标题里，避免与会话行本身的操作名重合。

prefs-nav.mjs 使用人工延迟和存储写入失败，在 320、390 深色、1280 宽检查快速按两次空格、置顶、失败重试、隐藏撤销和资料设置。menu-focus.mjs 复查重新排序与快捷搜索。原有 browser-management.mjs 5 组与 browser-smoke.mjs 9 组通过，均为独立 Chrome 本机验证，没有接入真实账号服务。

### 旧页页底和最新消息

本地记录按 200 行分窗，旧页的最后一条也可能贴着阅读区底边。新消息到达时先判断所处窗口是否真含对话末尾，再固定当前渲染区并合并消息，防止关闭搜索或从后台返回时误跳最新。只有原本跟随会话末尾时才在恢复可见后自动定位首条新消息。离线游标、私聊送达与阅读回执保持独立。

history-cover.mjs 在独立 Chrome 写入 260 和 420 条合成记录，分别测试搜索、手机资料层、切换标签页、离线批次与最新窗口。通过断言对比可见记录、偏移与草稿，再检查回执顺序。该脚本只调用本地模拟接口。

### 续读确认与失败反馈

已到页尾但只收到 read_ack_ack 时，继续阅读位置显示「确认进度」。read_ack_result 成功或新会话摘要提供已确认位置后才可翻页。持久化回执的本机写入失败提供手动重试，服务端永久拒绝不因重复滚动重新提交同一位置。回执队列把失败对应的会话、消息和创建时间交给界面，旧失败不能覆盖更晚的位置。

前端单测 33 项通过。pending-page.mjs 通过模拟发布成功但结果延迟、本地写入失败重试、服务永久拒绝后滚动三类场景。during-pages.mjs 复测 24 条新消息插入仍可顺序读到 111 条。这些浏览器记录使用模拟响应，Go 对照另记。

### 原 Go 协议对照与同名附件

使用离线隔离编译区核对浏览器发出的原始文本帧。实时发送和回执的处理器、KafkaMessagePublisher 与 KafkaReceiptPublisher 的发布判断、消息 StoreHandler 与 RouteHandler、回执业务处理、离线 HTTP 及服务层执行原项目代码。测试处于单机内存环境。认证关系、存储、上传下载服务、评论索引、网络传输和中间件为本地替身。无法据此判断真实 Kafka 持久性、Redis 锁、Stream XACK、数据库事务或跨节点表现。完整服务包所需的部分外部 Go 模块在本地缺失，本次没有补装。

- 原 common/event、messagecursor、wireid、chatmsg 包共 16 项顶层测试通过。原服务选取的 41 项测试在隔离编译中通过。35 至 38 轮验证记录内列出源文件、行号与校验值。
- 隔离目录的 protocol-check/intent.mjs 验证发布失败、接受缓存丢失、重复消费、冲突拒绝和群聊目标去重。browser.mjs 和 parity.mjs 核对 18 位消息号、同毫秒排序、自己发言间隔、分页和断线补收。读取请求发布后仍需等待业务通知或权威摘要。旧请求的结果按原消息返回，对端游标不回退。
- 两个浏览器实测收到相同文件名与字节数的附件。仅显示文件名时，引用、评论和收藏无法区分目标。现在按会话中已载入的同名文件排序，给重复项加上「第几份」。序号只供当前视图辨认，加载更早的文件可能改变序号。持久化、下载名及引用仍使用原始内容与消息标识。单个文件没有额外序号。
- 34 项前端单测通过。protocol-check/pair.mjs 与 references.mjs 在 320、390、1280 像素验证收件、遮挡、重放、双份下载、评论和引用。file-reference-demo.mjs 在相同宽度验证本地演示与收藏返回。原浏览器评论演示在 6 种窗口及本地队列迁移测试中通过。这些是本机验证，未运行 GitHub CI。

账号刚登录时，收藏中的旧附件可能尚未加载到聊天。先按会话合并已加载的收藏页、历史和当前上下文，然后才筛选。这样两页中的同名附件有独立标识，另一个会话的同名文件不会改变本会话的顺序。cold-library.mjs 用本地 HTTP 夹具在 320、390、1280 像素核对筛选、跨页、定位和不推进已读，前端 34 项单测通过。收藏查询自身仍依赖原 API 的分页范围。

### 收藏翻页与键盘重试

翻页失败时保留现有结果、筛选词和服务端 before 字符串，原按钮提供重试。只在用户主动请求时取下一页。尚有未读取的收藏时，空筛选仅描述已加载的范围。期间保留焦点，防止重复回车。新结果回来时，焦点仍在按钮上才移动到首个新匹配项。移除收藏后聚焦普通定位链接，避免连续移除。

隔离 Chrome 的 library-network.mjs 用 53 条合成收藏模拟首屏和下一页 503，核对重试参数和焦点。library-race.mjs 检查重复回车、输入期间返回、切换提醒及关闭再打开。均使用本地 HTTP 替身。已验证 320、390、1280 像素的失败或恢复流程。

### 从收藏和提醒返回

先请求目标上下文，成功后才离开列表。失败时可从原条目重试。改变筛选词或切换列表后，迟到的定位响应不能再切换会话。定位栏可返回收藏或提醒，按已访问过的页数重新取得当前内容，恢复关键词和目标焦点。保留原先的层级引用返回，草稿和回执策略不变。测试采用本地合成数据，未使用真实账户。

第 42 版隔离目录的 library-return.mjs 验证两页结果、失败、迟到、内容更新及草稿保留。file-reference-demo.mjs 覆盖桌面和手机的同名附件与返回。原版五组浏览器脚本 49 项和 34 项前端单测通过。独立包内快速体验列出原 Go 代码来源和复测命令。

### 菜单打开时仍能确认是哪条消息

596 × 382 的横屏窗口里，原操作框几乎遮住全部聊天，自己的消息还有三项操作在屏幕外。现在桌面菜单贴近气泡，移动端显示原消息预览，横屏并排，空间不足时操作排成两列。图片来自气泡中已经加载的缩略图，长文字只展示开头。复制仍取消息原文，剪贴板被拒绝时展开可选择的完整文字。账号菜单不提供本地演示表情。

菜单仍使用原生模态对话框。聊天重绘时按同一会话和消息定位，原消息不再可用时关闭。新消息可确认送达，关闭遮挡并满足阅读条件后才推进已读。未改动消息帧、确认语义或后端。

隔离目录里的 popup-compare.mjs 在 25 种窗口检查 50 个菜单，popup-flows.mjs 覆盖点按、长按、滑动、转屏、键盘、评论及手动复制，popup-account.mjs 用本地模拟账号验证来信期间的原文定位、草稿和回执。34 项前端单测通过。这里的验证使用本机 Chrome，不含实体手机、线上服务或 GitHub CI。

### 第 44 版消息菜单、共享资料和输入

手机横屏长按照片时，大弹层遮住原图。沿用第 43 版原生对话框、按消息重定位、命中检测和阅读遮挡逻辑，复用 Arc 的回应选择器。横屏并排预览和选项，竖屏常用动作合并到一排。长草稿把正文移到工具栏上方，按可视高度容纳完整的 24 像素行。测量镜像只控制高度，输入法、粘贴、草稿和发送继续由原客户端管理。

共享附件可按发送人、名称或消息筛选，再定位并返回。用原消息标识及当前会话恢复，显示份次而不向用户展示内部标识。面板先筛选已加载的有效消息，账号端可继续查询历史。会话切换或消息撤回后重新生成结果。演示照片封面仅用于大洋路示例群。对话搜索保留原生搜索框语义，并支持方向键和 Enter。没有改变消息信封或回执处理。

第 44 版隔离目录的 验收/detail-input.mjs、验收/same-file.mjs、twin.mjs 和 popup-flows.mjs 核对输入、返回、同名同大小文件、离线重放以及菜单操作。34 项前端单测、原项目 5 组浏览器回归的 49 个通过项均已通过，含 22 种窗口。使用本机 Chrome 和本地接口替身，未连真实账号或远程依赖。详细结果见隔离目录的验证记录。

### 第 45 版 · 连续查找、草稿与已读

在手机里查两份同名的行程时，用户需要在原对话里看前后文，同时保住输入框里的回复。搜索关闭时记录当前账号与会话、已加载结果的键、查询条件和原阅读锚点。切换匹配项替换当前位置，不增加引用返回的深度。切换到另一会话就清除游标。支持上下文接口的账号每次重新拉取并核对有效消息，普通历史接口继续使用原有分页。未加载的结果仍需回搜索页继续查找。编辑关键词时清空上一轮候选，防止点中旧结果。

表情选择器按原生对话框接入。常规表情替换选区并走原草稿输入事件，输入法确认不触发选择。原来的六个一键发送表情保留在快捷发送。面板打开时会话不可读，客户端可接收和确认送达，回到聊天并真实可见后再推进已读。浏览器的返回键先关闭面板。未改变 SendAck、Stream XACK、DeliverAck、ReadAck 或 Offline ACK 的处理。

本机隔离副本以 34 条前端单测和 Chrome 回归验证。验收/v45.mjs 覆盖中文与英文查询、组合输入、草稿、返回和匹配导航。twin.mjs 在两个独立浏览器上下文中验证同名同大小附件的上传下载字节、重放去重、搜索返回，以及表情面板遮挡时的回执顺序。浏览器执行实际前端代码，账号 HTTP 和 WebSocket 为测试替身。未连接用户数据、真实 Go 依赖或远端服务，未执行 GitHub CI。验收入口及日志位于本地第 45 版目录。

### 可从公开仓库重建的客户端

此前仓库只附带视图产物，无法修改界面后重新编译。现在由 frontend/client 提供源码、锁文件和许可说明。会话列表直接读取 visibleThreads 和本地偏好，选择与草稿继续由原客户端维护。修改视图后需要同步生成 JS、CSS 与第三方声明，浏览器 CI 会删除旧产物后重建并检查差异。

本机从 Git 暂存树导出干净目录，以空 npm 缓存按 README 编译，三份产物逐字节一致。34 项前端单测、scripts/browser-smoke.mjs、browser-management.mjs、browser-chat-demo.mjs 和 browser-layout.mjs 通过，覆盖 22 种布局。新增会话分组、按键选择和中文表情插入检查单独运行通过。本次浏览器验证使用 Chrome、本地演示与接口替身，未连接真实后端。
