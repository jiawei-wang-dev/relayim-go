# Local full-system deployment

RelayIM's phase-9 topology is a reproducible local-development and interview
demonstration environment. It is not a production high-availability design.
It supports Docker Desktop on macOS arm64 and standard Docker on amd64; all Go
binaries are statically built with Go 1.24.10 in the target architecture.

## Services and ports

| Component | Fixed image / build | Host port |
|---|---|---:|
| Gateway | `relayim/gateway:phase9` | 8080 |
| User API | `relayim/user-api:phase9` | 8081 |
| User RPC | `relayim/user-rpc:phase9` | 8082 |
| Realtime A / B | `relayim/realtime:phase9` | 8083 / 8087 |
| Message Worker | `relayim/message-worker:phase9` | 8084 |
| Offline | `relayim/offline:phase9` | 8085 |
| RedPacket | `relayim/redpacket:phase9` | 8086 |
| MySQL | `mysql:8.0.45` | 3306 |
| Redis | `redis:7.4.2-alpine` | 6379 |
| Kafka | `apache/kafka:3.9.2` | 9092 |
| etcd | `gcr.io/etcd-development/etcd:v3.5.30` | 2379 |
| MinIO | `minio/minio:RELEASE.2025-04-22T22-12-26Z` | 9000 / 9001 |
| Canal | `canal/canal-server:v1.1.8` | 11111 |
| MinIO init | `minio/mc:RELEASE.2025-04-16T18-13-26Z` | none |

The multi-stage Dockerfile pins `golang:1.24.10-alpine3.22` and
`alpine:3.22.1`. Runtime containers have CA certificates and UTC timezone data,
use `CGO_ENABLED=0`, and run as the unprivileged `relayim` user. `.dockerignore`
excludes Git history, docs, tests, local env/runtime data, reference material,
and archives from every application build context.

## Start from an empty state

1. Copy `.env.example` to ignored `.env`.
2. Replace every `CHANGE_ME`; never reuse the local placeholders in a hosted
   environment.
3. Run `make bootstrap`, then `make compose-up`.
4. Run `make health`; use `make logs` for safe bounded log output.
5. Stop with `make compose-down`.

`make compose-reset` prints a destructive warning and removes only resources
whose Compose project is `relayim`, including its named local volumes. It does
not prune unrelated Docker resources.

## Initialization order

MySQL starts with ROW/FULL binlogs and server ID 1. `mysql-init` creates the
separate `relayim_canal` account with only SELECT, REPLICATION SLAVE, and
REPLICATION CLIENT global privileges. `migration` applies checksum-verified
ordered migrations and must complete before database-backed services start.

`kafka-init` idempotently creates exactly three three-partition topics on the
single local broker. Local replication factor is one and is not production HA.

| Topic | Retention | Key/order | Consumer groups |
|---|---:|---|---|
| `message-topic` | 7 days | `sessionId`; per-session order | message Store, message Route |
| `notification-topic` | 30 days | `receiverId` | notification Store; reserved Route boundary |
| `redpacket-claimed-topic` | 7 days | `redPacketId` | RedPacket settlement |

`minio-init` creates the configured bucket idempotently and explicitly keeps
anonymous access disabled. Writes use short-lived presigned URLs. Canal stores
its binlog position in its Compose-managed container state and reconnects after
restart.

Compose dependency conditions improve initial ordering but are not treated as
reliability. Application processes use restart-on-failure, database connection
pools, recoverable Kafka consumers, Canal reconnect, Redis Stream Pending, and
idempotent business barriers. Container healthchecks combine each `/readyz`
with required dependency probes.
