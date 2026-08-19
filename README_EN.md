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
  <a href="#quick-start">Quick Start</a> ·
  <a href="#observability">Observability</a>
</p>

RelayIM-Go is a distributed instant-messaging backend built with Go and go-zero, centered on multi-node WebSocket access, reliable delivery, offline recovery, idempotent consistency, and failure recovery.

Kafka and Redis Streams decouple durable storage from online delivery, MySQL preserves business facts, and Prometheus / Grafana expose runtime behavior.

## Architecture preview

<p align="center">
  <img src="./docs/assets/relayim-architecture.svg" alt="RelayIM-Go simplified architecture" width="92%">
</p>

After a message enters Kafka, independent Store and Route consumer groups handle persistence and online delivery; cross-node delivery uses the target node's Redis Stream.

[Explore the complete architecture →](docs/ARCHITECTURE.md)

## Core capabilities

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

## Quick start

Install Go 1.24.10, Docker Compose v2, `curl`, `jq`, and `openssl` first.

```bash
cp .env.example .env
# Fill every CHANGE_ME value; use RELAYIM_ENVIRONMENT=test for a local registration demo
make bootstrap
make compose-up
make health
make observability-health
make e2e
```

| Service | Default address |
|---|---|
| Gateway | <http://localhost:8080> |
| Prometheus | <http://localhost:9090> |
| Grafana | <http://localhost:3000> |
| MinIO Console | <http://localhost:9001> |
| Realtime A / B | `ws://localhost:8083/ws/chat` · `ws://localhost:8087/ws/chat` |

<details>
<summary>Configuration and shutdown details</summary>

Default addresses come from `.env.example` and the Compose port mappings. `make compose-down` stops the stack while preserving local volumes. `make compose-reset` deletes volumes owned by the current RelayIM Compose project and should only be used for an explicit data rebuild.

See [Configuration](docs/CONFIGURATION.md) for environment variables and [Operations](docs/OPERATIONS.md) for startup and recovery procedures.

</details>

## Observability preview

<table>
<tr>
<td width="50%"><img src="./docs/assets/grafana-system-overview.png" alt="RelayIM System Overview Grafana dashboard"><br><sub>System Overview</sub></td>
<td width="50%"><img src="./docs/assets/grafana-messaging-reliability.png" alt="RelayIM Messaging and Reliability Grafana dashboard"><br><sub>Messaging &amp; Reliability</sub></td>
</tr>
</table>

## Architecture

```mermaid
flowchart LR
    Client["Client"]

    subgraph Access["Access Layer"]
        Gateway["Gateway"]
        Realtime["Realtime A / B"]
    end

    subgraph Business["Business Services"]
        User["User API / RPC"]
        Offline["Offline"]
        RedPacket["RedPacket"]
        Worker["Message Worker"]
    end

    subgraph Messaging["Messaging Infrastructure"]
        Kafka[("Kafka")]
        Stream[("Redis Streams")]
    end

    subgraph Storage["Data and Storage"]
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
    Realtime -->|"Authorization"| User
    Realtime -->|"Publish message"| Kafka
    Realtime -->|"Route lease"| Redis
    Kafka -->|"Store Group"| Offline
    Kafka -->|"Route Group"| Worker
    Offline -->|"Persist"| MySQL
    Worker -->|"Online route"| Stream
    Worker -->|"Resolve route"| Redis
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
    Gateway -. "Service discovery" .-> Etcd
    Realtime -. "Node registration and discovery" .-> Etcd
```

| Component | Responsibility |
|---|---|
| Gateway | Validates sessions, injects trusted identity, and proxies HTTP traffic through etcd discovery. |
| User API / RPC | Owns authentication, profiles, friends, groups, sessions, and message authorization. |
| Realtime | Owns the WebSocket lifecycle, validates and publishes inbound messages to Kafka, and consumes the node-specific Redis Stream before enqueueing deliveries to active connections. |
| Message Worker | Consumes the Route group, resolves online routes, and appends work to target-node Redis Streams. |
| Offline | Consumes the Store group, persists messages and notifications, serves Pull/ACK/history, and maintains the Canal hot projection. |
| RedPacket | Owns send, claim, Outbox publication, settlement, replay, expiry, and refund workflows. |
| MySQL | Stores durable business facts and remains the source of truth. |
| Redis | Provides online routing, hot caches, and reliable Stream work queues. |
| Kafka | Decouples message ingress, persistence, and online delivery. |
| etcd | Provides service registration and discovery. |

