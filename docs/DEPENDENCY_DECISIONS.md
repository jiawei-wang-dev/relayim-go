# Dependency Decisions

## Baseline decisions

| Item | Decision | Status/rationale |
|---|---|---|
| Go | Pin `go 1.24.10` | Required target; installed toolchain verified as `go1.24.10 darwin/arm64` |
| Module | `github.com/jiawei-wang-dev/relayim-go` | The configured Git remote is `github.com/jiawei-wang-dev/relayim-go` |
| go-zero | `github.com/zeromicro/go-zero v1.9.2` | Matches the requested stack and passes the phase-1 Go 1.24.10 checks |
| REST/RPC | go-zero REST and zrpc/gRPC | Preserve architecture; no replacement framework |
| Kafka | `github.com/zeromicro/go-queue v1.2.2` and existing `segmentio/kafka-go` | Keep existing consumers and PusherManager; the narrow producer adapter explicitly requires ISR acknowledgements and hashes stable session keys |
| WebSocket | `github.com/gorilla/websocket v1.5.0` initially | Matches reference and supports required one-reader/one-writer model |
| etcd | `go.etcd.io/etcd/client/v3 v3.5.15` | Lease grant, registration, keepalive, revoke, and close are explicit lifecycle operations |
| MySQL | `github.com/go-sql-driver/mysql v1.9.0` through go-zero/sqlx | Required by the migration command; business repositories are not part of phase 1 |
| Snowflake | `github.com/bwmarrin/snowflake v0.3.0` | Stable small API; RelayIM validates and combines worker/datacenter identity before node creation |
| SQL tests | `github.com/DATA-DOG/go-sqlmock v1.5.2` | Test-only verification of transaction and migration behavior without a live database |
| gRPC | `google.golang.org/grpc v1.65.0` | Go-1.24-compatible go-zero graph and generated phase-2 RPC boundary |
| Protobuf runtime | `google.golang.org/protobuf v1.36.5` | Matches the pinned Go generator and generated descriptors |
| Redis | `github.com/redis/go-redis/v9 v9.14.0` | Direct dependency for atomic Lua-backed session and verification-code state; this is the client already selected transitively by go-zero |
| Canal | `github.com/withlin/canal-go v1.1.2` initially | Matches reference; verify reconnect and ACK/rollback behavior against the library |
| MinIO | `github.com/minio/minio-go/v7 v7.0.98` | Highest checked release whose module declares Go 1.24; v7.0.99, v7.1.x, and v7.2.x require Go 1.25 |
| Password hashing | `golang.org/x/crypto v0.46.0` bcrypt | Selected by the MinIO-compatible graph; bcrypt cost is configurable and validated |
| Money | `int64` cents; decimal only at the input conversion boundary if needed | Core arithmetic must not use floating point |
| JWT | `github.com/golang-jwt/jwt/v5 v5.3.1` | HS256 is algorithm-pinned; issuer, audience, type, expiry, JTI, subject, and session are validated |

All direct and Docker dependencies will be explicitly pinned. No image may use `latest`.

Phase 8 adds no third-party module. RedPacket reuses the pinned go-zero/sqlx,
go-redis, Kafka, MySQL driver, Snowflake, and test dependencies already in the
Go 1.24.10-verified graph; amount allocation uses the standard library and
does not add a decimal or random-distribution package.

## Go 1.24.10 compatibility audit

The reference cannot compile unchanged under Go 1.24.10:

1. Its `go.mod` declares `go 1.25.0`.
2. In an isolated copy, changing only the directive to `go 1.24.10` and running `GOTOOLCHAIN=local go test ./...` failed immediately:

   ```text
   github.com/go-playground/validator/v10@v10.30.2 requires go >= 1.25.0
   ```

3. Replacing that single direct requirement with cached `validator/v10@v10.30.1` (whose module declares Go 1.24) exposed another pinned incompatibility:

   ```text
   golang.org/x/net@v0.51.0 requires go >= 1.25.0
   ```

4. A subsequent isolated `go mod tidy` also stopped at:

   ```text
   golang.org/x/crypto@v0.49.0 requires go >= 1.25.0
   ```

5. Cached module metadata confirms other explicit reference pins also cross the target boundary, including `golang.org/x/sys v0.42.0`, `golang.org/x/term v0.41.0`, and `golang.org/x/text v0.35.0`, all declaring Go 1.25.

This is a dependency-graph issue, not a reason to raise the project Go version.

## Phase-1 resolved graph

Phase 1 created a new minimal module and did not copy the reference `go.mod` or
`go.sum`. The direct requirements are limited to packages imported by the
shared foundation or its tests. `go mod tidy` under the local Go 1.24.10
toolchain selected compatible indirect modules, including:

