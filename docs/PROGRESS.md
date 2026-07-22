# RelayIM-Go Progress

## Milestone status

| Phase | Status | Summary |
|---:|---|---|
| 0 — Audit and baseline | Complete | Reference inventory, compatibility matrix, issue register, architecture, rewrite map, dependency decisions |
| 1 — Repository/shared foundation | Complete | Go 1.24.10 module, shared infrastructure, migrations, pinned foundation Compose, tests |
| 2 — Schema/API/RPC contracts | Complete | MySQL 8.0 schema, 42+ACK HTTP routes, six User RPCs, generated boundaries, Model contracts, and tests |
| 3 — User auth and Gateway | Complete | 13 User routes, bcrypt/JWT/rotating sessions, Gateway auth/discovery/proxy, verification provider, and MinIO avatar boundary |
| 4 — Friends/groups/sessions/User RPC | Complete | 17 social routes, directed friend state, unique single sessions, group roles/batches, six runtime RPCs |
| 5 — Realtime WS lifecycle | Complete | Authenticated `/ws/chat`, single-writer connections, replacement safety, Ping/Pong, Redis/etcd leases |
| 6 — Canonical messages/multi-node routing | Complete | One canonical Kafka event, independent Store/Route groups, per-node Redis Streams, retry/idempotency/DLQ |
| 7 — Offline/Canal/hot-cold/ACK | Complete | Supervised Offline, Canal projection, seven-day cache, composite history, monotonic ACK, notifications |
| 8 — Reliable RedPacket | Complete | Transactional send/Outbox, atomic claim Stream, idempotent settlement, processing/Reaper refund |
| 9 — Deployment/E2E | Complete | Pinned full Compose, initialization, dual-node operation, empty-state E2E and fault recovery |
| 10 — Final audit/release docs | Complete | Exact contracts, static/concurrency/performance/security audit, full matrix, public documentation and release decision |

## Phase 0 — Audit and baseline

### Completed

- Located the reference archive root and extracted it under ignored `.reference/`.
- Confirmed the target repository's Git remote and selected module path `github.com/jiawei-wang-dev/relayim-go` for phase 1.
- Audited `go.mod`, all seven `package main` entry points, four `.api` files, `user.proto`, all eleven `.sql` files, seven YAML files, consumers, scheduler, WebSocket, token, Offline, Canal, group-query, and RedPacket critical paths.
- Extracted the study DOCX content and cross-checked its 60-page original Word layout. The local headless LibreOffice audit emitted 50 PNG pages because missing/substituted Chinese fonts changed pagination; the stale DOCX metadata reports `Pages=1`, so neither metadata nor local render count is treated as authoritative.
- Inventoried 44 HTTP routes (42 in scope, 2 excluded AI), six RPCs, eleven tables, Redis state, twelve Kafka topic names, five service-facing entry points plus Gateway/User RPC, all consumers, and the scheduler.
- Confirmed the Offline startup gap, Kafka ghost/mismatched topics, auth/WS vulnerabilities, message routing/durability defects, RedPacket loss windows, and missing deployment/test baseline.
- Tested the reference dependency graph in an isolated copy with the local Go 1.24.10 toolchain and recorded the incompatible pins.
- Added `.reference/`, ZIP, and DOCX exclusions to `.gitignore`.
- Created all seven required phase-0 documents. No business code or Go module was added.

### Phase-0 documents

- `docs/REFERENCE_INVENTORY.md`
- `docs/FUNCTIONAL_COMPATIBILITY.md`
- `docs/KNOWN_ISSUES.md`
- `docs/ARCHITECTURE.md`
- `docs/MIGRATION_MAP.md`
- `docs/DEPENDENCY_DECISIONS.md`
- `docs/PROGRESS.md`

### Verification summary