See the [architecture documentation](docs/ARCHITECTURE.md) for complete service dependencies and data ownership.

## Highlight details

- **Multi-node realtime:** etcd discovery, Redis route leases, and dual Realtime nodes manage WebSocket connections. Each connection has one reader, one writer, a bounded queue, heartbeat deadlines, and conditional cleanup by `connectionId`.
- **Reliable message pipeline:** separate Kafka Store and Route consumer groups handle persistence and online delivery. Target nodes use Redis Stream Pending entries, ACK, and XAUTOCLAIM to recover unfinished work.
- **Offline synchronization:** every user-session pair owns an independent ACK cursor. A composite cursor merges recent Redis data with complete MySQL history without relying on read-and-delete behavior.
- **Asynchronous RedPacket consistency:** a MySQL local transaction and Transactional Outbox bind the debit to business records. Redis Lua, Streams, Kafka, unique constraints, durable replay, and expiry refunds complete settlement.
- **Observability and engineering evidence:** Prometheus scrapes 10 targets and Grafana provisions two RelayIM dashboards. Unit, contract, race, Compose, E2E, and recovery tests exercise the critical paths.

## Core message path

```mermaid
sequenceDiagram
    participant Sender as Sender
    participant RTA as Realtime A
    participant RPC as User RPC
    participant Kafka as Kafka
    participant Store as Store Consumer
    participant DB as MySQL
    participant Route as Route Consumer
    participant Stream as Redis Stream
    participant RTB as Realtime B
    participant Receiver as Receiver

    Sender->>RTA: Send message
    RTA->>RPC: Authentication and business validation
    RPC-->>RTA: Allowed
    RTA->>Kafka: Publish canonical event
    Kafka-->>RTA: Publish succeeds
    RTA-->>Sender: Return message ACK

    par Persistence path
        Kafka->>Store: Store Group consumes
        Store->>DB: Idempotent insert
    and Online delivery path
        Kafka->>Route: Route Group consumes
        Route->>Route: Resolve receiver's online route
        Route->>Stream: Append to target-node Stream
        Stream->>RTB: Consume Pending entry
        RTB->>RTB: Enqueue to writePump
        RTB->>Stream: ACK after successful enqueue
        RTB-->>Receiver: Send asynchronously
    end
```

1. Store and Route use independent consumer groups, allowing persistence and online delivery to proceed separately.
2. Redis Streams provide Pending entries, ACK, and XAUTOCLAIM for cross-node pending recovery. An entry is ACKed after successful enqueue to the target connection, not as a client delivery acknowledgement.
3. The system uses at-least-once processing. `messageId`, `clientMessageId`, and database unique constraints produce idempotent business effects.

## Three engineering challenges

### Reliable multi-node delivery

**Problem:** A Kafka consumer group gives each record to one consumer, while the receiver's WebSocket may live on another Realtime node.

**Approach:** The Route group resolves the Redis lease and appends to a target-node Stream. That node uses a consumer group, Pending entries, ACK, and XAUTOCLAIM.

**Outcome:** Routing no longer depends on local connection memory. Work is ACKed only after bounded-queue enqueue, and `messageId` absorbs delivery retries.

### Offline cursor and hot/cold merge

**Problem:** Read-and-delete can lose messages after a lost response, and a time-only cursor is unstable for same-millisecond rows and overlapping cache data.

**Approach:** Each user-session row stores a monotonic `lastAckMessageId`; Pull never advances it. `(createdTime, messageId)` pagination merges Redis and MySQL by `messageId`.

**Outcome:** Pull and ACK are retryable, Redis remains an acceleration layer, and MySQL supplies complete history and cache-failure fallback.

