# RelayIM-Go

中文 | [English](README_EN.md)

RelayIM-Go 是一个基于 Go 和 go-zero 构建的分布式即时通信后端，支持用户认证、好友与群聊、WebSocket 实时消息、离线同步、红包和基础可观测性。

项目重点处理多节点消息路由、重复消费、离线游标一致性、异步资金结算和故障恢复，并通过 Kafka、Redis Stream、MySQL、Canal、etcd、Prometheus 与 Grafana 构建可运行、可验证的后端链路。

## 核心亮点

- **多节点实时通信：** 使用 etcd 服务发现、Redis 路由租约和双 Realtime 节点管理 WebSocket 连接。每条连接保持单 reader、单 writer，并通过有界队列、心跳和 `connectionId` 条件删除处理慢客户端与连接替换。
- **可靠消息链路：** 消息进入 Kafka 后，由 Store 和 Route 两个独立 Consumer Group 分别完成持久化与在线路由。目标节点使用 Redis Stream Pending、ACK 和 XAUTOCLAIM 恢复未完成投递。
- **离线同步与冷热归并：** 为每个用户、每个会话维护独立 ACK 游标，使用复合游标归并 Redis 热数据与 MySQL 完整历史，减少分页重复和遗漏。
- **红包异步一致性：** 使用 MySQL 本地事务和 Transactional Outbox 保持扣款与业务记录一致，通过 Redis Lua、Stream、Kafka、唯一约束、失败重放和过期退款完成异步结算。
- **可观测性与工程验证：** Prometheus 采集 10 个 Target，Grafana 自动加载两张 RelayIM Dashboard；核心链路经过 Unit Test、Contract Test、Race、Compose、E2E 和故障恢复验证。

## 项目规模

| 项目 | 数量 |
|---|---:|
| HTTP 路由 | 43 |
| User RPC 方法 | 6 |
| 核心业务表 | 13 |
| Realtime 节点 | 2 |
| Prometheus Target | 10 |
| Grafana Dashboard | 2 |

这些数字由契约测试、Schema 测试、Compose 配置和可观测性冒烟测试固定，不包含性能或容量推测。

## 总体架构

```mermaid
flowchart TB
    Client["Client"] --> Gateway["Gateway"]
    Client --> RTA["Realtime A"]
    Client --> RTB["Realtime B"]

    Gateway --> UserAPI["User API"]
    Gateway --> Offline["Offline"]
    Gateway --> RedPacket["RedPacket"]

    UserRPC["User RPC"]
    RTA --> UserRPC
    RTB --> UserRPC

    RTA --> Kafka[("Kafka")]
    RTB --> Kafka
    RedPacket --> Kafka
    Kafka --> Worker["Message Worker / Route Group"]
    Kafka --> OfflineStore["Offline / Store Group"]
    Worker --> Streams["Redis Stream"]
    Streams --> RTA
    Streams --> RTB

    UserAPI --> MySQL[("MySQL")]
    UserRPC --> MySQL
    OfflineStore --> MySQL
    RedPacket --> MySQL
    UserAPI --> Redis[("Redis")]
    RedPacket --> Redis
    UserAPI --> MinIO[("MinIO")]
    Kafka --> KafkaExporter["Kafka Exporter"]
    Redis --> RedisExporter["Redis Exporter"]
    MySQL --> Canal["Canal"]
    Canal --> Offline
    Offline --> Redis

    Gateway -. "discovery" .-> Etcd[("etcd")]
    UserAPI -. "register" .-> Etcd
    Offline -. "register" .-> Etcd
    RedPacket -. "register" .-> Etcd
    RTA -. "register" .-> Etcd
    RTB -. "register" .-> Etcd

    Prometheus["Prometheus"] -. "scrape" .-> Gateway
    Prometheus -. "scrape" .-> UserAPI
    Prometheus -. "scrape" .-> UserRPC
    Prometheus -. "scrape" .-> RTA
    Prometheus -. "scrape" .-> RTB
    Prometheus -. "scrape" .-> Worker
    Prometheus -. "scrape" .-> Offline
    Prometheus -. "scrape" .-> RedPacket
    Prometheus -. "scrape" .-> KafkaExporter
    Prometheus -. "scrape" .-> RedisExporter
    Grafana["Grafana"] --> Prometheus
```

| 组件 | 职责 |
|---|---|
| Gateway | 校验会话、注入可信身份，并通过 etcd 发现将 HTTP 请求代理到业务服务。 |
| User API / RPC | 负责认证、资料、好友、群组、会话与消息权限校验。 |
| Realtime | 管理 WebSocket 生命周期，完成消息校验、Kafka 发布和节点 Stream 投递。 |
| Message Worker | 消费独立 Route Group，解析在线路由并写入目标节点 Redis Stream。 |
| Offline | 消费 Store Group 写入消息与通知，提供 Pull、ACK、历史查询和 Canal 热缓存投影。 |
| RedPacket | 负责红包发送、领取、Outbox 发布、异步结算、重放与过期退款。 |
| MySQL / Redis / Kafka | 分别承载持久化业务事实、租约/缓存/工作队列和 At-least-once 事件传输。 |

## 核心消息链路

