<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/assets/relayim-header-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="./docs/assets/relayim-header-light.svg">
    <img alt="RelayIM-Go — Distributed Real-time Messaging Backend" src="./docs/assets/relayim-header-light.svg" width="100%">
  </picture>
</p>

<p align="center">
  <a href="./README.md">中文</a> ·
  <a href="./README_SHOWCASE.md">Illustrated guide (中文)</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#message-acknowledgements">Acknowledgements</a> ·
  <a href="#testing-and-reliability-evidence">Tests</a>
</p>

RelayIM-Go is a Go and go-zero messaging system with a responsive web client. People connected to different WebSocket nodes can exchange photos and files, reply in context and comment on a message. Groups support mentions and pinned announcements.

If the recipient goes offline, the storage consumer still saves the message. The client catches up from its last durable position on reconnect. The sender sees a read receipt only when the recipient has actually viewed the conversation through that position and the server has recorded the update.

## Screenshots

### Desktop group chat

![The local group demo with a shared trip plan, photos and a discussion](docs/assets/showcase/desktop/inbox.png)

*Local demo · Friends share coastal photos, comment on a shot and exchange the weekend itinerary.*

### Four generations of the mobile layout

![Four browser captures showing RelayIM from the first text chat to the current photo discussion with comments and bookmarks](docs/assets/relayim-chat-evolution.png)