### Asynchronous RedPacket transactions and replay

**Problem:** Debit, cache initialization, Kafka publication, claim settlement, and refund span several systems and can fail independently.

**Approach:** Debit, ledger, packet, and Outbox commit in one MySQL transaction. Redis Lua claims atomically, Streams publish before ACK, and unique keys plus conditional transitions protect settlement and durable replay.

**Outcome:** The design avoids distributed transactions and Exactly Once claims. At-least-once work and idempotent barriers produce single-credit and single-refund business effects.

## Observability

```mermaid
flowchart LR
    Apps["RelayIM Services<br/>8 Metrics Endpoints"]
    KafkaExporter["Kafka Exporter"]
    RedisExporter["Redis Exporter"]
    Prometheus["Prometheus<br/>10 / 10 Targets"]
    Grafana["Grafana<br/>2 Dashboards"]

    Apps -->|"/metrics"| Prometheus
    KafkaExporter -->|"Kafka Lag"| Prometheus
    RedisExporter -->|"Redis Status"| Prometheus
    Prometheus --> Grafana
```

Grafana provisions `RelayIM / System Overview` and `RelayIM / Messaging and Reliability` at startup. Prometheus scrapes eight application endpoints plus the Kafka and Redis exporters, for 10 targets in total.

| Area | Signals |
|---|---|
| API / RPC | Request volume, error ratio, and latency distribution |
| Realtime | WebSocket connections, replacement, slow queues, and delivery latency |
| Message | Ingress, Kafka publication, storage, routing, delivery, and consumer results |
| Kafka / Redis | Consumer lag, Redis Stream Pending entries, and reclaim results |
| Offline / Canal | Pull, ACK, notifications, hot projection, and Canal processing |
| RedPacket | Create, claim, settlement, refund, Outbox, durable replay, and DLQ state |

Dashboard JSON, datasource provisioning, and Prometheus configuration are versioned under `deploy/observability/`; the screenshots above come from a real full-Compose run and observability smoke test.

## Five-minute interview demonstration

1. Copy `.env.example`, replace all `CHANGE_ME` values, start the full Compose stack, and run `make health`.
2. Run `make observability-health` and confirm that all 10 Prometheus targets are UP.
3. Create two users through Gateway, send and accept a friend request, and retain both tokens and the direct-chat `sessionId`.
4. Connect user A to Realtime A and user B to Realtime B. Send a message with a `clientMessageId`; verify the cross-node delivery and sender ACK.
5. Disconnect user B and send another message. Reconnect B, call `/api/offline/messages`, persist the response, and call `/api/offline/messages/ack`.
6. Create a group containing both users, call `/api/chat/redPacket/send`, and claim it from the second account through `/api/chat/redPacket/receive`.
7. Open Grafana and inspect WebSocket, Store/Route, Kafka lag, Redis Pending, Offline Pull/ACK, Outbox, and RedPacket settlement panels.
8. Run `make e2e` when an automated demonstration is preferred; it uses an isolated Compose project and removes it on completion.

## Testing and reliability evidence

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

| Verification | Coverage |
|---|---|
| Unit Test | Transactions, idempotency, authorization, cursors, and state machines |
| Race Test | WebSocket connection management and concurrent paths |
| Contract Test | 43 HTTP routes and 6 RPC methods |
| E2E | Registration, friends, messaging, offline sync, notifications, RedPacket, and failure recovery |
| Observability Smoke | 10 targets, dashboards, PromQL, and real message metric changes |

`make e2e` initializes an empty database, Kafka topics, and a MinIO bucket. It injects Kafka, Redis, MySQL, Canal, and service restarts, then checks idempotent effects, recovery paths, metrics, and log redaction.

### Failure boundaries

| Failure point | Visible behavior | Recovery path |
|---|---|---|
| Kafka publication | The client receives an explicit failure and consumers do not commit early | Retry the same event; Outbox or Stream work remains durable |
| Redis route or Stream | Readiness degrades and online delivery does not report silent success | Restore leases, reclaim Pending work, or use Offline sync |
| MySQL write | The consumer returns an error without committing the offset | Retry against unique keys after recovery |
| Canal projection | Hot cache may lag while MySQL history remains readable | Roll back, reconnect with backoff, and resume projection |
| Service shutdown | New work stops and bounded shutdown begins | Resume from Kafka, Streams, or Outbox after Compose restart |

