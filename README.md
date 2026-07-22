# RelayIM-Go

RelayIM-Go is a Go 1.24.10 rebuild of an instant-messaging backend. It preserves
the 42 non-AI HTTP routes and six User RPC methods of the studied baseline,
adds an Offline ACK route, and replaces unsafe identity, delivery, cursor, and
money-flow behavior with explicit failure and idempotency boundaries. It is a
reproducible local-development and interview-demonstration system, not a claim
of production high availability or Kafka Exactly Once delivery.

## Features

- bcrypt authentication, signed short-lived access tokens, rotating refresh
  sessions, verification limits, and trusted Gateway identity;
- directed friends, unique single sessions, group roles, and batched User RPC;
- authenticated WebSocket lifecycle with a single writer and leased routes;
- one versioned Kafka message event, independent Store/Route groups, and
  per-node Redis Stream delivery;
- durable Offline persistence, seven-day hot cache, composite history cursor,
  monotonic ACK, notifications, and Canal projection;
- integer-cent RedPacket send, Outbox publication, Stream claim relay,
  idempotent settlement, expiration processing, and reaper recovery;
- Prometheus metrics for every process, real Kafka/Redis exporter data, and two
  automatically provisioned Grafana dashboards.

AI, Eino, LLM, MCP, RAG, PgVector, moments, and unrelated product additions are
intentionally outside scope.

## Technology stack

Go 1.24.10, go-zero/sqlx, MySQL 8.0, Redis 7.4, Kafka 3.9, etcd 3.5,
MinIO, Canal 1.1, Prometheus 3.12, Grafana 13.1, Gorilla WebSocket,
protobuf/gRPC, Docker Compose, and pinned generation tools. Exact versions and rationale are in
[dependency decisions](docs/DEPENDENCY_DECISIONS.md).

## Architecture

```mermaid
flowchart LR
  C["Client"] --> G["Gateway"]
  G --> U["User API"]
  G --> O["Offline API"]
  G --> R["RedPacket API"]
  C --> W["Realtime A/B"]
  W --> UR["User RPC"]
  W --> K["Kafka"]
  K --> M["Message worker"]
  M --> DB["MySQL"]
  M --> RS["Redis node streams"]
  RS --> W
  DB --> CA["Canal"]
  CA --> HC["Redis hot cache"]
  R --> OB["Transactional outbox"]
  OB --> K
```

## Service responsibilities

Gateway authenticates and signs internal identity. User API/RPC owns accounts,
social state, sessions, roles, and message authorization. Realtime owns WS
connections and client acceptance. Message Worker stores and routes canonical
events. Offline owns sync, history, notifications, and cache projection.
RedPacket owns monetary state machines. MySQL is durable business truth; Redis
holds bounded leases, caches, and recoverable Streams.

## Message path

A client message is authenticated and authorized, assigned server IDs, encoded
once as `relayim.message.accepted` v1, and published to `message-topic` keyed by
session ID. Store and Route consumer groups process independently. Route
delivery uses a node-specific Redis Stream and is ACKed only after enqueueing to
the connection write pump. Delivery is at-least-once; database and client IDs
absorb retries.

## Offline and ACK

Offline reads start after the server-owned `last_ack_message_id`; pulls never
advance it. `POST /api/offline/messages/ack` advances a session cursor
monotonically after ownership and message validation. History uses
`(created_time,message_id)`. The old `unreadOfflineCount` input is deprecated
and never authoritative. See [Offline](docs/OFFLINE.md).

## RedPacket reliability

All amounts are signed 64-bit integer cents. Send debits, ledger, packet, and
Outbox state in one local transaction. Claim Lua records work in a Redis Stream
before returning; Kafka acceptance precedes Stream ACK. Unique settlement and
ledger keys prevent duplicate credit, while expiration uses processing state,
ownership locks, and a reaper. See [RedPacket](docs/REDPACKET.md).

## Quick start

```bash
cp .env.example .env
# Replace every CHANGE_ME value.
make bootstrap
make compose-up
make health
make observability-health
make observability-smoke
make e2e
make compose-down
```

`make compose-reset` warns before deleting only this Compose project's local
volumes. Never use the example secrets in a hosted environment.

## Requirements