| Check | Result |
|---|---|
| Reference archive listing/extraction | Pass: root identified; 239 files |
| Contract counts | Pass: 44 HTTP routes, 6 RPC methods, 11 SQL tables |
| Reference tests | None exist (`find ... -name '*_test.go'` returned zero files) |
| Go target toolchain | Pass: local `go1.24.10 darwin/arm64` |
| Reference graph on Go 1.24.10 | Expected incompatibility confirmed; see dependency decisions |
| Target `go test ./...` / `go vet ./...` | Executed with `GO111MODULE=off`; both report “matched no packages” because phase 0 forbids the phase-1 `go.mod` and contains no Go code. Classified N/A, not a test failure. |
| Documentation link/content audit | Pass before commit |
| `git diff --check` | Pass before commit |
| Reference/source material staged | Must remain absent from staged set |

### Open risks carried forward

- A full Go 1.24.10-compatible dependency graph still needs to be resolved and compiled in phase 1.
- Internal etcd key names in the migration map are provisional until phase-1 configuration is implemented.
- Exact Kafka event schemas/topic names are frozen only when the phase-6 and phase-8 implementations/tests exist.
- Exposed reference credentials must be treated as compromised and rotated by their owner; RelayIM-Go will not copy them.
- Docker image versions remain intentionally undecided until phase-9 compatibility testing.

### Commit

- Commits: `668b9db`, followed by cleanup commit `1bc4cd6`

## Phase 1 — Repository and shared foundation

### Completed

- Initialized `github.com/jiawei-wang-dev/relayim-go` at `go 1.24.10` from a new minimal dependency graph.
- Added typed response/error primitives and an HTTP-only panic recovery boundary; business callbacks return explicit errors.
- Added transaction context reuse with commit, rollback, and nested-session tests.
- Added validated Snowflake worker/datacenter identity and cross-node collision tests.
- Added synchronous Kafka pushers with explicit startup, publish, close, and partial-construction failure handling.
- Added etcd lease registration, keepalive monitoring, unregister/revoke, graceful close, and initialization-failure handling.
- Added fail-fast environment configuration, structured secret-redacting logs, and liveness/readiness response conventions.
- Added checksum-verified versioned MySQL migrations and an advisory-lock migration command. The first migration creates infrastructure metadata only.
- Added pinned MySQL/Kafka/etcd Compose services, `.env.example`, Make targets, a public-repository safety check, and reusable test assertions.
- Kept all User, Gateway, WebSocket, message, Offline, RedPacket, AI, Eino, LLM, MCP, RAG, and vector-database implementation out of scope.

### Verification summary

| Check | Result |
|---|---|
| Local toolchain | Pass: `go1.24.10 darwin/arm64` |
| `go mod tidy` / `go mod verify` | Pass with `GOTOOLCHAIN=local` |
| `go test ./...` | Pass, including all required phase-1 failure and lifecycle cases |
| `go vet ./...` | Pass with `GOTOOLCHAIN=local` |
| Compose model | Pass with `.env.example`; all images use fixed tags |
| Public-repository safety check | Pass: no reference/course archives, private env files, or credential patterns |
| `git diff --check` | Pass before commit |

### Risks carried forward

- Snowflake node pairs are validated locally but still require an operationally unique assignment per concurrent deployment; no central allocator is introduced.
- Kafka and etcd lifecycle behavior is unit-tested with injected failures. Live dependency integration and restart/partition tests belong to phase 9.
- MySQL DDL can commit implicitly, so every migration must remain repeatable and checksum-stable; business schemas begin in phase 2.
- The dependency graph must be re-audited whenever later phases add authentication, Redis, WebSocket, Canal, MinIO, or contract tooling.

### Commit

- Planned message: `chore: bootstrap go-zero services and shared infrastructure`

## Phase 2 — Schema, API, RPC, and Model contracts

### Implemented

- Added an ordered MySQL domain migration for all 11 compatibility tables plus
  `outbox_event` and `dead_letter_event`; no speculative `consumer_dedup` table.
