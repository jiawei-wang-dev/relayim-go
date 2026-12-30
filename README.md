<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/relayim-header-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="./docs/assets/relayim-header-light.svg">
    <img alt="RelayIM-Go — Distributed Real-time Messaging Backend" src="./docs/assets/relayim-header-light.svg" width="100%">
  </picture>
</p>

<p align="center">
  <a href="./README_SHOWCASE.md"><strong>图文介绍</strong></a> ·
  <a href="./README_EN.md">English</a> ·
  <a href="#快速启动">快速启动</a> ·
  <a href="#运行截图">运行截图</a> ·
  <a href="#核心消息链路">消息链路</a> ·
  <a href="#测试与可靠性验证">测试</a>
</p>

RelayIM-Go 是一个基于 Go 和 go-zero 的即时通信系统，包含分布式消息服务与适配桌面、手机的 Web 客户端。用户可以跨节点私聊和群聊，发送照片与文件，在消息下评论，或从收藏和搜索结果回到原文。

收件人断线时，消息会继续写入 MySQL。重新登录后，客户端先补收并保存，再按实际阅读位置上报已读。发送、投递、阅读和离线同步有各自的确认条件。

## 运行截图

### 桌面端

![RelayIM 群聊中的照片讨论、共享行程和群成员列表](docs/assets/showcase/desktop/inbox.png)

*本地演示 · 「大洋路周末计划」群里，大家在照片下讨论拍摄地点，约好集合时间，再把行程文件发到群里。*

[消息操作](docs/assets/showcase/desktop/menu.png) · [中文表情搜索](docs/assets/showcase/desktop/emoji.png) · [手机群聊](docs/assets/showcase/mobile/group.png) · [手机查找消息](docs/assets/showcase/mobile/search.png)

### 聊天界面演进（历史版本）

![四版手机聊天界面对比，从文字对话、蓝白版图文消息到海岸照片群聊，再到支持收藏、评论和群提醒的定版](docs/assets/relayim-chat-evolution.png)

