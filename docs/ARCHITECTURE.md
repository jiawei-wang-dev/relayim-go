# RelayIM-Go architecture

The web client uses HTTP for account, history and file operations, and WebSocket for messaging. The development server proxies both to the configured upstreams. The Go Gateway only handles HTTP. Each Realtime node authenticates its own WebSocket connections and delegates database-backed checks to User RPC.

## System context

```mermaid
flowchart LR
    C["Web client"] -->|HTTP| G["Gateway"]
    C <-->|WebSocket| RT["Realtime A / B"]
    G --> UA["User API"]
    G --> OA["Offline"]
    RT --> UR["User RPC"]
    RT -->|publish| K[("Kafka")]
    K -->|Store| OA
    K -->|Route| MW["Message Worker"]
    MW -->|group membership| UR
    MW -->|lease lookup and XADD| R[("Redis")]
    R -->|node Stream| RT
    RT -->|renew lease| R
    G -->|session| R
    UA -->|account and chat state| DB[("MySQL")]
    UA --> M[("MinIO")]
    UR --> DB
    OA -->|store and read| DB
    OA -->|notification outbox| K
    DB --> CA["Canal"]
    CA -->|hot projection via Offline| R
    G -. discovery .-> E[("etcd")]
```

The diagram highlights application data flow. The [deployment file](../deploy/compose/docker-compose.yml) specifies the full local dependency graph. A single process runs each infrastructure service. Only the Realtime service has two nodes.

## Service responsibilities

| Service | Responsibility | Boundary |
| --- | --- | --- |
| Gateway | CORS, method and path checks, sessions, trusted identity, discovery and HTTP proxying | Accept identity only after authentication |
| User API | Accounts, relationships, sessions, avatar presigning, chat files, bookmarks, revisions and announcements | Validate membership and author or group role before changes |
| User RPC | Profiles and member lookup, send permissions, immutable sending identity | Authenticate internal callers and signed end users where required |
| Realtime | WebSocket lifecycle, validation, Kafka publish, target-node stream processing and connection queues | Keep SQL outside this process |
| Message Worker | Consume Route events, resolve recipients and append to their node streams | Leave durable message insertion to the Store group |
| Offline | Consume Store events, persist notifications and receipts, serve history and sync, run Canal projection and notification outbox | Keep sync progress independent of reading |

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

## Social boundary

Contact and Group HTTP traffic is owned by User API; User RPC is a separate
go-zero zrpc process over the same MySQL truth. Friend acceptance is one local
transaction across application, two directed friend rows, the single-session
pair, session membership, and durable notification. `single_session_pair`
provides the unordered-pair uniqueness that `session` plus `user_session` alone
cannot express. Group lists and RPC batches use JOIN/IN aggregation rather than
per-row queries. See `SOCIAL_MODEL.md` and `USER_RPC.md`.

## Authentication and identity

1. Login verifies a password or uses the configured verification-code adapter.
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

The [message path](MESSAGING.md) has two independent Kafka consumers. The diagram below follows an online direct message. The Store path can finish before or after online delivery.

```mermaid
sequenceDiagram
    participant A as Sender
    participant RT as Realtime A
    participant U as User RPC
    participant K as Kafka
    participant S as Offline
    participant W as Message Worker
    participant R as Redis
    participant B as Realtime B
    participant C as Recipient
    A->>RT: Send message with clientMessageId
    RT->>U: Validate and reserve the canonical event
    U-->>RT: Canonical identity and content
    RT->>K: Publish keyed by sessionId
    K-->>RT: Broker acknowledgement
    RT-->>A: SendAck
    par Store
        K->>S: Consume and persist in MySQL
    and Route
        K->>W: Consume and resolve online recipients
        W->>R: Append to target node stream
        R->>B: Read stream entry
        B->>B: Check connection and enqueue
        B->>R: XACK after successful enqueue
        B-->>C: Asynchronous socket write
    end
```

An expired lease can skip online delivery. A stale or replaced connection can end the queue task without a socket write. A client reconnects through the [sync API](OFFLINE.md). Repeated delivery is possible. Unique keys and client-side deduplication preserve idempotent effects.

## Message persistence, hot cache, and offline ACK