Unit tests and the full E2E workflow cover these behaviors. See [Operations](docs/OPERATIONS.md) for the operational procedures.

## Project scale

| Item | Count |
|---|---:|
| HTTP routes | 43 |
| User RPC methods | 6 |
| Database tables | 19 |
| Realtime nodes | 2 |
| Prometheus targets | 10 |
| Grafana dashboards | 2 |

Contract tests, schema tests, Compose configuration, and the observability smoke test pin these values. They are not capacity or performance claims.

## Technology stack

| Category | Technology |
|---|---|
| Language | Go 1.24.10 |
| Framework | go-zero 1.9.2, gRPC 1.65.0 / zRPC |
| Realtime | Gorilla WebSocket 1.5.0 |
| Messaging | Kafka 3.9.2, Redis Streams on Redis 7.4.2 |
| Storage | MySQL 8.0.45, Redis 7.4.2, MinIO `RELEASE.2025-04-22T22-12-26Z` |
| Discovery | etcd 3.5.30 |
| CDC | Canal 1.1.8 |
| Observability | Prometheus 3.12.0, Grafana 13.1.0 |
| Delivery | Docker Compose v2 with pinned images |

See [Dependency Decisions](docs/DEPENDENCY_DECISIONS.md) for version selection and Go 1.24.10 compatibility notes.

## Repository layout

| Directory | Purpose |
|---|---|
| `api/` | go-zero HTTP API contract. |
| `cmd/` | Process entry points for Gateway, User, Realtime, workers, Offline, RedPacket, and migrations. |
| `common/` | Shared authentication, events, transactions, IDs, logging, metrics, and infrastructure clients. |
| `service/` | Domain and runtime implementations for User, Message, Realtime, Offline, and RedPacket. |
| `migrations/` | Checksum-verified, versioned MySQL migrations. |
| `deploy/` | Docker Compose, Prometheus, Grafana, and initialization configuration. |
| `scripts/` | Generation, Compose operations, E2E, and security-check scripts. |
| `tests/` | Contract, schema, Realtime, messaging, social, and observability integration tests. |
| `docs/` | Architecture, contracts, configuration, operations, troubleshooting, and design boundaries. |

## Documentation

| Document | Scope |
|---|---|
| [Architecture](docs/ARCHITECTURE.md) | Service boundaries, data ownership, and failure semantics |
| [Authentication](docs/AUTHENTICATION.md) | Tokens, sessions, trusted identity, and login limits |
| [API compatibility](docs/API_COMPATIBILITY.md) | HTTP routes and RPC contracts |
| [Event contracts](docs/EVENT_CONTRACTS.md) | Kafka events, versions, and consumer groups |
| [Offline](docs/OFFLINE.md) | Pull/ACK, cursors, hot/cold merge, and notifications |
| [RedPacket](docs/REDPACKET.md) | Outbox, claims, settlement, replay, and refunds |
| [Observability](docs/OBSERVABILITY.md) | Metrics, targets, dashboards, and PromQL |
| [Operations](docs/OPERATIONS.md) | Startup, shutdown, health, and recovery procedures |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | Failure diagnosis paths |
| [Limitations](docs/LIMITATIONS.md) | Current system boundaries |
| [Known issues](docs/KNOWN_ISSUES.md) | Known defects and remaining risks |

## Design boundaries

RelayIM-Go targets local reproducibility, learning, and interview demonstration. Infrastructure dependencies are single instances, while Realtime runs as dual nodes. The project does not claim production high availability, Exactly Once delivery, or measured capacity, and it does not include a frontend, audio/video, Agent features, or complete multi-device semantics. See [Limitations](docs/LIMITATIONS.md) and [Known issues](docs/KNOWN_ISSUES.md) for the detailed technical boundaries.
