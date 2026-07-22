# RelayIM-Go Architecture Baseline

## Scope and principles

RelayIM-Go rebuilds the established IM backend with the same service boundaries and public semantics while correcting identity, concurrency, durability, and operability defects. This milestone does not include AI, moments, new contact products, a new front end, RAG, MCP, PgVector, or Kubernetes.

Design priorities:

1. MySQL is the durable business source of truth.
2. Kafka delivery is treated as at-least-once; business writes are idempotent.
3. Redis holds leased routing state, hot data, and explicit work queues—not unrecoverable truth.
4. Authenticated server context is authoritative for user identity.
5. Every background component has a bounded lifecycle, retries, and an observable failure path.
6. Public compatibility is preferred unless it conflicts with security or correctness.

## Target system context

```mermaid
flowchart LR
    C["Client"] --> G["RelayIM Gateway"]
    C --> RT1["Realtime node A"]
    C --> RT2["Realtime node B"]

    G --> UA["User API"]
    G --> OA["Offline API"]
    G --> RP["RedPacket API"]

    RT1 --> UR["User RPC"]
    RT2 --> UR
    UA --> URDB[("MySQL")]
    UR --> URDB
    OA --> URDB
    RP --> URDB

    UA --> K[("Kafka")]
    RT1 --> K
    RT2 --> K
    RP --> K
    K --> MS["MessageStoreConsumer"]
    K --> MR["MessageRouteConsumer"]
    K --> NS["NotificationStoreConsumer"]
    MS --> URDB
    NS --> URDB

    MR --> R[("Redis")]
    R --> RT1
    R --> RT2
    URDB --> CANAL["CanalRunner"]
    CANAL --> R

    UA --> MINIO[("MinIO")]
    G -. discovery .-> E[("etcd")]
    UA -. register .-> E
    OA -. register .-> E
    RP -. register .-> E
    RT1 -. lease .-> E
    RT2 -. lease .-> E
```

This diagram shows the complete service dependencies. The README uses a simplified business architecture so readers can understand the core path quickly.

## Service responsibilities

| Service | Responsibility | Must not do |
|---|---|---|
| Gateway | CORS, token/session validation, trusted identity injection, discovery, load balancing, reverse proxy, unified upstream errors | Own business data or trust client identity headers |
| User API | Account/profile/token flows; friends, groups, sessions; balance reads; MinIO presign | Host WS connections or perform cross-service message routing |
| User RPC | Batched user/member lookup and message permission validation | Expose unauthenticated public HTTP behavior |
| Realtime | Authenticated WS lifecycle, message parsing, server IDs/timestamps, User RPC validation, canonical publish, per-node delivery | Persist messages directly or write concurrently to a socket |
| Offline | Message/notification persistence, Canal hot-cache update, history/offline/ACK APIs | Treat unread counts as cursors or delete unacknowledged summaries |
| RedPacket | Send/receive/query/expiration orchestration, money transactions, Outbox/Stream relays | Rely on best-effort Redis/Kafka actions after money commits |

## Layering

Go-zero service code retains the reference learning model:

```text
API/Proto definition
  -> generated Handler / RPC server
  -> Logic (one use case)
  -> Service (reusable domain rules)
  -> Model (persistence only)
```

- `ServiceContext` assembles validated dependencies at startup.
- Generated files remain separate and contain no handwritten business logic.
- Cross-model transactions obtain one `sqlx.Session` through `txctx`.
- Stable events live under `common/event`; Redis keys live behind centralized builders.

## Phase-4 social boundary

Contact and Group HTTP traffic is owned by User API; User RPC is a separate
go-zero zrpc process over the same MySQL truth. Friend acceptance is one local
transaction across application, two directed friend rows, the single-session
pair, session membership, and durable notification. `single_session_pair`
provides the unordered-pair uniqueness that `session` plus `user_session` alone
cannot express. Group lists and RPC batches use JOIN/IN aggregation rather than
per-row queries. See `SOCIAL_MODEL.md` and `USER_RPC.md`.

## Authentication and identity

1. Login verifies bcrypt/Argon2 password or a replaceable verification-code adapter.
2. The server issues a signed Access Token and high-entropy Refresh Token.
3. Redis maintains access-token, refresh-token, and both user indexes atomically.
4. Gateway verifies signature/claims and the Redis session, removes any incoming trusted-header spoof, then injects the authenticated user ID.
5. WS performs the same Access Token/session verification during handshake.
6. Message `senderId` is always derived from the connection identity.
7. Refresh rotates tokens; logout and single-login replacement revoke old mappings immediately.

## Realtime connection and delivery model

Each connection owns:

- immutable `connectionId`;
- one read pump;
- one write pump;
- bounded send channel;
- protocol Ping/Pong deadlines;
- idempotent cleanup that compares `connectionId` before deleting state.

Online routing uses `ws:user:<userId>` with `nodeId`, `connectionId`, and expiry. Heartbeats renew the lease.

Phase 5 implemented the authenticated connection/lease lifecycle. Phase 6 now
implements the diagram's canonical Kafka publish, independent Store/Route
groups, and per-node Stream delivery; no local-only shared Kafka group remains.

```mermaid
sequenceDiagram
    participant Client
    participant RT as Realtime
    participant UserRPC
    participant Kafka
    participant Router as MessageRouteConsumer
    participant Redis
    participant Target as Target Realtime

    Client->>RT: WS message + clientMessageId
    RT->>UserRPC: validate authenticated sender/session
    UserRPC-->>RT: allowed
    RT->>Kafka: canonical event, key=sessionId
    Kafka-->>Router: route consumer group
    Router->>Redis: resolve users and XADD realtime:deliver:nodeId
    Redis-->>Target: consumer-group delivery
    Target->>Target: enqueue bounded writePump
    Target->>Redis: XACK after enqueue
    Target-->>Client: server messageId/createdTime
```