- Added message idempotency, stable history cursor, monotonic ACK, corrected
  balance-ledger indexes, friend-application concurrency, conditional RedPacket,
  Outbox scheduling, and redacted dead-letter schema boundaries.
- Preserved the 42 non-AI HTTP method/path contracts and added the Offline ACK
  route. Legacy identity fields remain present but are documented as untrusted.
- Preserved the `user.UserRpc` wire service, six methods, and existing field
  numbers. Generated server methods return gRPC `Unimplemented`.
- Added fixed goctl/protoc generation, RelayIM templates with explicit
  unimplemented errors, deterministic migration-driven Model generation, and
  transaction-aware custom Model queries.
- Added schema, API compatibility, and generation documentation plus static,
  descriptor, Model, and MySQL integration tests.

### Verification status

| Check | Result |
|---|---|
| HTTP/RPC contract tests | Pass: 43 RelayIM routes (42 preserved + ACK), zero AI routes, six RPC methods |
| Static schema tests | Pass: order, 13 tables, required columns/indexes, no floating money |
| Model tests | Pass: transaction-backed monotonic ACK and safe Outbox/dead-letter boundaries |
| Generation repeatability | Pass: second `make generate` produced identical SHA-256 file set |
| MySQL 8.0 integration | Pass on pinned `mysql:8.0.45`: empty initialization, repeat run, 13 tables, columns/indexes, unique/check constraints, and monotonic ACK |
| `go mod tidy` / `go mod verify` | Pass with `GOTOOLCHAIN=local` |
| `go test ./...` / `go vet ./...` | Pass with `GOTOOLCHAIN=local`; live MySQL test also passed explicitly |
| Generation repeatability / diff | Pass; regeneration leaves staged contract/generated files unchanged |
| Public-repository safety / brand scan | Pass; no reference/course/archive/private-env material, credential match, or source/config legacy-brand residue |
| `git diff --check` | Pass before commit |

### Remaining phase-2 risks

- HTTP generation is a contract-only combined boundary; later business phases
  wire the preserved route groups into their owning User, Offline, and
  RedPacket service processes.
- A declared constraint or RPC does not close its later authorization,
  persistence, messaging, Offline, or money-flow issue.
- Future schema changes require new forward migrations; applied checksums are
  immutable and the destructive down migration is disposable-environment only.

### Commit

- `feat(schema): rebuild database api and rpc contracts`

## Phase 3 — User authentication, Gateway, and MinIO

### Implemented

- Implemented all 13 preserved `/api/user` routes without starting later-phase
  business behavior.
- Added bcrypt, transactional user/zero-balance registration, signed Access
  Tokens, random one-time Refresh Tokens, atomic Redis rotation/revocation,
  replay rejection, idempotent logout, and password-change session revocation.
- Added purpose-separated random verification codes with hashed Redis values,
  expiry, throttling, attempt limits, one-time consume, and a replaceable HTTPS
  provider. Codes and tokens are never logged.
- Added Gateway whitelist/authentication, signed internal identity, client
  identity-header removal, CORS allowlist, etcd discovery, bounded proxying,
  explicit 502/503 responses, health endpoints, and graceful shutdown.
- Added stable Realtime discovery selection and MinIO presigned uploads with
  server-owned keys, type/size/TTL limits, and same-user avatar validation.
- Added pinned Redis/MinIO Compose dependencies, public configuration examples,
  startup validation, service commands, and layered regression tests.

### Risks carried forward

- Production HMAC/JWT secret rotation needs an explicit multi-key rollout.
- Verification-provider delivery retries and observability are deployment work.
- Authenticated WebSocket handshakes and leased online-user routes remain phases
  5 and 6; the complete deployment topology remains phase 9.

### Verification

- `gofmt`, deterministic `make generate`, local-toolchain `go mod tidy` and
  `go mod verify` pass.