- Go 1.24.10 with `GOTOOLCHAIN=local`;
- Docker with Compose v2;
- macOS arm64 or Linux amd64/arm64;
- `curl`, `openssl`, and standard POSIX shell utilities.

## Configuration

Public names and validation rules are documented in
[configuration](docs/CONFIGURATION.md). `.env.example` contains placeholders;
private `.env` files are ignored. Production-mode processes fail when required
secrets or advertise addresses are absent or unsafe.

## Make commands

| Command | Purpose |
|---|---|
| `make generate` | Install pinned tools and regenerate contracts/models |
| `make test` / `make test-race` / `make vet` | Go verification |
| `make compose-config` | Validate the resolved Compose model |
| `make compose-up` / `make health` / `make compose-down` | Operate the stack |
| `make compose-reset` | Remove only RelayIM local volumes after warning |
| `make e2e` | Fresh-start full-system and fault-recovery workflow |
| `make observability-up` / `make observability-health` / `make observability-smoke` / `make observability-down` | Operate and verify Prometheus/Grafana |

## API and RPC contracts

See [API compatibility](docs/API_COMPATIBILITY.md),
[User RPC](docs/USER_RPC.md), [data dictionary](docs/DATA_DICTIONARY.md), and
[event contracts](docs/EVENT_CONTRACTS.md). Automated tests freeze exactly 43
HTTP routes, zero AI routes, six RPC methods, and thirteen migration tables.

## Testing

```bash
GOTOOLCHAIN=local go test ./...
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go test -race ./...
./scripts/check-no-secrets.sh
```

Tests cover transactions, identity and authorization, connection races,
idempotency, cursor semantics, consumer ACK ordering, and money invariants.

## End-to-end verification

`make e2e` creates a uniquely named isolated Compose project, initializes an
empty database/topics/bucket, runs auth/social/dual-node realtime/message/
offline/notification/RedPacket flows, injects dependency and process failures,
checks recovery, observability metrics/dashboards, and safe logs, and cleans up.
It uses temporary high host ports and bounded waits. See
[observability](docs/OBSERVABILITY.md) for metric semantics and diagnosis.

## Fault recovery

Kafka publication failures remain explicit or retryable; Redis Stream Pending
entries are reclaimed; MySQL constraints absorb duplicate effects; Canal
reconnects and resumes projection; RedPacket Outbox, processing sets, and
reaper preserve unfinished work. Operator procedures are in
[operations](docs/OPERATIONS.md) and [troubleshooting](docs/TROUBLESHOOTING.md).

## Repository layout

| Path | Content |
|---|---|
| `api/`, `rpc/` | source contracts |
| `cmd/` | RelayIM process entry points |
| `common/` | shared auth, events, transactions, IDs, logging, infrastructure |
| `service/` | User, Realtime, Message, Offline, RedPacket implementations |
| `migrations/` | checksum-verified versioned SQL |
| `deploy/` | pinned Docker/Compose and initialization |
| `scripts/`, `tests/` | generation, operations, integration and contract tests |
| `docs/` | architecture, contracts, runbooks, audits, and limitations |

## Design tradeoffs

RelayIM chooses local transactions plus idempotent at-least-once boundaries,
central key/topic builders, explicit errors, bounded work, and monotonic cursors.
It does not introduce distributed transactions, global Exactly Once claims, a
central Snowflake allocator, multi-device WS semantics, or speculative tables.

## Known limitations

The included topology is single-node infrastructure with two Realtime nodes;
it lacks production redundancy, TLS termination, managed secrets, backups,
alert delivery, and capacity evidence. The included Prometheus/Grafana stack is
a local operational baseline, not a production monitoring or SLO claim. Redis
Cluster behavior and external credential rotation are not supplied. See
[limitations](docs/LIMITATIONS.md) and
[known issues](docs/KNOWN_ISSUES.md).

## Security

Never commit `.env`, tokens, verification codes, presigned URLs, credentials,
runtime data, reference archives, or course materials. Containers run nonroot;
logs and DLQs retain safe classifications/digests rather than secrets or poison
payloads. Rotate any credentials previously exposed by the reference project's
owner. Review [authentication](docs/AUTHENTICATION.md),
[release checklist](docs/RELEASE_CHECKLIST.md).