[深色桌面版](docs/assets/showcase/desktop/dark.png) · [自定义背景](docs/assets/showcase/desktop/wallpaper.png) · [真实双端](#真实双端) · [桌面图集 · 22 张](docs/desktop-gallery.md) · [手机图集 · 24 张](docs/mobile-gallery.md)

## 架构预览

![从 Realtime A 接入消息，经 Kafka 分别交给 Offline 和 Message Worker，在线消息通过 Redis Stream 送到 Realtime B](docs/assets/relayim-message-path.svg)

[完整服务架构](docs/ARCHITECTURE.md) · [回执协议](docs/MESSAGING.md#message-ack-semantics) · [附件和评论](docs/CHAT_TOOLS.md)

## 核心能力

| 能力 | 实现 |
| --- | --- |
| 跨节点通信 | Realtime 维护 WebSocket 与在线租约。Message Worker 查询目标节点，把工作交给该节点的 Redis Stream。 |
| 断线恢复 | 以会话入库序列补拉，按消息编号合并。离线同步进度与已读位置独立。 |
| 发送幂等 | 按发送人和客户端重试键预留消息身份。Redis 去重有时限，MySQL 唯一键保护持久化结果。 |
| 消息协作 | 引用、单层评论、收藏、编辑、撤回、群成员提醒和公告。文件经鉴权接口写入与读取私有 MinIO。 |

## 快速启动

### 只体验聊天

安装 Node.js 22 或更新版本，在仓库根目录运行以下命令。无需 npm 安装或配置后端。

```sh
RELAYIM_FRONTEND_PORT=3100 node frontend/server.mjs
```

打开 [本机演示](http://localhost:3100/#demo)，点照片下的评论数，再用「双端演示」模拟断线和补收。演示内容保存在页面内存，刷新后重置。这里指定 3100，避免与 Grafana 默认的 3000 端口冲突。

### 从源码编译前端

使用 Node.js 22 或更新版本和 npm，在仓库根目录运行。依赖来自公开的 npm 仓库，无需私有组件源或访问令牌。

```sh
npm ci --prefix frontend/client
npm run check --prefix frontend/client
npm run build --prefix frontend/client
node --test frontend/*.test.js
RELAYIM_FRONTEND_PORT=3100 node frontend/server.mjs
```

内置 Arc Pro 表情选择器不适用项目通用许可。[前端源码与许可说明](frontend/README.md) · [第三方声明](frontend/THIRD_PARTY_NOTICES.txt)

### 连接真实服务

需要 Go 1.24.10、Docker Compose v2、Make、`curl`、`jq` 和 `openssl`。已有环境升级前先备份并阅读[迁移说明](migrations/README.md)。以下流程用于新建本机环境。

```sh
test -f .env || cp .env.example .env
```

编辑 `.env`，替换全部 `CHANGE_ME` 占位值。本机测试注册可设置 `RELAYIM_ENVIRONMENT=test`，验证码由测试发送器写入默认的 `.runtime/verification.delivery`。其他环境需配置实际验证服务。不要分享环境文件和测试验证码。

```sh
make bootstrap
make compose-up
make health
make observability-health
```

确认端口与 `.env` 一致。停止前面的免登录进程，再按[双端命令](README_SHOWCASE.md#连接真实服务)分别启动两个开发代理。用不同账号登录并互加好友，即可在两端验证图片上传、离线取回、评论和回执。更多参数见 [Web 使用说明](frontend/README.md)。

| 服务 | 默认地址 |
|---|---|
| Gateway | <http://localhost:8080> |
| Prometheus | <http://localhost:9090> |
| Grafana | <http://localhost:3000> |
| MinIO Console | <http://localhost:9001> |
| Realtime A / B | `ws://localhost:8083/ws/chat` · `ws://localhost:8087/ws/chat` |

<details>
<summary>配置与停止方式</summary>

默认地址来自 `.env.example` 与 Compose 端口映射。`make compose-down` 会停止服务并保留本地数据卷。`make compose-reset` 会删除当前 RelayIM Compose 项目的本地 Volume，只应在明确需要重建数据时使用。

完整环境变量说明见 [Configuration](docs/CONFIGURATION.md)，运行与恢复流程见 [Operations](docs/OPERATIONS.md)。

</details>

## 聊天体验

### 照片评论与自定义背景

| 在深色模式下展开照片评论 | 给群聊换一张背景 |
| --- | --- |
| ![深色群聊与照片讨论串](docs/assets/showcase/desktop/dark-thread.png) | ![带自定义背景的群聊与共享行程](docs/assets/showcase/desktop/wallpaper.png) |

*本地演示 · [查看原图](docs/assets/showcase/desktop/photo.png) · [查看收藏](docs/assets/showcase/desktop/saved.png) · [双端断线补收](docs/assets/showcase/desktop/reconnect.png)*

### 真实双端

两个测试账号分别连接本机的两个 Realtime 节点。下面是接收端在手机宽度浏览器中看到的对话、离线附件和群提醒。

| 照片讨论与引用回复 | 重连后补收行程和照片 | 群里有人提到我 |
| --- | --- | --- |
| ![私聊里的照片、评论和集合时间](docs/assets/showcase/mobile/direct.png) | ![未读分隔线下的行程文件与照片](docs/assets/showcase/mobile/offline.png) | ![群公告与成员提醒](docs/assets/showcase/mobile/mentioned.png) |

[桌面私聊](docs/assets/relayim-ui-direct.png) · [桌面群聊](docs/assets/relayim-ui-group.png) · [登录页](docs/assets/relayim-ui-sign-in.png) · [通讯录演示](docs/assets/relayim-ui-contacts.png) · [应用功能与权限](docs/CHAT_TOOLS.md)

## 总体架构

```mermaid
flowchart LR
    Client["Client"]

    subgraph Access["接入层"]
        Gateway["Gateway"]
        Realtime["Realtime A / B"]
    end

    subgraph Business["业务服务"]
        User["User API / RPC"]
        Offline["Offline"]
        Worker["Message Worker"]
    end

    subgraph Messaging["消息基础设施"]
        Kafka[("Kafka")]
        Stream[("Redis Streams")]
    end

    subgraph Storage["数据与存储"]
        MySQL[("MySQL")]
        Redis[("Redis")]
        MinIO[("MinIO")]
        Canal["Canal"]
        Etcd[("etcd")]
    end

    Client -->|"HTTP"| Gateway
    Client <-->|"WebSocket"| Realtime
    Gateway --> User
    Gateway --> Offline
    Realtime -->|"权限校验"| User
    Realtime -->|"发布消息"| Kafka
    Realtime -->|"路由租约"| Redis
    Kafka -->|"Store Group"| Offline
    Kafka -->|"Route Group"| Worker
    Offline -->|"持久化"| MySQL
    Worker -->|"在线路由"| Stream
    Worker -->|"查询路由"| Redis
    Stream --> Realtime
    User --> MySQL
    User --> Redis
    User --> MinIO
    Offline --> Redis
    MySQL --> Canal
    Canal --> Redis
    Gateway -. "服务发现" .-> Etcd
    Realtime -. "节点注册与发现" .-> Etcd
```

| 组件 | 职责 |
|---|---|
| Gateway | 校验会话、注入可信身份，并通过 etcd 发现将 HTTP 请求代理到业务服务。 |
| User API / RPC | 负责账号与社交关系、消息权限、发送身份预留、附件和消息变更。 |
| Realtime | 管理 WebSocket 生命周期，完成消息校验与 Kafka 发布，并消费本节点 Redis Stream，将消息放入在线连接的发送队列。 |
| Message Worker | 消费独立 Route Group，解析在线路由并写入目标节点 Redis Stream。 |
| Offline | 消费 Store Group 写入消息与通知，提供 Pull、ACK、历史查询和 Canal 热缓存投影。 |
| MySQL | 保存消息、发送身份、版本、会话成员和各自的游标。 |
| MinIO | 保存私有头像与聊天附件，下载前由用户服务校验附件权限与摘要。 |
| Redis | 承载在线路由、热缓存和可靠 Stream 工作队列。 |
| Kafka | 解耦消息接入、持久化和在线投递链路。 |
| etcd | 提供服务注册与发现。 |

完整服务依赖和数据所有权参见 [架构文档](docs/ARCHITECTURE.md)。

## 核心亮点详解

- 单连接维护一个读协程、一个写协程与有界队列，通过心跳和 `connectionId` 条件删除处理慢客户端与连接替换。
- 两个 Kafka 消费组各自提交进度。目标节点借助 Redis Stream 的 Pending 列表和 `XAUTOCLAIM` 恢复未完成任务。
- 历史记录按 `(created_time, message_id)` 合并 Redis 与 MySQL，离线补收按 `offline_sequence` 分页。客户端只在 IndexedDB 事务提交后确认同步。
- 本机双节点测试覆盖发送重试、读取位置、附件恢复与撤回。详见[冻结记录](docs/RELEASE_FREEZE.md)。

## 核心消息链路

```mermaid
sequenceDiagram
    participant Sender as 发送端
    participant RTA as Realtime A
    participant RPC as User RPC
    participant Kafka as Kafka
    participant Store as Store Consumer
    participant DB as MySQL
    participant Route as Route Consumer
    participant Stream as Redis Stream
    participant RTB as Realtime B
    participant Receiver as 接收端

    Sender->>RTA: 发送消息
    RTA->>RPC: 校验会话并预留发送身份
    RPC-->>RTA: 校验通过
    RTA->>Kafka: 发布标准消息事件
    Kafka-->>RTA: 发布成功
    RTA-->>Sender: 返回消息 ACK

    par 持久化链路
        Kafka->>Store: Store Group 消费
        Store->>DB: 幂等写入消息
    and 在线投递链路
        Kafka->>Route: Route Group 消费
        Route->>Route: 查询接收方在线路由
        Route->>Stream: 写入目标节点 Stream
        Stream->>RTB: 消费 Pending 消息
        RTB->>RTB: 放入 writePump 发送队列
        RTB->>Stream: 正常投递入队后 XACK
        RTB-->>Receiver: 异步发送消息
    end
```

1. Store 与 Route 使用不同 Consumer Group，使持久化和在线投递独立执行。
2. Redis Stream 通过 Pending、ACK 和 XAUTOCLAIM 恢复未完成的投递任务。正常在线路径在目标连接入队后 XACK，收到消息则由接收客户端另行确认。
3. 系统采用 At-least-once processing，通过 `messageId`、`clientMessageId` 和数据库唯一约束实现幂等业务效果。

## Message ACK Semantics

| 确认边界 | 语义 |
|---|---|
| SendAck（现有 `type: "ack"`） | 服务端接受发送。首次发送成功时，Kafka 已确认发布 |
| Redis Stream XACK | 目标节点结束该队列任务。正常路径在连接入队后确认，连接失效等终止分支也会确认并清理 |
| DeliverAck | 单聊接收客户端主动确认收到消息 |
| ReadAck | 单聊或群聊用户主动确认已读到经验证的会话位置 |
| Offline ACK | 客户端已同步/持久化到的位置 |

这些确认分别记录服务端接收、节点处理、客户端送达、用户阅读和本地同步。每个 `(userId, sessionId)` 使用独立的 `(createdTime, messageId)` 已读游标，服务端在数据库行锁内单调推进。离线同步进度按 `last_ack_offline_sequence` 单独推进，`last_ack_message_id` 记录对应消息。

单聊回执持久化后，经 Redis 路由、目标节点 Stream 和 Realtime 通知另一方。发送方断线时，服务端仍保留已经保存的回执和阅读位置。群聊只维护当前成员的阅读位置。

Realtime 的 `deliver_ack_ack` / `read_ack_ack` 只表示 ACK 事件已进入 Kafka。
Store Group 完成持久化验证后，会向当前请求连接异步发送对应的
`deliver_ack_result` / `read_ack_result`。群聊 DeliverAck 等业务拒绝会返回
明确错误码。

每个账号同时保留一条有效连接。群聊不提供逐成员送达回执、已读人数或已读成员列表。系统采用至少一次处理与幂等合并。协议、时序和持久化细节见 [Messaging 文档](docs/MESSAGING.md#message-ack-semantics)。

## 三个核心技术难点

### 多节点消息可靠投递

收件人的 WebSocket 可能位于任一节点。Route 组查询 Redis 在线租约，把消息写入目标节点专属 Stream。目标节点验证连接编号后入队。若消费者暂停，其他消费者可在超时后接管。对准备进入死信队列的任务，Lua 脚本核对当前持有人，防止旧进程清理新进程已经接管的工作。

[路由去重](service/message/router.go) · [投递处理](service/realtime/delivery_stream.go) · [消费者交接测试](service/realtime/delivery_stream_test.go)

### 离线同步与历史排序

历史和已读位置按创建时间与消息编号排序。离线同步依据单独的入库序列。即使较小的消息编号更晚入库，客户端也能补到这条消息。Pull 不推进位置，服务端收到 Offline ACK 后把 `lastAckMessageId` 解析为对应的 `offline_sequence`。单调前进的是 `last_ack_offline_sequence`，消息编号本身可能减小。

[同步语义](docs/OFFLINE.md) · [游标实现](service/offline/model.go)

### 发送重试与附件一致性

如果对端先收到消息、发送端却丢失了 SendAck，重发会复用原来的 `clientMessageId`。User RPC 按发送人和重试键找回标准事件。附件先以相同身份上传，消息落库时再绑定下载关系。在线路由先完成时，客户端短暂退避后重试取件。撤回会阻止后续下载，无法删除对方已保存的副本。

[身份预留](service/message/identity.go) · [附件服务](service/user/chat/files.go) · [双端测试](scripts/browser-chat.mjs)

## 可观测性

默认 Compose 配置包含 9 个 Prometheus 抓取目标和 2 张 Grafana 看板。各目标当前是否在线，由 `make observability-health` 在启动后检查。

可以查看以下指标。

- HTTP / RPC 请求量、错误率与延迟
- WebSocket 在线连接
- 消息接入与发布、独立的 Store 和 Route 消费以及目标节点投递
- Kafka Consumer Lag
- Redis Stream Pending / Claim
- Offline Pull / ACK
- Outbox / DLQ

Grafana 提供两张看板。

- `RelayIM / System Overview`
- `RelayIM / Messaging and Reliability`

详细指标、PromQL、Dashboard 和 observability smoke 验证方式见 [可观测性文档](docs/OBSERVABILITY.md)。

## 双端演示流程

1. 按[快速启动](#连接真实服务)准备本机测试环境，启动 Compose 和两个 Web 客户端。
2. 运行 `make observability-health`，在 Prometheus Targets 页面确认 9 个 Target 为 UP。
3. 分别打开 3100、3101 端口，用两个不同的测试账号登录，互加好友后打开私聊。
4. 用户 A 连接 Realtime A，用户 B 连接 Realtime B。由 A 发送一条带 `clientMessageId` 的消息，确认 B 跨节点收到且 A 得到成功 ACK。
5. 关闭 B 的页面，让 A 发一条消息。B 重新登录后，客户端调用 `/api/offline/messages`，本地保存成功后再调用 `/api/offline/messages/ack`。
6. 打开 Grafana，依次查看 WebSocket、消息 Store/Route、Kafka Lag、Redis Pending、Offline Pull/ACK 和 Outbox 指标。
7. 登录 Web 客户端，在私聊发送附件，离线方重新登录后下载核对。收藏原文并写一条评论，再由原作者编辑或撤回。在群聊试试 @ 成员与发布公告。
8. 需要一次性自动验证完整流程时运行 `make e2e`。它使用独立 Compose 项目和端口，完成后自动清理。

## 测试与可靠性验证

[本机验收](docs/RELEASE_FREEZE.md)记录了 Go、前端、真实依赖及跨节点浏览器结果。本次未执行完整 Compose 故障演练与远端 CI。以下命令用于复现，条件集成测试需要相应环境。

<p align="center">
  <code>Unit</code> · <code>Contract</code> · <code>Race</code> · <code>E2E</code> · <code>Fault Recovery</code>
</p>

```bash
GOTOOLCHAIN=local go test ./...
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go test -race ./...
node --test frontend/*.test.js
```

| 验证项 | 覆盖内容 |
|---|---|
| Unit Test | 事务、幂等、权限、游标和状态机 |
| Race Test | WebSocket 连接管理与并发路径 |
| Contract Test | 49 条 HTTP 路由和 7 个用户 RPC，见[契约断言](tests/contracts/contracts_test.go) |
| E2E | 浏览器社交与聊天、双节点消息、附件、离线、通知、权限和故障恢复 |
| Observability Smoke | 9 个 Target、Dashboard、PromQL 和真实消息指标 |

`make e2e` 会初始化空数据库、Kafka Topic 和 MinIO Bucket，注入 Kafka、Redis、MySQL、Canal 与服务重启场景，并检查幂等效果、恢复路径、指标和日志脱敏。

完整服务在测试模式下运行时，可用 `make observability-smoke` 创建测试用户并验证指标变化。另行启动的 E2E 还需要 Node.js 22+、Playwright 1.56.1 和 Chromium。静态前端本身无需安装 npm 依赖。

```bash
npm install --prefix /tmp/relayim-browser playwright@1.56.1 --no-audit --no-fund
/tmp/relayim-browser/node_modules/.bin/playwright install chromium
export RELAYIM_PLAYWRIGHT_MODULE=/tmp/relayim-browser/node_modules/playwright/index.mjs
node --test frontend/*.test.js
make e2e
```

若已有开发栈占用测试端口，使用 `RELAYIM_E2E_PORT_OFFSET=10000 make e2e`。双端测试使用真实服务，浏览器会主动中断上传以验证重试。固定响应的界面测试见 [RelayIM Web](frontend/README.md)。

### 故障边界

| 故障点 | 可见行为 | 恢复方式 |
|---|---|---|
| Kafka 发布 | 客户端收到明确失败，Consumer 不提前提交 | 重试原事件。Outbox 或 Stream 保留工作 |
| Redis 路由或 Stream | Readiness 降级，在线投递不静默成功 | 租约恢复、Pending 重领或 Offline 同步 |
| MySQL 写入 | Consumer 返回错误且不提交 Offset | 依赖恢复后按唯一键重试 |
| Canal 投影 | 热缓存可能暂时落后，MySQL 历史仍可读取 | Rollback、退避重连并继续投影 |
| 服务退出 | 停止接收新工作并执行有界关闭 | Compose 重启后从 Kafka、Stream 或 Outbox 继续 |

上表为预期恢复行为。故障演练入口见 [E2E 脚本](scripts/e2e_full.sh)，实际完成范围见[本机验收](docs/RELEASE_FREEZE.md)。

## 项目规模

| 项目 | 数量 |
|---|---:|
| Gateway HTTP 路由 | 49（User 38，Offline 11） |
| User RPC 方法 | 7 |
| 版本化迁移 | 11 |
| Realtime 节点 | 2 |
| Prometheus Target | 9 |
| Grafana Dashboard | 2 |

数字来自[路由测试](tests/contracts/generated_runtime_test.go)、[迁移测试](tests/schema/schema_test.go)、[Compose](deploy/compose/docker-compose.yml) 和[监控配置](deploy/observability/prometheus/prometheus.yml)，分别描述接口规模与默认配置。

## 技术栈

| 分类 | 技术 |
|---|---|
| Language | Go 1.24.10 |
| Framework | go-zero 1.9.2、gRPC 1.65.0 / zRPC |
| Realtime | Gorilla WebSocket 1.5.0 |
| Messaging | Kafka 3.9.2、Redis Stream（Redis 7.4.2） |
| Storage | MySQL 8.0.45、Redis 7.4.2、MinIO `RELEASE.2025-04-22T22-12-26Z` |
| Discovery | etcd 3.5.30 |
| CDC | Canal 1.1.8 |
| Observability | Prometheus 3.12.0、Grafana 13.1.0 |
| Delivery | Docker Compose v2、固定版本镜像 |

依赖选择和 Go 1.24.10 兼容性记录见 [Dependency Decisions](docs/DEPENDENCY_DECISIONS.md)。

## 项目目录

| 目录 | 说明 |
|---|---|
| `frontend/` | Web 聊天界面、IndexedDB、离线恢复与本机开发代理。 |
| `api/` | go-zero HTTP API 契约。 |
| `cmd/` | Gateway、User、Realtime、Worker、Offline 与迁移命令入口。 |
| `common/` | 认证、事件、事务、ID、日志、指标及基础设施公共组件。 |
| `service/` | 用户、消息、Realtime 和 Offline 的领域与运行时实现。 |
| `migrations/` | 带校验和的版本化 MySQL 迁移。 |
| `deploy/` | Docker Compose、Prometheus、Grafana 与初始化配置。 |
| `scripts/` | 代码生成、Compose 运维、E2E 和安全检查脚本。 |
| `tests/` | Contract、Schema、Realtime、Messaging、Social 与 Observability 集成测试。 |
| `docs/` | 架构、契约、配置、运维、故障排查和设计边界文档。 |

## 文档导航

| 文档 | 内容 |
|---|---|
| [图文介绍](README_SHOWCASE.md) | 真实对话、架构与操作路径 |
| [本机验收](docs/RELEASE_FREEZE.md) | 测试环境、运行结果和未覆盖范围 |
| [Architecture](docs/ARCHITECTURE.md) | 服务边界、数据所有权和失败语义 |
| [Authentication](docs/AUTHENTICATION.md) | Token、Session、可信身份与登录限制 |
| [API compatibility](docs/API_COMPATIBILITY.md) | HTTP 路由与 RPC 契约 |
| [Event contracts](docs/EVENT_CONTRACTS.md) | Kafka Event、版本与 Consumer Group |
| [Offline](docs/OFFLINE.md) | Pull/ACK、落库顺序、History 分页和通知 |
| [面试改进笔记](docs/INTERVIEW_IMPROVEMENTS.md) | 故障场景、设计取舍、迁移和验证记录 |
| [Observability](docs/OBSERVABILITY.md) | 指标、Target、Dashboard 和 PromQL |
| [Operations](docs/OPERATIONS.md) | 启停、健康检查与恢复流程 |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | 常见故障定位路径 |
| [Limitations](docs/LIMITATIONS.md) | 当前能力边界 |
| [Known issues](docs/KNOWN_ISSUES.md) | 已知问题与剩余风险 |

## 设计边界

RelayIM-Go 当前定位为本地可复现、学习和面试演示系统，基础设施采用单实例，Realtime 使用双节点。仓库附带轻量网页客户端，运行方式见 [Frontend](frontend/README.md)。当前版本只运行即时通信服务，历史迁移和账本读取继续保留。旧部署升级见[退役说明](docs/RELEASE_FREEZE.md#保留边界)。当前边界及验证范围见 [Limitations](docs/LIMITATIONS.md) 与 [Known issues](docs/KNOWN_ISSUES.md)。