- `go test ./...`, `go vet ./...`, and the required common/Gateway/User race
  suite pass on Go 1.24.10.
- `scripts/e2e_phase3.sh` passes against fresh pinned MySQL, Redis, etcd, and
  MinIO containers: migration, registration, login, signed Gateway forwarding,
  spoof rejection, refresh rotation/replay rejection, logout revocation,
  balance, avatar presign, graceful shutdown, log scan, and automatic cleanup.
- Credential/reference/archive scans and `git diff --check` pass.

## Phase 4 — Friends, groups, sessions, and User RPC

### Implemented

- Routed all ten Contact and seven Group endpoints through authenticated User
  API; legacy identity fields cannot override the signed Gateway actor.
- Added conditional/idempotent friend applications, one-transaction acceptance,
  directed delete/block/unblock semantics, Redis validation cache and explicit
  two-direction invalidation.
- Added migration 3 with an ordered pair primary key and unique session key, so
  concurrent or repeated acceptance produces one effective single session and
  two active `user_session` rows.
- Added owner/admin/member group authorization, transactional create/invite/
  kick/exit, batch member/profile lookup, and grouped user-list assembly without
  per-group queries.
- Added the real `relayim-user-rpc` zrpc process implementing all six preserved
  methods with stable validation denials and non-leaking dependency errors.
- Added social/RPC docs, public configuration, Make targets, schema assertions,
  transaction/query-count/RPC tests, and `scripts/e2e_phase4.sh`.

### Verification

- Unit/model tests prove acceptance commit, rollback, idempotent session reuse,
  cache invalidation, role/identity denial, and one-query batch assembly.
- The fresh pinned MySQL/Redis/etcd/MinIO E2E registers three users, accepts a
  friend twice, verifies one pair/two memberships/one notification, exercises
  group authorization and membership, invokes all six RPCs, and checks clean
  shutdown plus secret-safe logs.
- `make generate` repeatability, local-toolchain tidy/verify/test/vet/race,
  migration integration, public-repository scan, and diff checks are phase-gate
  requirements recorded at commit time.

### Risks carried forward

- Durable social notifications are written now; phase 7 starts their consumer
  and read APIs. Online notification delivery begins with the message pipeline.
- Runtime User RPC is separate from regeneration-only goctl contract output;
  generation remains deterministic and cannot overwrite the runtime server.
- Full multi-service Compose packaging remains phase 9.

## Phase 5 — Realtime WebSocket lifecycle

### Implemented

- Added the `relayim-realtime` service, fail-fast configuration, health/readiness,
  signal-driven bounded shutdown, and leased etcd registration whose value is
  the public WS URL.
- Added `/ws/chat` JWT plus Redis-session authentication, exact Origin checking,
  default-disabled query token compatibility, and server-owned sender identity.
- Added ChannelManager single-login replacement, immutable connection IDs,
  compare-delete cleanup, one read pump, one write pump, bounded send queues,
  protocol Ping/Pong deadlines, and slow-client disconnect.
- Added Redis Hash route leases with TTL and Lua compare-renew/delete, real User
  RPC permission validation, server message IDs/timestamps, and an explicit
  unavailable production publisher boundary until phase 6.
- Added unit/race tests and `scripts/e2e_phase5.sh` for live auth, Origin,
  replacement, route ownership, single/group validation, no-fake-success,
  dependency failures, RPC timeout, protocol Ping/Pong and Pong timeout,
  oversized frames, discovery URI, and graceful cleanup without leaked pumps.

### Verification

- Deterministic generation, Go 1.24 local-toolchain tidy/verify, full test/vet,
  scoped race, diff, reference-material, and credential-pattern checks pass.
- A fresh pinned MySQL/Redis/etcd/MinIO E2E starts User API, User RPC, Gateway,
  and Realtime; it proves authenticated discovery, replacement ownership,
  permission checks, explicit publisher unavailability, heartbeat/limits, and
  route plus etcd lease cleanup after bounded shutdown.