- `MessageStoreConsumer` inserts by unique `message_id` and `(sender_id,client_message_id)`.
- Transient database errors return for retry; malformed events go to a DLQ/error table.
- Canal observes committed message inserts and refreshes the seven-day Redis hot set.
- Redis accelerates recent history; MySQL supplies complete history.
- History pagination uses `(created_time,message_id)`.
- `last_ack_offline_sequence` advances on explicit Offline ACK. Pull leaves it unchanged. A later sequence can have a smaller `last_ack_message_id`.
- Unread counts remain presentation metadata only.
- Offline summaries are rebuilt from MySQL and never deleted by reads; only the
  explicit monotonic ACK advances durable state, so a lost response is safe.

Offline owns the Message Store group. It runs its
notification Store group, notification Outbox publisher, Canal runner, and
HTTP server under one lifecycle. Gateway discovers it at
`/relayim/services/offline-api`. Redis ZSET/HASH keys are a seven-day projection
only; MySQL serves cache-failure and cold-history fallback. See `OFFLINE.md` and
`CANAL.md`.

## Attachment and message changes

The sender uploads bytes through User API, which reserves the file identity in MySQL and writes to private MinIO storage. The Store transaction binds the file to a message. The download endpoint checks membership, the binding, recall status and checksum. If routing arrives first, the client retries the initial fetch within a bounded interval.

The original message and send intent remain immutable. Latest revisions, bookmarks, mentions and announcements are stored separately. Offline applies the latest projection after combining cache and database results. See [chat tools](CHAT_TOOLS.md).

Previously applied migrations and historical ledger records remain intact. For deployments that predate retirement of the payment module, see [retirement notes](RELEASE_FREEZE.md#保留边界).

## Data ownership

| State | Owner/source of truth | Cache/transport |
|---|---|---|
| Users/friends/sessions/groups/balances | MySQL | Redis validation cache; User RPC |
| Messages/notifications/ACK cursor | MySQL | Kafka; Redis seven-day hot data/pending summaries |
| Online connection | Realtime connection process | Leased Redis routing record |
| Chat revisions and saved messages | MySQL | Foreground client refresh and local version merge |
| Service membership | etcd lease | Gateway resolver snapshot |
| Uploaded objects | MinIO | Avatar presigning or authenticated chat file access |

## Failure semantics

- Kafka: at-least-once with unique business keys; no Exactly Once claim.
- MySQL: local transactions only; cross-system work uses Outbox/Stream state machines.
- Redis Streams: consumer groups, pending inspection, reclaim timeout, and idempotent handlers.
- Canal: reconnect with backoff and explicit handling/acknowledgement.
- Permanent event errors: DLQ/error record with redacted payload digest.
- Readiness fails when required dependencies or background components are unavailable.
- Shutdown order: stop accepting requests/connections, stop consumers/runners, flush/close producers, then close dependencies.

## Local deployment topology

The checked-in Compose stack starts MySQL, Redis, Kafka, etcd, MinIO, and Canal;
then runs least-privilege MySQL initialization, versioned migrations, exact
Kafka topic creation, and private MinIO bucket initialization before starting
User RPC, User API, Offline, Message Worker, two Realtime nodes, and
Gateway. Runtime images share one multi-stage Dockerfile, contain only the
selected static binary plus CA/time-zone/health tooling, and run as the
unprivileged `relayim` user.

Kafka has an internal listener advertised as `kafka:9092` and a separately
mapped host listener. This avoids advertising host-only addresses to service
containers while retaining host-driven integration tests. Canal authenticates
as `relayim_canal` with only SELECT and replication privileges; applications
continue to use the schema-scoped `relayim` account.

Prometheus scrapes all seven application targets plus Kafka and Redis
exporters. Application metrics cover requests, connection lifecycle, message
processing, actual Redis Stream pending summaries, durable MySQL Outbox/DLQ
counts, Offline and Canal. Grafana provisions a Prometheus
datasource and the `System Overview` and `Messaging and Reliability`
dashboards from version-controlled files. Kafka consumer lag comes only from
broker/group offsets observed by `kafka_exporter`; no application placeholder
lag is emitted.

The deployment is a reproducible local verification topology, not a production
HA claim. Redis and each infrastructure component are intentionally single
node, Kafka replication factor is one, TLS termination is external, and
resource sizing, alerting, SLOs, and long-term metric retention remain an
operations concern.

[Repository layout](../README_EN.md#repository-layout) · [Operational metrics](OBSERVABILITY.md) · [Local validation](RELEASE_FREEZE.md)