| Module | Phase-1 version | Incompatible reference pin | Decision impact |
|---|---:|---:|---|
| `golang.org/x/net` | `v0.35.0` | `v0.51.0` | Compatible transitive graph; no project code depends on an unstable API |
| `golang.org/x/sys` | `v0.30.0` | `v0.42.0` | Compatible transitive graph; no direct project import |
| `golang.org/x/text` | `v0.22.0` | `v0.35.0` | Compatible transitive graph; no direct project import |

`validator/v10` and `golang.org/x/crypto` are not required by phase 1, so their
Go-1.25-only reference pins were omitted instead of forcing speculative
downgrades. Authentication dependencies will be selected and tested in phase 3.
`GOTOOLCHAIN=local` remains mandatory for tidy, verify, test, and vet so an
automatic toolchain download cannot conceal a compatibility regression.

## Phase-1 infrastructure images

| Component | Fixed image | Scope |
|---|---|---|
| MySQL | `mysql:8.0.45` | Migration runner and later persistence foundation |
| Kafka | `apache/kafka:3.9.2` | Producer lifecycle foundation |
| etcd | `gcr.io/etcd-development/etcd:v3.5.30` | Registration and lease lifecycle foundation |

All tags are explicit and the Compose model passes `docker compose config`.
They are local phase-1 infrastructure only; service images and the complete
business stack remain phase 9 work.

## Dependencies intentionally not introduced

- Eino, LLM SDKs, MCP, RAG, vector databases, PgVector/PostgreSQL
- Kubernetes clients added by project code
- A replacement web/RPC framework
- An ORM replacing go-zero/sqlx models
- A second event bus or workflow engine

The reference's indirect Kubernetes modules appear through dependencies; RelayIM-Go will not use Kubernetes as a product/runtime feature.

## Docker image policy for phase 9

Phase 9 validates the complete local runtime with these fixed tags:

| Component | Fixed image/tag | Validation |
|---|---|---|
| RelayIM builder | `golang:1.24.10-alpine3.22` | Local target toolchain; arm64 image built successfully |
| RelayIM runtime | `alpine:3.22.1` | Non-root static service images; arm64 image built successfully |
| MySQL | `mysql:8.0.45` | Migration, UTC, row binlog, outage/recovery E2E |
| Kafka | `apache/kafka:3.9.2` | KRaft dual internal/external listeners, fixed topics, outage/recovery E2E |
| Canal | `canal/canal-server:v1.1.8` | Least-privilege replication user and restart/catch-up E2E |
| etcd | `gcr.io/etcd-development/etcd:v3.5.30` | Lease-backed discovery and health checks |
| Redis | `redis:7.4.2-alpine` | Authenticated single-primary topology and outage/recovery E2E |
| MinIO | `relayim/minio:RELEASE.2025-04-22T22-12-26Z` | Built from upstream commit `f19c534b9f457773dcd043d977433e1a71525c3b`; private bucket, presign/upload E2E |
| MinIO client | `relayim/mc:RELEASE.2025-04-16T18-13-26Z` | Built from upstream commit `1e78af443bf0443eb177f26421fe081f08d83dc5`; idempotent private-bucket initialization |

The RelayIM service images use the local fixed `phase9` tag because Compose
builds them from the checked-out commit; they are not pulled mutable artifacts.
The deployment records:

- immutable version tag (digest where practical);
- architecture compatibility;
- health-check command;
- configuration/migration impact;
- local Compose verification result.

No performance or security claim follows merely from pinning a tag. Phase 9
adds no Go module; `go.mod` remains the Go-1.24-compatible phase-8 graph.

