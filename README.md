<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/relayim-header-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="./docs/assets/relayim-header-light.svg">
    <img alt="RelayIM-Go — Distributed Real-time Messaging Backend" src="./docs/assets/relayim-header-light.svg" width="100%">
  </picture>
</p>

<p align="center">
  <a href="./README.md">中文</a> ·
  <a href="./README_EN.md">English</a> ·
  <a href="./docs/ARCHITECTURE.md">Architecture</a> ·
  <a href="#快速启动">Quick Start</a> ·
  <a href="#运行截图">运行截图</a> ·
  <a href="#可观测性">Observability</a>
</p>

RelayIM-Go 是一个基于 Go 与 go-zero 构建的分布式即时通信后端，围绕多节点 WebSocket、可靠消息投递、离线恢复、幂等一致性和故障恢复构建完整 IM 核心链路。

Kafka 与 Redis Stream 解耦消息持久化和在线投递，MySQL 保存业务事实，Prometheus / Grafana 提供运行状态观测。

当前范围：红包模块冻结，保留历史代码与回归测试，不继续开发红包业务。本轮聚焦 IM 消息时间精度、独立阅读状态恢复、Stream 原子确认和内部 RPC 边界。实现与面试讲解记录见 [持续改进文档](docs/INTERVIEW_IMPROVEMENTS.md#红包冻结后的-im-优化)。

## 架构预览

<p align="center">
  <img src="./docs/assets/relayim-architecture.svg" alt="RelayIM-Go simplified architecture" width="92%">
</p>

消息进入 Kafka 后由 Store / Route 两个独立 Consumer Group 分别完成持久化与在线投递，跨节点投递通过目标节点 Redis Stream 完成。

[查看完整架构设计 →](docs/ARCHITECTURE.md)

## 核心能力

<table>
<tr>
<td width="50%" valign="top"><strong>Multi-node Realtime</strong><br>etcd discovery · Redis route lease<br>Dual Realtime nodes · connection ownership</td>
<td width="50%" valign="top"><strong>Reliable Delivery</strong><br>Kafka Store / Route groups<br>Redis Stream · Pending · XAUTOCLAIM</td>
</tr>
<tr>
<td width="50%" valign="top"><strong>Offline Recovery</strong><br>Independent ACK cursor · stable pagination<br>Redis hot cache · MySQL history</td>
<td width="50%" valign="top"><strong>Async Consistency</strong><br>Transactional Outbox · Redis Lua<br>Idempotent settlement · durable replay</td>
</tr>
</table>

## 快速启动

要求本机安装 Go 1.24.10、Docker Compose v2、`curl`、`jq` 和 `openssl`。

```bash
cp .env.example .env
# 填写所有 CHANGE_ME 配置；本地注册演示可将 RELAYIM_ENVIRONMENT 设为 test
make bootstrap
make compose-up
make health
make observability-health
make e2e
```

| 服务 | 默认地址 |
|---|---|
| Gateway | <http://localhost:8080> |
| Prometheus | <http://localhost:9090> |
| Grafana | <http://localhost:3000> |
| MinIO Console | <http://localhost:9001> |
| Realtime A / B | `ws://localhost:8083/ws/chat` · `ws://localhost:8087/ws/chat` |

<details>
<summary>配置与停止方式</summary>

默认地址来自 `.env.example` 与 Compose 端口映射。`make compose-down` 会停止服务并保留本地数据卷；`make compose-reset` 会删除当前 RelayIM Compose 项目的本地 Volume，只应在明确需要重建数据时使用。

完整环境变量说明见 [Configuration](docs/CONFIGURATION.md)，运行与恢复流程见 [Operations](docs/OPERATIONS.md)。

</details>

## 运行截图

以下截图来自本地运行的 RelayIM Web。登录后使用真实后端收发消息，截图中的联系人和聊天内容均为测试数据。启动网页客户端见 [前端使用说明](frontend/README.md)。

### 登录

<img src="./docs/assets/relayim-ui-sign-in.png" width="900" alt="RelayIM 独立登录页，左侧为消息往返插画，右侧为登录表单和免登录演示入口">

### 联系人与群聊入口

<img src="./docs/assets/relayim-ui-contacts.png" width="900" alt="RelayIM 通讯录，包含好友列表、好友申请和创建群聊入口">

### 单聊

<img src="./docs/assets/relayim-ui-direct.png" width="900" alt="RelayIM 单聊，展示双方消息、发送状态和会话管理入口">

### 群聊

<img src="./docs/assets/relayim-ui-group.png" width="900" alt="RelayIM 群聊，展示群消息、发言人、成员人数和群成员入口">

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
        RedPacket["RedPacket"]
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
    Gateway --> RedPacket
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
    RedPacket --> MySQL
    RedPacket --> Redis
    RedPacket --> Kafka
    MySQL --> Canal
    Canal --> Redis
    Gateway -. "服务发现" .-> Etcd
    Realtime -. "节点注册与发现" .-> Etcd
```

| 组件 | 职责 |
|---|---|
| Gateway | 校验会话、注入可信身份，并通过 etcd 发现将 HTTP 请求代理到业务服务。 |
| User API / RPC | 负责认证、资料、好友、群组、会话与消息权限校验。 |
| Realtime | 管理 WebSocket 生命周期，完成消息校验与 Kafka 发布，并消费本节点 Redis Stream，将消息放入在线连接的发送队列。 |
| Message Worker | 消费独立 Route Group，解析在线路由并写入目标节点 Redis Stream。 |
| Offline | 消费 Store Group 写入消息与通知，提供 Pull、ACK、历史查询和 Canal 热缓存投影。 |
| RedPacket | 负责红包发送、领取、Outbox 发布、异步结算、重放与过期退款。 |
| MySQL | 保存持久化业务事实，是业务数据的事实来源。 |
| Redis | 承载在线路由、热缓存和可靠 Stream 工作队列。 |
| Kafka | 解耦消息接入、持久化和在线投递链路。 |
| etcd | 提供服务注册与发现。 |

完整服务依赖和数据所有权参见 [架构文档](docs/ARCHITECTURE.md)。

## 核心亮点详解

- **多节点实时通信：** 使用 etcd 服务发现、Redis 路由租约和双 Realtime 节点管理 WebSocket 连接。每条连接保持单 reader、单 writer，并通过有界队列、心跳和 `connectionId` 条件删除处理慢客户端与连接替换。
- **可靠消息链路：** 消息进入 Kafka 后，由 Store 和 Route 两个独立 Consumer Group 分别完成持久化与在线路由。目标节点使用 Redis Stream Pending、ACK 和 XAUTOCLAIM 恢复未完成投递。
- **离线同步与冷热归并：** 为每个用户、每个会话维护独立 ACK 游标，使用复合游标归并 Redis 热数据与 MySQL 完整历史，减少分页重复和遗漏。
- **红包异步一致性：** 使用 MySQL 本地事务和 Transactional Outbox 保持扣款与业务记录一致，通过 Redis Lua、Stream、Kafka、唯一约束、失败重放和过期退款完成异步结算。
- **可观测性与工程验证：** Prometheus 采集 10 个 Target，Grafana 自动加载两张 RelayIM Dashboard；核心链路经过 Unit Test、Contract Test、Race、Compose、E2E 和故障恢复验证。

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
    RTA->>RPC: 鉴权与业务校验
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
        RTB->>Stream: 成功入队后 ACK
        RTB-->>Receiver: 异步发送消息
    end
```

1. Store 与 Route 使用不同 Consumer Group，使持久化和在线投递独立执行。
2. Redis Stream 提供 Pending、ACK 和 XAUTOCLAIM，用于跨节点失败恢复；消息在成功放入目标连接的发送队列后 ACK，不代表接收客户端已完成业务确认。
3. 系统采用 At-least-once processing，通过 `messageId`、`clientMessageId` 和数据库唯一约束实现幂等业务效果。

## Message ACK Semantics

| 确认边界 | 语义 |
|---|---|
| SendAck（现有 `type: "ack"`） | Kafka Publish 成功，服务端可靠接受发送 |
| Redis Stream XACK | 目标节点已成功放入对应 Connection 发送队列 |
| DeliverAck | 单聊接收客户端主动确认收到消息 |
| ReadAck | 单聊或群聊用户主动确认已读到经验证的会话位置 |
| Offline ACK | 客户端已同步/持久化到的位置 |

这些状态彼此独立：SendAck 不代表送达，Stream XACK 不代表客户端收到，
DeliverAck 不代表已读，Offline ACK 也不代表已读。ReadAck 使用每个
`(userId, sessionId)` 独立的 `(createdTime, messageId)` 复合游标并在数据库
行锁内单调推进；它不会读写现有 `last_ack_message_id`。单聊 ACK 持久化后
通过 Redis Route → 节点 Stream → Realtime 通知另一方；发送方离线不会
回滚已保存的 receipt/read cursor。群聊 ReadAck 只维护当前成员 cursor，
不进行成员 fan-out。

Realtime 的 `deliver_ack_ack` / `read_ack_ack` 只表示 ACK 事件已进入 Kafka；
Store Group 完成持久化验证后，会向当前请求连接异步发送对应的
`deliver_ack_result` / `read_ack_result`。群聊 DeliverAck 等业务拒绝会返回
明确错误码，而不是静默忽略。

当前仅支持单用户单当前连接、单聊 DeliverAck，以及单聊/群聊 ReadAck；
不支持多设备 ACK、群聊逐成员 DeliverAck、群聊已读人数/成员列表聚合。
系统仍是 At-least-once + 幂等，不宣称 Exactly Once。协议、时序和持久化
细节见 [Messaging 文档](docs/MESSAGING.md#message-ack-semantics)。

## 三个核心技术难点

### 多节点消息可靠投递

**问题：** Kafka Consumer Group 只会把一条记录交给一个消费者，但目标用户的 WebSocket 可能连接在另一台 Realtime 节点。

**方案：** Route Group 先读取 Redis 在线租约，再把消息写入目标节点专属 Stream；目标节点通过 Consumer Group、Pending、ACK 和 XAUTOCLAIM 管理投递。

**结果：** 路由与进程内连接解耦，成功进入有界发送队列后才 ACK；节点故障时未完成工作仍可被重领，重复由 `messageId` 吸收。

### 离线游标与冷热归并

**问题：** Pull 即删除会在响应丢失时造成消息缺口，单一时间游标也无法稳定处理同毫秒消息和冷热数据重叠。

**方案：** 每个用户会话保存单调递增的 `lastAckMessageId`，Pull 不推进游标；历史查询使用 `(createdTime, messageId)` 复合游标，并按 `messageId` 归并 Redis 与 MySQL。

**结果：** 重复 Pull 和 ACK 可安全重试，Redis 只承担近期加速，MySQL 始终提供完整历史与缓存失败回退。

### 红包异步事务与失败重放

**问题：** 扣款、缓存初始化、Kafka 发布和领取结算跨越多个系统，任一步骤失败都可能带来重复扣款、重复入账或未完成退款。

**方案：** 扣款、账本、红包与 Outbox 在一个 MySQL 事务内提交；Redis Lua 原子领取，Stream publish-before-ACK，结算依赖唯一键和条件状态迁移，失败记录可持久化重放。

**结果：** 系统不依赖分布式事务或 Exactly Once，使用 At-least-once 工作流和幂等业务屏障完成单次入账与单次退款效果。

## 可观测性

RelayIM-Go 使用 Prometheus + Grafana 提供基础运行观测，当前 Compose 环境包含 **10/10 Prometheus Targets** 和 **2 张自动加载 Dashboard**。

主要覆盖：

- HTTP / RPC 请求量、错误率与延迟
- WebSocket 在线连接
- 消息 `received → publish → store → route → delivery` 链路
- Kafka Consumer Lag
- Redis Stream Pending / Claim
- Offline Pull / ACK
- Outbox / DLQ
- RedPacket 异常与恢复

Dashboard：

- `RelayIM / System Overview`
- `RelayIM / Messaging and Reliability`

详细指标、PromQL、Dashboard 和 observability smoke 验证方式见 [可观测性文档](docs/OBSERVABILITY.md)。

## 五分钟 Demo

1. 复制 `.env.example`，替换所有 `CHANGE_ME`，启动完整 Compose，并运行 `make health`。
2. 运行 `make observability-health`，在 Prometheus Targets 页面确认 10 个 Target 为 UP。
3. 通过 Gateway 创建两个用户，发送好友申请并接受，取得双方 token 与单聊 `sessionId`。
4. 用户 A 连接 Realtime A，用户 B 连接 Realtime B；由 A 发送一条带 `clientMessageId` 的消息，确认 B 跨节点收到且 A 得到成功 ACK。
5. 断开用户 B，再由 A 发送消息；B 重新上线后调用 `/api/offline/messages`，本地保存成功后调用 `/api/offline/messages/ack` 推进游标。
6. 创建一个包含两位成员的群会话，通过 `/api/chat/redPacket/send` 发送红包，再由另一位用户调用 `/api/chat/redPacket/receive` 领取。
7. 打开 Grafana，依次查看 WebSocket、消息 Store/Route、Kafka Lag、Redis Pending、Offline Pull/ACK、Outbox 和红包结算指标。
8. 需要一次性自动验证完整流程时运行 `make e2e`；它使用独立 Compose 项目和端口，完成后自动清理。

## 测试与可靠性验证

<p align="center">
  <code>Unit</code> · <code>Contract</code> · <code>Race</code> · <code>E2E</code> · <code>Fault Recovery</code>
</p>

```bash
GOTOOLCHAIN=local go test ./...
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go test -race ./...
make e2e
make observability-smoke
```

| 验证项 | 覆盖内容 |
|---|---|
| Unit Test | 事务、幂等、权限、游标和状态机 |
| Race Test | WebSocket 连接管理与并发路径 |
| Contract Test | 45 个 HTTP 路由和 7 个 RPC |
| E2E | 真实浏览器社交/阅读/草稿/失败管理、双节点消息、离线、通知、冻结模块兼容回归和故障恢复 |
| Observability Smoke | 10 个 Target、Dashboard、PromQL 和真实消息指标 |

`make e2e` 会初始化空数据库、Kafka Topic 和 MinIO Bucket，注入 Kafka、Redis、MySQL、Canal 与服务重启场景，并检查幂等效果、恢复路径、指标和日志脱敏。

完整 E2E 还需要 Node.js 22+、Playwright 1.56.1 和 Chromium（仅测试依赖，静态前端运行无需 npm 安装）：

```bash
npm install --prefix /tmp/relayim-browser playwright@1.56.1 --no-audit --no-fund
/tmp/relayim-browser/node_modules/.bin/playwright install chromium
export RELAYIM_PLAYWRIGHT_MODULE=/tmp/relayim-browser/node_modules/playwright/index.mjs
node --test frontend/*.test.js
make e2e
```

若已有开发栈占用测试端口，使用 `RELAYIM_E2E_PORT_OFFSET=10000 make e2e`，不必停止已有服务。真实联合 E2E 不 mock 业务 HTTP/WebSocket；固定响应的浏览器细粒度回归及客户端使用说明见 [RelayIM Web](frontend/README.md)。红包继续冻结，保留原有兼容回归，不新增业务。

### 故障边界

| 故障点 | 可见行为 | 恢复方式 |
|---|---|---|
| Kafka 发布 | 客户端收到明确失败，Consumer 不提前提交 | 重试原事件；Outbox 或 Stream 保留工作 |
| Redis 路由或 Stream | Readiness 降级，在线投递不静默成功 | 租约恢复、Pending 重领或 Offline 同步 |
| MySQL 写入 | Consumer 返回错误且不提交 Offset | 依赖恢复后按唯一键重试 |
| Canal 投影 | 热缓存可能暂时落后，MySQL 历史仍可读取 | Rollback、退避重连并继续投影 |
| 服务退出 | 停止接收新工作并执行有界关闭 | Compose 重启后从 Kafka、Stream 或 Outbox 继续 |

这些行为由单元测试和完整 E2E 共同覆盖，详细运维动作见 [Operations](docs/OPERATIONS.md)。

## 项目规模

| 项目 | 数量 |
|---|---:|
| HTTP 路由 | 43 |
| User RPC 方法 | 6 |
| 数据库表 | 19 |
| Realtime 节点 | 2 |
| Prometheus Target | 10 |
| Grafana Dashboard | 2 |

这些数字由契约测试、Schema 测试、Compose 配置和可观测性冒烟测试固定，不包含性能或容量推测。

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
| `api/` | go-zero HTTP API 契约。 |
| `cmd/` | Gateway、User、Realtime、Worker、Offline、RedPacket 与迁移命令入口。 |
| `common/` | 认证、事件、事务、ID、日志、指标及基础设施公共组件。 |
| `service/` | 用户、消息、Realtime、Offline 和 RedPacket 的领域与运行时实现。 |
| `migrations/` | 带校验和的版本化 MySQL 迁移。 |
| `deploy/` | Docker Compose、Prometheus、Grafana 与初始化配置。 |
| `scripts/` | 代码生成、Compose 运维、E2E 和安全检查脚本。 |
| `tests/` | Contract、Schema、Realtime、Messaging、Social 与 Observability 集成测试。 |
| `docs/` | 架构、契约、配置、运维、故障排查和设计边界文档。 |

## 文档导航

| 文档 | 内容 |
|---|---|
| [Architecture](docs/ARCHITECTURE.md) | 服务边界、数据所有权和失败语义 |
| [Authentication](docs/AUTHENTICATION.md) | Token、Session、可信身份与登录限制 |
| [API compatibility](docs/API_COMPATIBILITY.md) | HTTP 路由与 RPC 契约 |
| [Event contracts](docs/EVENT_CONTRACTS.md) | Kafka Event、版本与 Consumer Group |
| [Offline](docs/OFFLINE.md) | Pull/ACK、落库顺序、History 分页和通知 |
| [面试改进笔记](docs/INTERVIEW_IMPROVEMENTS.md) | 故障场景、设计取舍、迁移和验证记录 |
| [RedPacket](docs/REDPACKET.md) | Outbox、领取、结算、重放与退款 |
| [Observability](docs/OBSERVABILITY.md) | 指标、Target、Dashboard 和 PromQL |
| [Operations](docs/OPERATIONS.md) | 启停、健康检查与恢复流程 |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | 常见故障定位路径 |
| [Limitations](docs/LIMITATIONS.md) | 当前能力边界 |
| [Known issues](docs/KNOWN_ISSUES.md) | 已知问题与剩余风险 |

## 设计边界

RelayIM-Go 当前定位为本地可复现、学习和面试演示系统，基础设施采用单实例，Realtime 使用双节点。仓库附带轻量网页客户端，运行方式见 [Frontend](frontend/README.md)。当前边界及验证范围见 [Limitations](docs/LIMITATIONS.md) 与 [Known issues](docs/KNOWN_ISSUES.md)。