```mermaid
sequenceDiagram
    participant Sender as Sender Client
    participant RT as Realtime
    participant RPC as User RPC
    participant Kafka
    participant Store as Offline Store Group
    participant DB as MySQL
    participant Route as Message Route Group
    participant Stream as Redis Stream
    participant Target as Target Realtime
    participant Receiver as Receiver Client

    Sender->>RT: WebSocket message + clientMessageId
    RT->>RPC: validate sender and session
    RPC-->>RT: allowed
    RT->>Kafka: publish message-topic
    par Persistence
        Kafka-->>Store: relayim-message-store-v1
        Store->>DB: idempotent message insert
    and Online routing
        Kafka-->>Route: relayim-message-route-v1
        Route->>Stream: XADD target node delivery
        Stream-->>Target: XREADGROUP
        Target->>Target: enqueue bounded writePump
        alt enqueue succeeds
            Target->>Stream: XACK and XDEL
            Target-->>Receiver: messageId + createdTime
        else unavailable or queue pressure
            Target-->>Stream: keep Pending for recovery
        end
    end
```

1. Store 与 Route 使用不同 Consumer Group，使数据库持久化和在线投递分别推进；某条链路短暂失败时不会阻塞另一条链路的职责边界。
2. 跨节点投递使用每节点 Redis Stream，路由端无需持有目标进程内连接；Pending 与 XAUTOCLAIM 为节点重启和慢客户端保留恢复入口。
3. 整体采用 At-least-once processing；`messageId`、`clientMessageId` 和 MySQL 唯一约束将重复传输收敛为幂等业务效果。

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

Grafana 启动时自动加载 `RelayIM / System Overview` 和 `RelayIM / Messaging and Reliability`。Prometheus 抓取 8 个应用端点、Kafka Exporter 和 Redis Exporter，共 10 个 Target。

| 观察面 | 主要指标 |
|---|---|
| API / RPC | 请求量、错误率与耗时分布 |
| Realtime | WebSocket 在线连接、替换、慢队列和投递耗时 |
| Message | 接入、Kafka 发布、落库、路由、投递和 Consumer 结果 |
| Kafka / Redis | Consumer Lag、Redis Stream Pending 与 reclaim 结果 |
| Offline / Canal | Pull、ACK、通知、热缓存投影和 Canal 处理状态 |
| RedPacket | 创建、领取、结算、退款、Outbox、失败重放和 Durable DLQ |

Dashboard JSON、Datasource 和 Prometheus 配置均在 `deploy/observability/` 中版本化。当前仓库未提交真实运行截图，避免用占位图代替运行证据。

## 快速启动

要求本机安装 Go 1.24.10、Docker Compose v2、`curl`、`jq` 和 `openssl`。

```bash
cp .env.example .env
# 修改所有 CHANGE_ME 配置；本地注册演示可将 RELAYIM_ENVIRONMENT 设为 test

make bootstrap
make compose-up
make health
make observability-health
```

默认访问地址来自 `.env.example` 与 Compose 的端口映射：

| 服务 | 地址 |
|---|---|
| Gateway | <http://localhost:8080> |
| Prometheus | <http://localhost:9090> |
| Grafana | <http://localhost:3000> |
| MinIO Console | <http://localhost:9001> |
| Realtime A | `ws://localhost:8083/ws/chat` |
| Realtime B | `ws://localhost:8087/ws/chat` |

停止并保留本地数据卷：

```bash
make compose-down
```

`make compose-reset` 会删除当前 RelayIM Compose 项目的本地 Volume，仅用于明确需要重建数据的场景，不应放入默认启动流程。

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
| Contract Test | 43 个 HTTP 路由和 6 个 RPC |
| E2E | 注册、好友、消息、离线、通知、红包和故障恢复 |
| Observability Smoke | 10 个 Target、Dashboard、PromQL 和真实消息指标 |

`make e2e` 会初始化空数据库、Kafka Topic 和 MinIO Bucket，注入 Kafka、Redis、MySQL、Canal 与服务重启场景，并检查幂等效果、恢复路径、指标和日志脱敏。

### 故障边界

| 故障点 | 可见行为 | 恢复方式 |
|---|---|---|
| Kafka 发布 | 客户端收到明确失败，Consumer 不提前提交 | 重试原事件；Outbox 或 Stream 保留工作 |
| Redis 路由或 Stream | Readiness 降级，在线投递不静默成功 | 租约恢复、Pending 重领或 Offline 同步 |
| MySQL 写入 | Consumer 返回错误且不提交 Offset | 依赖恢复后按唯一键重试 |
| Canal 投影 | 热缓存可能暂时落后，MySQL 历史仍可读取 | Rollback、退避重连并继续投影 |
| 服务退出 | 停止接收新工作并执行有界关闭 | Compose 重启后从 Kafka、Stream 或 Outbox 继续 |

这些行为由单元测试和完整 E2E 共同覆盖，详细运维动作见 [Operations](docs/OPERATIONS.md)。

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
| [Offline](docs/OFFLINE.md) | Pull/ACK、游标、冷热归并和通知 |
| [RedPacket](docs/REDPACKET.md) | Outbox、领取、结算、重放与退款 |
| [Observability](docs/OBSERVABILITY.md) | 指标、Target、Dashboard 和 PromQL |
| [Operations](docs/OPERATIONS.md) | 启停、健康检查与恢复流程 |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | 常见故障定位路径 |
| [Limitations](docs/LIMITATIONS.md) | 当前能力边界 |
| [Known issues](docs/KNOWN_ISSUES.md) | 已知问题与剩余风险 |

## 设计边界

RelayIM-Go 当前定位为本地可复现、学习和面试演示系统；基础设施采用单实例，Realtime 使用双节点。项目不声称生产级高可用、Exactly Once 或容量性能结果，也不包含前端、音视频、Agent 和完整多设备语义。具体技术边界见 [Limitations](docs/LIMITATIONS.md) 与 [Known issues](docs/KNOWN_ISSUES.md)。