Canal v1.1.8's embedded TSDB schema serializer fails on this schema's MySQL
CHECK constraints. The local Compose stack explicitly disables TSDB and reads
current table metadata instead; database CHECK constraints remain enabled.
Schema changes require stopping writers and Canal and draining old-schema
events before migration. Online DDL replay across schema versions is not
supported by this local configuration. MySQL remains the authoritative History
source, so cache catch-up is not a correctness prerequisite. See upstream
[TSDB semantics](https://github.com/alibaba/canal/wiki/tablemetatsdb) and the
[CHECK snapshot failure report](https://github.com/alibaba/canal/issues/4675).

## Observability dependencies

| Component | Fixed version | Decision |
|---|---|---|
| Prometheus Go client | `github.com/prometheus/client_golang v1.21.1` | Already present in the go-zero graph; made direct for explicit per-process registries, runtime collectors, OpenMetrics handlers, and test registries. |
| Prometheus server | `prom/prometheus:v3.12.0` | Fixed official stable release; local seven-day TSDB retention and config validation with its bundled `promtool`. |
| Grafana | `grafana/grafana:13.1.0` | Fixed official release; file-provisioned datasource/dashboards with anonymous access disabled. |
| Kafka exporter | `danielqsj/kafka-exporter:v1.9.0` | Read-only broker/group offset source for real `kafka_consumergroup_lag`; the application does not publish placeholder lag. |
| Redis exporter | `oliver006/redis_exporter:v1.84.0` | Redis server resource/health metrics; application-owned Stream Pending remains an actual bounded `XPENDING` collector. |

No MySQL exporter, node exporter, Alertmanager, OpenTelemetry, Loki, or tracing
dependency is introduced. The scope is the minimum metrics and dashboard stack.

## Phase-2 generation tools

Generation pins goctl `v1.9.2`, protoc `29.3`, protoc-gen-go `v1.36.5`,
and protoc-gen-go-grpc `v1.5.1`. The original PATH goctl was rejected after
binary metadata showed goctl `v1.10.0` and Go 1.26.1 despite its displayed
version. `make tools` installs exact binaries under ignored `.tools/`; the
verified goctl 1.9.2 binary is built with Go 1.24.10.

goctl Model generation rejected the composite `user_session` primary key in
the authoritative multi-table DDL. RelayIM uses a deterministic in-repository
migration parser for base Model types instead of weakening the schema or
editing generated output. goctl remains the HTTP and zrpc generator.

## Phase-3 authentication and storage graph

MinIO `v7.0.98` raises the compatible `golang.org/x/*` floor to `x/crypto
v0.46.0`, `x/net v0.48.0`, `x/sys v0.39.0`, `x/term v0.38.0`, and `x/text
v0.32.0`. Each declares Go 1.24 and the complete graph is verified with
`GOTOOLCHAIN=local`; no Go 1.25 toolchain is downloaded. Newer MinIO releases
were not selected because their module directive is Go 1.25.

Phase-3 Compose adds fixed `redis:7.4.2-alpine` and
`minio/minio:RELEASE.2025-04-22T22-12-26Z` images. They cover only the
authentication, verification, discovery, and avatar-storage acceptance scope;
the complete business stack remains phase 9.

## Phase-4 dependency result

Phase 4 adds no Go module or container dependency. The User RPC runtime uses the
already pinned go-zero zrpc/gRPC stack, and social validation uses the existing
go-redis client. `GOTOOLCHAIN=local` tidy, verify, test, vet, race, generation,
and live E2E checks therefore validate the unchanged Go 1.24 dependency graph.

## Phase-5 WebSocket dependency

`github.com/gorilla/websocket v1.5.0` is now a direct dependency, matching the
recorded baseline and supporting the enforced one-reader/one-writer model. It
declares a Go version below the project target and passes Go 1.24.10 unit,
race, handshake, Ping/Pong, replacement, and live E2E tests. No message broker
dependency or fake production publisher is added in this phase.

## Phase-6 messaging dependencies

`github.com/segmentio/kafka-go v0.4.47` becomes a direct dependency. It was
already selected transitively by pinned `go-queue v1.2.2`; making it direct
allows explicit consumer-group `FetchMessage`/synchronous commit control and
topic/partition health checks without adding a second Kafka client. The
PusherManager remains the single producer boundary. Its current adapter uses
the same kafka-go dependency with explicit `RequireAll` and stable-key Hash
balancing; the older synchronous kq wrapper did not configure broker ACKs.

No Redis test server or mock library is added. Redis Stream, publish-dedupe,
Pending, and XAUTOCLAIM behavior is verified against pinned Redis 7.4.2 in the
phase-6 E2E. Kafka remains pinned to Apache Kafka 3.9.2. Both pass
`GOTOOLCHAIN=local` on Go 1.24.10; no version downgrade is required.

## Phase-7 Offline dependencies

`github.com/withlin/canal-go v1.1.2` is now direct, as preselected in the
baseline. RelayIM uses `GetWithOutAck`, `Ack`, `RollBack`, and bounded socket
timeouts explicitly; tests exercise those semantics and reconnect rather than
copying the reference runner's auto-ACK/error swallowing. Its indirect
Zookeeper client remains library-owned and no Zookeeper service is required by
the simple connector.

`github.com/alicebob/miniredis/v2 v2.35.0` is test-only for deterministic Redis
ZSET/HASH/Lua boundary tests. Production remains `go-redis/v9` against pinned
Redis 7.4.2. Compose adds fixed `canal/canal-server:v1.1.8`, verified available
for the local architecture and exercised by the fresh phase-7 E2E. All modules
pass with `GOTOOLCHAIN=local` Go 1.24.10; no downgrade was needed.