### Risks carried forward

- Canonical Kafka publication, durable storage, node delivery Streams, and
  client retry idempotency are phase 6. Phase 5 intentionally returns
  `PUBLISHER_UNAVAILABLE` after successful permission validation.
- The current product retains one active connection per user; multi-device
  semantics are not introduced.

## Phase 6 — Canonical message delivery

### Implemented

- Added strict typed message event version 1, one-pass JSON encoding, fixed
  `message-topic`, session keying, and redacted permanent-event DLQ metadata.
- Replaced the unavailable boundary with synchronous Kafka publication and
  Redis proposal/publish-lease/accepted-event idempotency that preserves the
  original result across concurrent, failed, and late client retries.
- Added `relayim-message-worker` with observable Store and Route groups,
  retry-before-commit behavior, MySQL identity checks, batch group membership,
  route expiry checks, and per-node Redis Stream append.
- Added node-specific Stream consumers, connection-ID validation, write-pump
  enqueue-before-XACK, Pending inspection, XAUTOCLAIM, bounded retry DLQ, and
  coordinated cancellation/producer/reader shutdown.
- Disabled expanded SQL statement logs in the message process so content never
  enters application logs; added public config, Make targets, event/messaging
  docs, and no ghost notification or RedPacket topics.

### Verification

- Unit tests cover schema/version/double-encoding, producer bytes/close/failure,
  Store insert/duplicate/conflict/transient retry/poison, Router online/offline/
  batch/XADD retry duplication, and consumer commit order/shutdown.
- Fresh pinned Kafka, Redis, MySQL, etcd, and MinIO E2E starts User, User RPC,
  Gateway, Message Worker, and two Realtime nodes. It proves one canonical
  publish, two groups, stable retry IDs after proposal removal, conflict denial,
  cross-node single/group delivery, session order, offline persistence,
  Pending/XAUTOCLAIM recovery, clean routes/leases, and safe logs.
- Local Go 1.24 generation, tidy/verify, full test/vet, scoped race, diff,
  reference-material, and credential scans are phase-gate requirements.

### Risks carried forward

- Phase 7 owns Canal hot caching, Offline pull/ACK, notification consumers and
  queries. Redis online delivery never replaces MySQL truth.
- Kafka partition expansion changes key-to-partition mapping; any future change
  requires a documented drain/cutover ordering boundary.
- Legacy connection-scoped client IDs cannot deduplicate reconnect retries; new
  clients must send a stable `clientMessageId`.

## Phase 7 — Offline persistence, hot/cold history, and ACK

### Implemented

- Added `relayim-offline` with supervised HTTP, final Message Store consumer,
  Notification Store consumer, notification Outbox publisher, Canal runner,
  etcd registration, readiness, and bounded signal shutdown. The Message Worker
  now owns Route only.
- Added real canal-go `GetWithOutAck` processing, schema/table/INSERT filtering,
  explicit ACK/Rollback, poison recording, reconnect backoff, and observable
  projection lag.
- Added seven-day Redis ZSET/HASH hot projection with stable `messageId`
  members, replay idempotency, same-millisecond safety, pruning/TTL, ACK cleanup,
  and MySQL fallback.
- Implemented membership-bound Pull without implicit ACK, monotonic verified
  ACK, response-loss-safe MySQL summaries, composite history merge/dedup, and
  all five authenticated Notification routes.
- Added the versioned Notification event and a real friend-acceptance
  transactional-Outbox source; Store and future online Route groups are
  independent.

### Verification

- Unit tests cover repeated Pull, monotonic/small/unknown ACK, hot/cold merge,
  cache failure, same-millisecond writes, seven-day pruning, Canal filtering,
  ACK/Rollback/reconnect, poison recording, notification DLQ, forged path IDs,
  and readiness.
