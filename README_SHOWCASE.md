# RelayIM-Go

**支持跨节点收发与离线补收的即时通信系统**

林一发出行程文件时，陈知夏恰好断了网。陈知夏重新登录，文件就回到原来的对话里。等她读到这条消息，林一才会看到「已读」。

RelayIM-Go 基于 Go 和 go-zero 构建，Web 客户端适配桌面和手机。双方可以连到不同的 WebSocket 节点。Kafka 将同一条消息交给两个消费组，分别负责存储和在线投递。

`Go` · `go-zero` · `WebSocket` · `Kafka` · `Redis Streams` · `MySQL` · `MinIO`

[运行截图](#运行截图) · [系统架构](#系统架构) · [聊天体验](#聊天体验) · [快速开始](#快速开始) · [可靠投递](#可靠投递) · [验证结果](#验证结果) · [可观测性](#可观测性) · [项目文档](#项目文档)

## 运行截图

### 桌面端

![RelayIM 桌面群聊，左侧是会话列表，中间是照片、讨论和行程，右侧是群成员与共享文件](docs/assets/showcase/desktop/inbox.png)

*本地演示 · 「大洋路周末计划」群里，大家在照片下讨论拍摄地点，约好集合时间，再把行程文件发到群里。*

### 从最早版本到现在

![四版手机聊天界面对比，从文字对话、蓝白版图文消息到海岸照片群聊，再到支持收藏、评论和群提醒的定版](docs/assets/relayim-chat-evolution.png)

[深色桌面版](docs/assets/showcase/desktop/dark.png) · [自定义背景](docs/assets/showcase/desktop/wallpaper.png) · [真实双端](#聊天体验) · [桌面图集 · 22 张](docs/desktop-gallery.md) · [手机图集 · 24 张](docs/mobile-gallery.md)

[免登录体验](#免登录体验) · [英文说明](README_EN.md)

## 系统架构

一条消息写入 Kafka 后，Offline 和 Message Worker 分别消费同一事件。前者把消息保存到 MySQL，后者寻找收件人当前连接的节点。两条路径并行。收件人在线时，可能先看到消息，稍后才从历史记录里查到它。

![消息从 Realtime A 进入 Kafka，分别写入 MySQL 和目标节点的 Redis Stream，再从 Realtime B 送往接收端](docs/assets/relayim-message-path.svg)

| 组件 | 技术 | 负责什么 |
| --- | --- | --- |
| Web 客户端 | WebSocket、IndexedDB | 保存草稿、待发文件与同步进度，重连时复用原发送标识 |
| Gateway 和 User | go-zero、gRPC、etcd | 验证登录状态与会话权限，为重试分配稳定的消息标识，处理附件、收藏和公告 |
| Realtime A / B | WebSocket、Redis | 维护连接租约，验证目标连接，按连接排队写入 |
| Message Worker | Kafka、Redis Streams | 按在线路由把单聊或群聊事件写进目标节点的队列 |
| Offline | MySQL、Canal、Redis | 幂等落库、历史分页、离线同步与回执持久化，更新近期消息缓存 |

图片和文件单独通过 HTTP 上传到私有 MinIO，WebSocket 传递附件标识和元数据。下载时服务端再次检查会话成员身份、消息关联与撤回状态，并核对文件摘要。

## 聊天体验

### 在照片下讨论，引用原话定时间

陈知夏发来几张海边照片，林一在照片下留言，然后提出周六八点半集合。对方直接引用集合时间回复。照片讨论能集中查看，关于时间的答复仍然紧跟原话。

![两个真实测试账号通过不同 Realtime 节点交换照片、评论、引用和行程文件](docs/assets/relayim-ui-direct.png)

*真实服务 · 两个本机测试账号连接不同的 Realtime 节点，消息和文件均为测试素材。*

| 场景 | 操作 | 查看截图 |
| --- | --- | --- |
| 继续讨论 | 引用原文、在消息下评论、编辑或撤回自己的消息 | [照片评论](docs/assets/showcase/desktop/thread.png) · [真实讨论](docs/assets/showcase/desktop/discussion.png) |
| 回到原文 | 收藏重要消息，按文件名搜索，打开命中消息附近的上下文 | [收藏](docs/assets/showcase/mobile/saved.png) · [文件搜索](docs/assets/showcase/mobile/search.png) |
| 群里协调 | 选择成员发出 @ 提醒，群主或管理员置顶集合信息 | [群聊](docs/assets/relayim-ui-group.png) · [未读提醒](docs/assets/showcase/mobile/mentioned.png) |
| 界面偏好 | 使用不同宽度的布局，切换深色、跟随系统或自选背景 | [深色聊天](docs/assets/showcase/desktop/dark.png) · [手机设置](docs/assets/showcase/mobile/preferences.png) |

### 收件人离线时，文件去哪了

另一次双端测试中，收件人离线期间收到一份「行程备份.txt」和一张照片。重新登录后，未读分隔线仍在。接收端可以先从会话信息找文件，也可以搜「备份」回到消息所在的位置。

| 重新登录后补收 | 共享照片与文件 | 搜索文件名 |
| --- | --- | --- |
| ![离线补回的行程文件和照片](docs/assets/showcase/mobile/offline.png) | ![会话资料中的共享文件](docs/assets/showcase/mobile/shared.png) | ![按备份检索到聊天文件](docs/assets/showcase/mobile/search.png) |

*真实服务 · 手机宽度的浏览器截图。文件上限为 10 MiB，传输中断后可复用原发送标识重试整份文件。*

## 快速开始

### 免登录体验

使用 Node.js 22 或更新版本。在仓库根目录运行以下命令，无需安装前端依赖。

```sh
RELAYIM_FRONTEND_PORT=3100 node frontend/server.mjs
```

打开 [本机演示](http://localhost:3100/#demo)，进入「大洋路周末计划」。点「双端演示」或手机标题栏的双设备图标。选择「模拟断线」，从对端回复两句，再点「重连并补收」。点消息下方的「离线补回」可以查看同步说明。

![双端演示中，对端发出的两条消息在主端重连后标记为离线补回](docs/assets/showcase/desktop/reconnect.png)

*本地演示 · 两个视图共享页面内存，刷新会重置示例对话。该模式无需账号、数据库或消息队列。*

### 连接真实服务

按[完整启动说明](README.md#快速启动)配置并启动服务。Grafana 默认占用 3000 端口，先关闭上面的演示进程。在两个终端分别运行以下命令，使用默认 Compose 端口和本机开发代理。

```sh
RELAYIM_FRONTEND_PORT=3100 \
RELAYIM_FRONTEND_WS_ORIGIN=http://localhost:3000 \
RELAYIM_FRONTEND_AVATAR_CONNECT=http://127.0.0.1:9000 \
node frontend/server.mjs
```

```sh
RELAYIM_FRONTEND_PORT=3101 \
RELAYIM_FRONTEND_WS_ORIGIN=http://localhost:3000 \
RELAYIM_FRONTEND_REALTIME=ws://127.0.0.1:8087/ws/chat \
RELAYIM_FRONTEND_AVATAR_CONNECT=http://127.0.0.1:9000 \
node frontend/server.mjs
```

在 [A 端](http://localhost:3100/) 和 [B 端](http://localhost:3101/) 登录不同账号并互加好友。关闭 B 的页面，从 A 发送文件，再用 B 重新登录并下载。给文件写一条评论，回到 A 查看。若端口、头像签名端点或允许的 Origin 有变化，参照 [Web 配置](frontend/README.md)调整。

## 可靠投递

### 为什么发送成功后还有两种回执

| 信号 | 谁来确认 | 能判断什么 |
| --- | --- | --- |
| SendAck | 发送端所在的 Realtime | 服务端已接受这次发送，首次成功发送已获 Kafka 确认 |
| Stream XACK | 目标节点的消费者 | 节点已结束本次队列处理。正常在线路径中，消息已进入连接的发送队列 |
| DeliverAck | 单聊接收客户端 | 对端已收到消息 |
| ReadAck | 会话成员的客户端 | 用户已读到服务端验证过的消息位置 |
| Offline ACK | 补收消息的客户端 | 客户端已将这一页消息保存到本地 |

接收端可以一边查看历史、一边收到新消息。此时可以确认送达，阅读位置仍停在原处。群聊只记录每个成员自己的阅读位置，不向全群广播逐人回执。

[回执协议](docs/MESSAGING.md#message-ack-semantics) · [客户端持久化](frontend/storage.js) · [回执入库](service/message/receipt.go)

### 重试怎么避免多出一条消息

如果发送后连接中断，发送端可能连第一次的 SendAck 都没收到。重连后，它继续使用同一个 `clientMessageId`。User RPC 先按发送人与该标识找回原始事件，数据库唯一约束保护最终写入。Kafka 和 Redis 仍可能重放，客户端按 `messageId` 合并。

目标节点接管积压任务时，旧消费者也可能恢复。写入死信前，Redis 脚本核对待处理条目的当前持有人。已经换手的任务留给新消费者处理，避免旧进程把它提前清掉。

[发送身份](service/message/identity.go) · [路由去重](service/message/router.go) · [接管与死信](service/realtime/delivery_stream.go) · [回归用例](service/realtime/delivery_stream_test.go)

### 为什么同步游标和阅读位置要分开

历史和已读按 `(created_time, message_id)` 排序。离线补收则按入库时分配的 `offline_sequence` 前进。假如一条消息的编号较小、入库却更晚，接收端仍然能在下一次补拉时取到。客户端先提交 IndexedDB 事务，再确认同步进度。响应丢失后重复拉取也能安全合并。

[同步协议](docs/OFFLINE.md) · [查询与游标](service/offline/model.go) · [离线游标测试](tests/schema/mysql_integration_test.go)

## 验证结果

以下为 2026 年 12 月 14 日本机冻结验收记录。真实依赖运行和免登录演示分别测试。

| 验证范围 | 结果 | 覆盖场景 |
| --- | --- | --- |
| 接口契约 | 49 条 HTTP 路由、7 个用户 RPC | HTTP 请求经过生成的处理器和测试适配器，RPC 校验方法与字段编号 |
| 双节点通信 | Chrome 13 组基础流程，Chrome 与 WebKit 各 6 组扩展流程 | 私聊、群聊、断网重试、离线文件、评论与撤回 |
| 浏览器与存储 | 28 项前端单测，两个浏览器引擎各 22 种视口 | 草稿、待发附件升级、滚动定位与阅读位置 |
| 附件边界 | 10 MiB 往返摘要一致，超 1 字节返回 413 | 会话外用户或撤回后再次下载均返回 404 |
| 迁移恢复 | 覆盖 7 个中断位置，另一次升级保留 7 个附件关联 | 验证迁移 000011 在中断后恢复和重复执行 |

### 让长对话更快显示评论数

一次查询 200 条消息的评论数时，原来的执行计划会为每条原消息反复扫描同一会话。改用回复索引、跳过不允许嵌套回复的评论后，状态接口的 P95 延迟从 **54.49 ms 降至 5.05 ms**，独立复测为 5.14 ms。测试会话有 206 条消息，每轮测量 40 次。这组数据只反映本机的特定查询，不能用来推算线上容量。

[查询实现](service/user/chat/read.go) · [测试记录与局限](docs/RELEASE_FREEZE.md) · [优化过程](docs/INTERVIEW_IMPROVEMENTS.md#回归入口与本次结果)

### 运行回归测试

在仓库根目录运行以下回归测试。依赖真实服务的用例需要独立测试账号和相应环境，未配置时会跳过。

```sh
go test -count=1 -mod=readonly ./tests/contracts ./tests/schema ./service/message ./service/realtime
node --test frontend/*.test.js
```

## 可观测性

收件人在线却没有看到消息时，可以先看 Kafka 发布是否成功，再分别检查 Store 与 Route 消费积压。路由正常时，继续看目标节点的 Redis Stream 待处理数和连接发送队列。最后核对单聊 DeliverAck，判断接收端是否确认收到。

[Prometheus 配置](deploy/observability/prometheus/prometheus.yml)包含 7 个应用抓取目标和 2 个导出器。Grafana 提供[系统总览](deploy/observability/grafana/dashboards/relayim-system-overview.json)和[消息可靠性](deploy/observability/grafana/dashboards/relayim-messaging-reliability.json)两张看板。

## 项目文档

[中文说明](README.md) · [English README](README_EN.md) · [架构设计](docs/ARCHITECTURE.md) · [HTTP 与 RPC](docs/API_COMPATIBILITY.md) · [聊天功能](docs/CHAT_TOOLS.md) · [运行观测](docs/OBSERVABILITY.md) · [适用边界](docs/LIMITATIONS.md)

本机拓扑使用两个 Realtime 节点，其他基础服务为单实例。每个账号同时保留一条有效连接。撤回会阻止新的附件下载，无法删除已下载的副本。评论支持一层文字讨论。完整 Compose 故障演练、远端 CI 和实体手机不在本次验收范围内。