The persistence consumer is a different Kafka group, so it receives the same canonical event independently. Pending Stream entries are reclaimed after node failure; all deliveries remain message-ID idempotent.

## Message persistence, hot cache, and offline ACK

- `MessageStoreConsumer` inserts by unique `message_id` and `(sender_id,client_message_id)`.
- Transient database errors return for retry; malformed events go to a DLQ/error table.
- Canal observes committed message inserts and refreshes the seven-day Redis hot set.
- Redis accelerates recent history; MySQL supplies complete history.
- History pagination uses `(created_time,message_id)`.
- `last_ack_message_id` is monotonic per user/session. Pull does not advance it; explicit ACK does.
- Unread counts remain presentation metadata only.
- Offline summaries are rebuilt from MySQL and never deleted by reads; only the
  explicit monotonic ACK advances durable state, so a lost response is safe.

Phase 7 gives Offline final ownership of the Message Store group and starts its
notification Store group, notification Outbox publisher, Canal runner, and
HTTP server under one lifecycle. Gateway discovers it at
`/relayim/services/offline-api`. Redis ZSET/HASH keys are a seven-day projection
only; MySQL serves cache-failure and cold-history fallback. See `OFFLINE.md` and
`CANAL.md`.

## RedPacket durability

### Send

One MySQL transaction debits balance, creates the packet, appends the balance ledger, and writes an Outbox event. An idempotent publisher initializes Redis and emits the canonical chat event; it marks Outbox completion only after all required actions succeed.

### Receive

One Lua script verifies duplicate state, removes one amount, records the claimant, and appends a claim event to `redpacket:receive:stream`. A relay publishes to Kafka and ACKs the Stream only after success. The Kafka consumer settles claim record, recipient balance, ledger, and conditional packet state in one MySQL transaction.

### Expiration

Due IDs move atomically from the expiry ZSet to a processing ZSet. Settlement conditionally expires the packet and refunds remaining value in one transaction. Completion removes processing state; a reaper returns timed-out work for retry. Completion and expiration state transitions cannot overwrite each other.

The scheduler lock uses a unique owner token with compare-and-renew/delete;
business uniqueness and conditional MySQL transitions remain authoritative if
the lock expires. The current deployment supports a single Redis primary, not
Redis Cluster: claim Lua touches packet-local keys and the shared receive
Stream, which cannot share one cluster hash slot without redesigning Stream
partitioning.

## Data ownership

| State | Owner/source of truth | Cache/transport |
|---|---|---|
| Users/friends/sessions/groups/balances | MySQL | Redis validation cache; User RPC |
| Messages/notifications/ACK cursor | MySQL | Kafka; Redis seven-day hot data/pending summaries |
| Online connection | Realtime connection process | Leased Redis routing record |
| Red packet money/status/claims | MySQL | Redis pool/records/work Streams; Kafka |
| Service membership | etcd lease | Gateway resolver snapshot |
| Uploaded objects | MinIO | Presigned URL metadata |

## Failure semantics

- Kafka: at-least-once with unique business keys; no Exactly Once claim.
- MySQL: local transactions only; cross-system work uses Outbox/Stream state machines.
- Redis Streams: consumer groups, pending inspection, reclaim timeout, and idempotent handlers.
- Canal: reconnect with backoff and explicit handling/acknowledgement.
- Permanent event errors: DLQ/error record with redacted payload digest.
- Readiness fails when required dependencies or background components are unavailable.
- Shutdown order: stop accepting requests/connections, stop consumers/runners, flush/close producers, then close dependencies.

## Phase-9 local deployment topology

The checked-in Compose stack starts MySQL, Redis, Kafka, etcd, MinIO, and Canal;
then runs least-privilege MySQL initialization, versioned migrations, exact
Kafka topic creation, and private MinIO bucket initialization before starting
User RPC, User API, Offline, RedPacket, Message Worker, two Realtime nodes, and
Gateway. Runtime images share one multi-stage Dockerfile, contain only the
selected static binary plus CA/time-zone/health tooling, and run as the
unprivileged `relayim` user.

Kafka has an internal listener advertised as `kafka:9092` and a separately
mapped host listener. This avoids advertising host-only addresses to service
containers while retaining host-driven integration tests. Canal authenticates
as `relayim_canal` with only SELECT and replication privileges; applications
continue to use the schema-scoped `relayim` account.

Prometheus scrapes all eight application processes plus Kafka and Redis
exporters. Application metrics cover requests, connection lifecycle, message
processing, actual Redis Stream pending summaries, durable MySQL Outbox/DLQ
counts, Offline, RedPacket, and Canal. Grafana provisions a Prometheus
datasource and the `System Overview` and `Messaging and Reliability`
dashboards from version-controlled files. Kafka consumer lag comes only from
broker/group offsets observed by `kafka_exporter`; no application placeholder
lag is emitted.

The deployment is a reproducible local verification topology, not a production
HA claim. Redis and each infrastructure component are intentionally single
node, Kafka replication factor is one, TLS termination is external, and
resource sizing, alerting, SLOs, and long-term metric retention remain an
operations concern.

## Planned repository shape

```text
common/
  common/ event/ etcd/ kafka/ middleware/ model/constants/ txctx/ utils/
service/
  gateway/
  user/api/ user/rpc/ user/model/
  realtime/
  offline/api/ offline/model/
  redpacket/api/ redpacket/model/
deploy/
  compose/ canal/ mysql/ kafka/
migrations/
docs/
scripts/
tests/
```