- Fresh pinned MySQL/Redis/Kafka/etcd/MinIO/Canal E2E creates two users and a
  single session, persists three canonical Kafka messages, projects committed
  rows through Canal, repeats Pull before ACK, verifies empty Pull after ACK,
  checks `idx_message_session_cursor` with EXPLAIN, reads/marks a durable
  notification, restarts Canal, and scans logs.

### Risks carried forward

- Redis hot history is rebuildable but a cache restart temporarily increases
  MySQL reads until Canal/new inserts repopulate it.
- Online notification fan-out retains a separately named Route group boundary;
  the current required behavior is durable Offline retrieval.
- Full service images, topic/bootstrap automation, metrics export, and
  production resource limits remain phase 9.

## Phase 8 — Reliable RedPacket lifecycle

### Implemented

- Added the authenticated RedPacket service and all four compatibility routes,
  strict decimal-cent parsing, bounded normal/lucky allocation, session
  authorization, and batched profile lookup.
- Added one-transaction debit/packet/ledger/Outbox send with a unique client
  request barrier and recoverable multi-publisher claims.
- Added idempotent Redis initialization, atomic Lua claim plus Stream append,
  consumer-group relay with Pending/XAUTOCLAIM/DLQ, typed Kafka claim events,
  and one-transaction recipient settlement.
- Added conditional completion/expiration, owner-token lock, atomic
  expire-to-processing movement, Reaper recovery, and a unique refund ledger
  for a single-refund business effect.
- Disabled expanded SQL argument logging in User API/RPC after the phase E2E
  audit showed password hashes could otherwise enter process logs.

### Verification

- Allocation property tests, Lua atomicity/idempotency/expiry tests, Outbox
  retry tests, relay Pending/DLQ tests, settlement duplicate tests, transaction
  rollback tests, processing/Reaper tests, and lock ownership tests pass.
- Fresh pinned infrastructure E2E proves Kafka-outage Outbox recovery, duplicate
  send without another debit, forged identity rejection, process interruption
  after claim, concurrent full allocation, duplicate receive without another
  credit, stale-processing Reaper recovery, and exactly one refund ledger.
- Local-toolchain full test/vet/race, deterministic generation, migration,
  secret/reference scans, and diff checks are phase-gate requirements.

### Risks carried forward

- Redis Cluster is not supported for the multi-key claim Lua plus shared
  Stream; phase 9 deploys the documented single-primary Redis topology.
- Outbox/Stream lag metrics exist as readiness/state boundaries but full
  scrape-ready metrics and operational dashboards belong to phase 9.

## Phase 9 — Reproducible full-system deployment and E2E

### Implemented

- Added one reusable Go-1.24.10 multi-stage Dockerfile with static binaries,
  fixed Alpine runtime, non-root execution, CA/time-zone/health tooling, and a
  restricted build context.
- Completed the pinned Compose topology with least-privilege Canal bootstrap,
  automatic checksummed migrations, exact Kafka topic creation, private MinIO
  bucket initialization, all runtime services, two Realtime nodes, and
  dependency-aware health checks.
- Added isolated `compose-up`, `compose-reset`, `health`, and full E2E workflows;
  the E2E uses fresh project volumes, private generated credentials, high host
  ports, and sequential image builds to remain reproducible on constrained
  developer hosts without touching unrelated containers.
- Mapped canonical Kafka publish failures to the documented
  `PUBLISHER_UNAVAILABLE` boundary while preserving the underlying error chain.
- Added deployment, operations, and troubleshooting runbooks plus Docker,
  archive/reference, credential, legacy-brand, and mutable-tag safety checks.

### Verification

- Fresh full-system E2E validates registration, password login, refresh,
  identity enforcement, MinIO presign/upload/private access, friendship/block,
  group create/invite/kick, two-node WS delivery/order/Pending recovery,
  repeatable Pull and explicit ACK, cold history, notification reads, normal
  and lucky RedPacket claims, expiration refund, and logout.
