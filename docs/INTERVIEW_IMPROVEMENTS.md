# RelayIM-Go 可靠消息改进笔记

维护方式：每项记录故障场景、实现取舍和验证结果。面试时可先讲可复现的故障，再说明原有保证的边界。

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

已落库消息可以替代预留记录。User RPC 每分钟最多清理 500 条已有对应消息的预留，重试找到已落库消息时也在事务内删除预留。预留锁和当前读保障清理并发时能恢复原身份。未落库预留继续保留原事件，保持重试身份承诺。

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