[Dark mode](docs/assets/showcase/desktop/dark.png) · [Custom background](docs/assets/showcase/desktop/wallpaper.png) · [Two live accounts](#live-client-preview) · [22 desktop screenshots](docs/desktop-gallery.md) · [24 mobile screenshots](docs/mobile-gallery.md)

## Architecture preview

![One Kafka event reaches two consumers. Offline persists it in MySQL. Message Worker routes it to Realtime B through Redis Streams.](docs/assets/relayim-architecture.svg)

[Service architecture](docs/ARCHITECTURE.md) · [Message protocol](docs/MESSAGING.md) · [Attachments and revisions](docs/CHAT_TOOLS.md)

## Core capabilities

| Feature | How it works |
| --- | --- |
| Cross-node delivery | Realtime owns the socket and renews its lease. Message Worker routes work to the correct node's Redis Stream. |
| Offline recovery | The client pages by persistence order, deduplicates by message ID and confirms sync separately from reading. |
| Retry safety | The server reserves a stable sending identity. Redis limits duplicate work and MySQL enforces durable unique keys. |
| Chat tools | Quotes, one-level discussions, personal bookmarks, edits, recalls, mentions and group announcements. The authenticated API handles file transfers to private MinIO storage. |

## Quick start

### Try the client

From the repository root, run the following command with Node.js 22 or newer. No npm installation or backend is required.

```sh
RELAYIM_FRONTEND_PORT=3100 node frontend/server.mjs
```

Open the [local demo](http://localhost:3100/#demo). Click the comments under the photo or open the paired simulation with **双端演示**. Disconnect the main view with **模拟断线**, reply from the other side and reconnect with **重连并补收**. Refreshing resets the conversation. The example uses port 3100 because Grafana defaults to 3000.

### Build the client from source

Run these commands at the repository root with Node.js 22+ and npm. All packages come from the public npm registry. No private registry or component token is required.

```sh
npm ci --prefix frontend/client
npm run check --prefix frontend/client
npm run build --prefix frontend/client
node --test frontend/*.test.js
RELAYIM_FRONTEND_PORT=3100 node frontend/server.mjs
```

The integrated Arc Pro emoji picker is excluded from project-wide licensing. See the [Arc Pro notice](frontend/client/ARC-PRO.txt) and [third-party notices](frontend/THIRD_PARTY_NOTICES.txt).

### Connect two accounts

Use Go 1.24.10, Docker Compose v2, Make, `curl`, `jq` and `openssl`. Back up an existing installation and read the [migration notes](migrations/README.md) before upgrading. For a new local stack, create the environment file only if absent.

```sh
test -f .env || cp .env.example .env
```

Replace all `CHANGE_ME` values in `.env`. Set `RELAYIM_ENVIRONMENT=test` for local registration with the file-based verification sender. The default Compose delivery file is `.runtime/verification.delivery`. Outside test mode, configure a real provider. Keep local secrets and codes private.

```sh
make bootstrap
make compose-up
make health
make observability-health
```

Stop the standalone demo before starting the following two proxies in separate terminals. These commands assume the default Compose ports, avatar endpoint and allowed upstream Origin.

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

Open [A](http://localhost:3100/) and [B](http://localhost:3101/) with different accounts. Become friends, close B, send a file from A, then sign back in as B to download and comment on it. See the [web setup](frontend/README.md) for overrides.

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

## Live client preview

Two test accounts connected to separate Realtime nodes on a local stack. The recipient can comment on a photo, quote a meeting time and find a file after reconnecting.

| Photo discussion | Files after reconnect | Group mention |
| --- | --- | --- |
| ![Thread on the original photo](docs/assets/showcase/mobile/direct.png) | ![Photo and file delivered after reconnecting](docs/assets/showcase/mobile/offline.png) | ![Unread mention in the group](docs/assets/showcase/mobile/mentioned.png) |

[Desktop conversation](docs/assets/relayim-ui-direct.png) · [Group announcement](docs/assets/relayim-ui-group.png)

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
    MySQL --> Canal
    Canal --> Redis
    Gateway -. "Service discovery" .-> Etcd
    Realtime -. "Node registration and discovery" .-> Etcd
```

| Component | Responsibility |
|---|---|
| Gateway | Validates sessions, injects trusted identity, and proxies HTTP traffic through etcd discovery. |
| User API / RPC | Handles authentication, relationships, groups, message authorization, identity reservation, revisions and attachments. |
| Realtime | Owns the WebSocket lifecycle, validates and publishes inbound messages to Kafka, and consumes the node-specific Redis Stream before enqueueing deliveries to active connections. |
| Message Worker | Consumes the Route group, resolves online routes, and appends work to target-node Redis Streams. |
| Offline | Consumes the Store group, persists messages and notifications, serves Pull/ACK/history, and maintains the Canal hot projection. |
| MySQL | Stores messages, versions, membership, identities and cursors. |
| MinIO | Holds private avatars and chat attachment bytes. |
| Redis | Provides online routing, hot caches, and reliable Stream work queues. |
| Kafka | Decouples message ingress, persistence, and online delivery. |
| etcd | Provides service registration and discovery. |

See the [architecture documentation](docs/ARCHITECTURE.md) for complete service dependencies and data ownership.

## Highlight details

- **Multi-node realtime:** etcd discovery, Redis route leases, and dual Realtime nodes manage WebSocket connections. Each connection has one reader, one writer, a bounded queue, heartbeat deadlines, and conditional cleanup by `connectionId`.
- **Reliable message pipeline:** separate Kafka Store and Route consumer groups handle persistence and online delivery. Target nodes use Redis Stream Pending entries, ACK, and XAUTOCLAIM to recover unfinished work.
- **Offline synchronization:** every user-session pair owns an independent ACK cursor. A composite cursor merges recent Redis data with complete MySQL history without relying on read-and-delete behavior.
- **Observability and engineering evidence:** Prometheus scrapes 9 targets and Grafana provisions two RelayIM dashboards. See [local validation](docs/RELEASE_FREEZE.md) for tested paths and exclusions.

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
    RTA->>RPC: Validate sender and reserve identity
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
2. Redis Streams provide consumer groups and XAUTOCLAIM for recovery. The node normally acknowledges its stream entry after enqueueing it. The recipient sends a separate delivery receipt.
3. The system uses at-least-once processing. `messageId`, `clientMessageId`, and database unique constraints produce idempotent business effects.

## Message acknowledgements

| Signal | What it establishes |
| --- | --- |
| SendAck | The service accepted the message. First publication requires broker acknowledgement. |
| Stream XACK | The target node finished handling the queue item. In the normal online path it enqueued the message. A stale connection can also terminate the work. |
| DeliverAck | A direct-chat recipient client acknowledged receipt. |
| ReadAck | A member confirmed a validated reading position in a direct or group conversation. |
| Offline ACK | The client saved the synchronized page locally. |

A group tracks each member's own reading position. It does not broadcast per-member receipts. [Protocol details](docs/MESSAGING.md#message-ack-semantics)

## Three engineering challenges

### Reliable multi-node delivery

The receiving socket can be on any node. The Route consumer resolves a Redis lease and appends to that node's stream. The node checks the connection identity before enqueueing. Another consumer can reclaim abandoned work. Before writing a dead letter, Redis verifies the current pending owner so that a late consumer cannot remove its successor's work.

[Routing](service/message/router.go) · [Delivery consumer](service/realtime/delivery_stream.go) · [Handoff tests](service/realtime/delivery_stream_test.go)

### Sync order and reading order

History and read positions use `(created_time, message_id)`. Offline sync follows `offline_sequence`, which tracks persistence order even when a smaller ID arrives later. Pull leaves the cursor unchanged. On acknowledgement the server resolves `lastAckMessageId` into the matching sequence and advances `last_ack_offline_sequence` monotonically. The numeric message ID can decrease.

[Sync contract](docs/OFFLINE.md) · [Storage implementation](service/offline/model.go)

### Retry identity and private files

When a sender misses SendAck, it retries with the same `clientMessageId`. User RPC restores the canonical event for that sender and key. An upload becomes downloadable only when the Store transaction binds it to a published message. If online routing wins the race, the client briefly backs off before fetching it again. Recall blocks subsequent downloads. Previously downloaded copies remain on the recipient's device.

[Identity reservation](service/message/identity.go) · [File handlers](service/user/chat/files.go) · [Two-browser test](scripts/browser-chat.mjs)

## Observability

Compose configures **9 Prometheus targets** and **2 Grafana dashboards**. Run `make observability-health` against a running stack to check current availability.

Coverage includes:

- HTTP / RPC traffic, errors, and latency
- Active WebSocket connections
- Message acceptance, independent Store and Route consumers, then online delivery from the target node
- Kafka consumer lag
- Redis Stream pending / claim state
- Offline Pull / ACK
- Outbox / DLQ

Dashboards:

- `RelayIM / System Overview`
- `RelayIM / Messaging and Reliability`

See [Observability](docs/OBSERVABILITY.md) for metrics, PromQL, dashboards, and observability smoke validation.

## Two-account walkthrough

1. Follow [Quick start](#quick-start) to bring up a test stack and two web clients.
2. Run `make observability-health` and confirm that all 9 Prometheus targets are UP.
3. Create two users through Gateway, send and accept a friend request, and retain both tokens and the direct-chat `sessionId`.
4. Connect user A to Realtime A and user B to Realtime B. Send a message with a `clientMessageId`. Verify the cross-node delivery and sender ACK.
5. Disconnect user B and send another message. Reconnect B, call `/api/offline/messages`, persist the response, and call `/api/offline/messages/ack`.
6. Open Grafana and inspect WebSocket, Store/Route, Kafka lag, Redis Pending, Offline Pull/ACK, and Outbox panels.
7. Upload a file with B offline. Sign back in as B, verify the bytes, save the message and comment on it. Check that a recall blocks new downloads. Try a mention and a pinned announcement in a group.
8. Run `make e2e` to automate the exercise. It uses an isolated Compose project and removes it on completion.

## Testing and reliability evidence

[Local validation](docs/RELEASE_FREEZE.md) separates unit tests, native service integration and browser coverage. The complete Compose failure drill and remote CI were not run for that snapshot. Tests requiring external services can skip when those services are absent.

<p align="center">
  <code>Unit</code> · <code>Contract</code> · <code>Race</code> · <code>E2E</code> · <code>Fault Recovery</code>
</p>

```bash
GOTOOLCHAIN=local go test ./...
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go test -race ./...
node --test frontend/*.test.js
```

| Verification | Coverage |
|---|---|
| Unit Test | Transactions, idempotency, authorization, cursors, and state machines |
| Race Test | WebSocket connection management and concurrent paths |
| Contract Test | [49 HTTP routes and 7 User RPC methods](tests/contracts/contracts_test.go) |
| E2E | Registration, friends, messaging, offline sync, notifications and failure recovery |
| Observability Smoke | 9 targets, dashboards, PromQL, and real message metric changes |

`make e2e` initializes an empty database, Kafka topics, and a MinIO bucket. It injects Kafka, Redis, MySQL, Canal, and service restarts, then checks idempotent effects, recovery paths, metrics, and log redaction.

`make observability-smoke` creates test users and checks metrics against an active local test stack. The separate full E2E script expects Node.js 22+, Playwright and Chromium. Install these browser test dependencies outside the repository.

```sh
npm install --prefix /tmp/relayim-browser playwright@1.56.1 --no-audit --no-fund
/tmp/relayim-browser/node_modules/.bin/playwright install chromium
export RELAYIM_PLAYWRIGHT_MODULE=/tmp/relayim-browser/node_modules/playwright/index.mjs
make e2e
```

If ports are in use, set `RELAYIM_E2E_PORT_OFFSET=10000` for `make e2e`.

### Failure boundaries

| Failure point | Visible behavior | Recovery path |
|---|---|---|
| Kafka publication | The client receives an explicit failure and consumers do not commit early | Retry the same event. Outbox or Stream work remains durable |
| Redis route or Stream | Readiness degrades and online delivery does not report silent success | Restore leases, reclaim Pending work, or use Offline sync |
| MySQL write | The consumer returns an error without committing the offset | Retry against unique keys after recovery |
| Canal projection | Hot cache may lag while MySQL history remains readable | Roll back, reconnect with backoff, and resume projection |
| Service shutdown | New work stops and bounded shutdown begins | Resume from Kafka, Streams, or Outbox after Compose restart |

These are the intended recovery paths. See the [failure drill](scripts/e2e_full.sh) and [recorded validation](docs/RELEASE_FREEZE.md) for scope. See [Operations](docs/OPERATIONS.md) for the operational procedures.

## Project scale

| Item | Count |
|---|---:|
| Gateway HTTP routes | 49 (38 User, 11 Offline) |
| User RPC methods | 7 |
| Versioned migrations | 11 |
| Realtime nodes | 2 |
| Prometheus targets | 9 |
| Grafana dashboards | 2 |

These values describe the [route scope](tests/contracts/generated_runtime_test.go), [migration set](tests/schema/schema_test.go), [Compose stack](deploy/compose/docker-compose.yml) and [scrape configuration](deploy/observability/prometheus/prometheus.yml).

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
| `frontend/` | Web chat, IndexedDB, sync recovery and development proxy. |
| `api/` | go-zero HTTP API contract. |
| `cmd/` | Process entry points for Gateway, User, Realtime, workers, Offline, and migrations. |
| `common/` | Shared authentication, events, transactions, IDs, logging, metrics, and infrastructure clients. |
| `service/` | Domain and runtime implementations for User, Message, Realtime, and Offline. |
| `migrations/` | Checksum-verified, versioned MySQL migrations. |
| `deploy/` | Docker Compose, Prometheus, Grafana, and initialization configuration. |
| `scripts/` | Generation, Compose operations, E2E, and security-check scripts. |
| `tests/` | Contract, schema, Realtime, messaging, social, and observability integration tests. |
| `docs/` | Architecture, contracts, configuration, operations, troubleshooting, and design boundaries. |

## Documentation

| Document | Scope |
|---|---|
| [Illustrated guide](README_SHOWCASE.md) | Live conversations, diagrams and walkthroughs in Chinese |
| [Acceptance notes](docs/RELEASE_FREEZE.md) | Test results and exclusions |
| [Architecture](docs/ARCHITECTURE.md) | Service boundaries, data ownership, and failure semantics |
| [Authentication](docs/AUTHENTICATION.md) | Tokens, sessions, trusted identity, and login limits |
| [API compatibility](docs/API_COMPATIBILITY.md) | HTTP routes and RPC contracts |
| [Event contracts](docs/EVENT_CONTRACTS.md) | Kafka events, versions, and consumer groups |
| [Offline](docs/OFFLINE.md) | Pull/ACK, cursors, hot/cold merge, and notifications |
| [Observability](docs/OBSERVABILITY.md) | Metrics, targets, dashboards, and PromQL |
| [Operations](docs/OPERATIONS.md) | Startup, shutdown, health, and recovery procedures |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | Failure diagnosis paths |
| [Limitations](docs/LIMITATIONS.md) | Current system boundaries |
| [Known issues](docs/KNOWN_ISSUES.md) | Known defects and remaining risks |

## Design boundaries

RelayIM-Go targets local reproducibility, learning, and interview demonstration. Infrastructure dependencies are single instances, while Realtime runs as dual nodes. A lightweight web client is included, with startup instructions in [Frontend](frontend/README.md). Retired RedPacket services and routes remain removed. Applied migrations and historical data are preserved. See [Limitations](docs/LIMITATIONS.md) and [Known issues](docs/KNOWN_ISSUES.md) for supported scope and validation boundaries.