- Fault injection stops Kafka, Redis, and MySQL; restarts Canal, Offline,
  Realtime B, and RedPacket; verifies Outbox recovery, no false WS success,
  Canal cache catch-up, deployment health degradation/recovery, no duplicate
  messages, and one refund ledger effect.
- Compose logs are scanned for generated tokens and infrastructure credentials,
  initialization jobs must exit zero, exact topics are asserted, and runtime
  services stop within their graceful-shutdown budget.

### Risks carried forward

- This local topology is deliberately single-node infrastructure and is not an
  HA, backup, TLS, capacity, or disaster-recovery design.
- Compose readiness adds direct dependency probes because some process-local
  readiness implementations do not yet reflect every established-client
  failure immediately; this is documented rather than presented as a full
  observability solution.
- Phase 10 owns the final security/compatibility/performance audit and release
  recommendation. No tag, release, push, or production deployment has occurred.

## Phase 10 — Final audit and release readiness

### Completed

- Audited business error handling, goroutine/ticker/channel ownership, the
  single WebSocket writer, compare-delete leases, Kafka/Stream commit order,
  Outbox claims, transaction reuse, RedPacket settlement/refund, bounds,
  key/topic construction, startup supervision, and graceful shutdown.
- Strengthened automated contracts to freeze exactly 43 HTTP routes, zero AI
  routes, six User RPC methods, and the exact thirteen migration-2 tables.
- Reconciled API, data, event, Redis key, time, money, deployment, security,
  limitations, and operations documentation with code.
- Re-ran deterministic generation, local Go 1.24.10 tidy/verify, all tests,
  vet, full repository race, Compose validation/start/health, fresh E2E and
  injected fault recovery, formatting, diff, secret, reference, archive,
  credential, image-tag, tracked-file, and release-hygiene checks.

### Release decision

The repository is technically suitable for public GitHub review, reproducible
empty-state startup, and interview demonstration. It is not production HA and
does not claim performance numbers or Exactly Once. No tag, release, remote
push, or production deployment is part of this run.

## Independent audit remediation — 2026-07-22

- Added durable, replayable RedPacket claim-failure storage and a supervised
  idempotent replay path retaining the original `claimId`.
- Closed Realtime route/local registration and replacement races with rollback,
  Pending preservation, and send-time ownership checks.
- Removed session-wide hot-history deletion from per-user Offline ACK.
- Applied non-renewing claim-record retention and added guarded, audited terminal
  Outbox replay tooling.
- Replaced four hand-started HTTP servers with go-zero REST registration whose
  generated Handler/Logic delegates to existing service implementations.
- Reconciled the canonical no-trailing-slash group/RedPacket detail paths,
  legacy history cursor, Offline Pull/ACK, and notification response contracts.
- Added live 43-route HTTP black-box coverage and deterministic two-run
  generation verification.

Open boundaries are unchanged in nature: no HA/capacity claim, no alerting or
production SLO implementation, and eventual cross-node socket replacement.

## Basic Prometheus and Grafana observability — 2026-07-22

- Added one custom Prometheus registry per process, HTTP/RPC instrumentation,
  bounded-label WebSocket/message/Offline/RedPacket/Canal metrics, real
  `XPENDING` and durable MySQL state collectors, and duplicate-safe unit tests.
- Added pinned Prometheus, Grafana, `kafka_exporter`, and `redis_exporter`
  services with ten scrape targets, persistent Prometheus/Grafana volumes,
  automatic datasource provisioning, and two version-controlled dashboards.
- Added health and live smoke workflows. The full E2E now checks message,
  delivery, Offline, RedPacket settlement/refund/replay metric changes,
  Prometheus query results, target health, and Grafana provisioning.
- Scope remains metrics and dashboards only: no tracing, OpenTelemetry, Loki,
  Alertmanager, notification delivery, SLO automation, or production claims.
