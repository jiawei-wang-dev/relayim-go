# RelayIM-Go configuration

## Contract

Configuration is loaded from environment variables and validated before any
service dependency is created. Production secrets never receive source-code
defaults. `.env.example` is a public template; `.env` and `.env.*` are ignored.

Required foundation values:

| Variable | Meaning | Validation |
|---|---|---|
| `RELAYIM_SNOWFLAKE_WORKER_ID` | Worker portion of the node identity | Integer 0..31 |
| `RELAYIM_SNOWFLAKE_DATACENTER_ID` | Datacenter portion of the node identity | Integer 0..31 |

Runtime services fail fast when their required Kafka brokers or etcd endpoints
are absent or unreachable. Topic names and service registration prefixes are
code-owned; Compose initializes `message-topic`, `notification-topic`, and
`redpacket-claimed-topic` and each service registers beneath its documented
`/relayim/services/...` prefix.

Every concurrently running instance must have a unique datacenter/worker pair.
The implementation maps the pair to a Snowflake node ID as
`datacenterID * 32 + workerID`.

User RPC uses `RELAYIM_USER_RPC_LISTEN_ADDR`,
`RELAYIM_USER_RPC_METRICS_ADDR` (dedicated internal HTTP metrics listener),
`RELAYIM_USER_RPC_ADVERTISE_ADDR`, and the required independent
`RELAYIM_USER_RPC_SNOWFLAKE_WORKER_ID` /
`RELAYIM_USER_RPC_SNOWFLAKE_DATACENTER_ID` pair. It shares the configured
MySQL, Redis namespace, and etcd endpoints, and registers at
`/relayim/rpc/user`. The RPC pair must differ from every concurrently running
ID-generating service even though the current RPC methods are read-only.

## Realtime

Realtime requires listen/advertise addresses, a path-safe unique node ID, a
public `ws://.../ws/chat` or `wss://.../ws/chat` URL, exact allowed origins,
Redis/etcd/User-RPC endpoints, and a Snowflake pair distinct from User API/RPC.
Heartbeat validation requires `pingPeriod < pongWait`; route renewal must be
positive and less than its TTL, and the TTL must exceed the Ping period. Queue
and frame limits are bounded at startup. `RELAYIM_REALTIME_ALLOW_QUERY_TOKEN`
defaults false and should remain false outside a documented legacy environment.

Realtime readiness becomes false on shutdown or etcd lease failure. Redis
route registration failure rejects a handshake with 503; renew failure closes
the connection rather than advertising stale online state.

## Phase-6 messaging

Realtime now also requires `RELAYIM_KAFKA_BROKERS`; the only chat topic is the
fixed `message-topic`. `RELAYIM_MESSAGE_PUBLISH_TIMEOUT` must be shorter than
the publish lock TTL, and that lock must be shorter than the dedupe TTL. Every
Realtime process needs a unique `RELAYIM_DELIVERY_CONSUMER_NAME`. Read block,
claim idle, batch size, and maximum attempts are bounded at startup.

`relayim-message-worker` requires MySQL, Redis, Kafka, User RPC, a unique
Snowflake pair, and its HTTP listen address. Group size, Kafka message bytes,
consumer retry backoff, and shutdown timeout have validated limits. It reports
not-ready unless its Route consumer is running; Offline owns Store.

Topic, consumer-group, and Redis key names are code-owned constants rather
than free-form production configuration. This prevents store/push name drift
and avoids configuring notification or RedPacket ghost topics early.

## Phase-7 Offline and Canal

Offline requires its listen/advertise address, MySQL/Redis/Kafka/etcd, internal
identity secret, and a Snowflake pair unique from User, RPC, Realtime, and the
Route worker. It registers at `/relayim/services/offline-api`. Hot cache TTL
must be at least seven days; the public example uses eight days so keys do not
expire at the data boundary.

Canal requires address/port, destination, schema, positive batch/socket/idle
settings, and valid exponential-backoff bounds. Username/password may be empty
only when the Canal server permits anonymous client connections. Both
`message-topic` and `notification-topic` must exist before Offline starts.

## Secret-safe logging

The shared logger redacts fields whose names identify passwords, tokens,
authorization, credentials, secrets, verification codes, cookies, private keys,
or access keys. Known secret values can also be registered so they are removed
from messages and dependency errors. Log messages must be static descriptions;
dynamic values belong in structured fields.

## Phase-8 RedPacket

RedPacket registers at `/relayim/services/redpacket-api` and requires MySQL,
Redis, Kafka, etcd, User RPC, the internal identity secret, a unique node ID,
and a Snowflake pair distinct from every concurrent ID generator. It requires
the code-owned `message-topic` and `redpacket-claimed-topic` before startup.

`STATE_TTL` must exceed `VALID_FOR + PROCESSING_TIMEOUT`. Outbox claim TTL must
exceed its polling interval; Stream claim idle must exceed read block;
expiration lock TTL must exceed its interval; processing timeout must exceed
the lock TTL. Batch sizes are bounded to 1..500 and relay deliveries/retries
must be positive. The full public variable list and safe values are in
`.env.example`.

The supported phase-8 Redis topology is one primary. Claim Lua intentionally
fails deployment review for Redis Cluster because packet keys and the shared
receive Stream do not share a hash slot.

## Health endpoints

All future HTTP services use these paths and semantics:

- `GET /healthz`: process liveness only; HTTP 200 while the process can serve.
- `GET /readyz`: required dependency/background-component checks; HTTP 200 only
  when ready, otherwise HTTP 503.

Responses expose component names and `ready`/`not_ready` state, never raw
dependency errors, DSNs, endpoints containing credentials, or tokens.

## Complete local Compose

`deploy/compose/docker-compose.yml` contains the pinned infrastructure,
idempotent initialization jobs, migration job, and all RelayIM runtime
processes. Copy `.env.example` to `.env`, replace every `CHANGE_ME`, then run:

```sh
make compose-config
make compose-up
make health
make e2e
```

`make compose-reset` removes only the selected RelayIM Compose project's
containers and volumes and prints a destructive-action warning. The E2E runner
uses its own project name, temporary mode-0600 environment, temporary runtime
directory, and high host ports so it neither reuses developer data nor stops
unrelated local services. Kafka exposes separate internal and external
listeners; service-to-service clients use `kafka:9092` while host tests use the
configured `RELAYIM_KAFKA_PORT`.

Compose health checks combine each process `/readyz` (or the RPC TCP endpoint)
with direct probes for required dependencies. This makes Redis/MySQL/Kafka/
Canal outages visible at the deployment boundary even where an individual
service's in-process readiness model cannot yet observe every established
client failure immediately.

## Phase-3 service configuration

Gateway requires its listen address, exact CORS origins, Redis, etcd, JWT, and
internal identity-signing settings. User API additionally requires MySQL,
Snowflake, bcrypt policy, verification-provider, and MinIO settings. The
complete public names and safe placeholder values are in `.env.example`.

JWT signing keys, verification peppers, and internal identity secrets must be
at least 32 bytes. The verification provider URL must be HTTPS. MinIO presign
TTL is limited to 1–60 minutes and avatar size/type limits are validated during
startup. Every concurrent User instance must have a unique Snowflake
datacenter/worker pair.

`RELAYIM_SINGLE_LOGIN=true` atomically revokes a user's prior indexed session
when a new login succeeds. Refresh rotation always invalidates both the prior
Refresh Token and its Access Token, independent of this option.

## Migrations

Set `RELAYIM_MYSQL_DSN` locally and run `make migrate`. The runner rejects
edited applied files by checksum and serializes concurrent runners with a MySQL
advisory lock. Migration SQL must remain idempotent because MySQL DDL can commit
implicitly.

All application and migration MySQL sessions use UTC. The disposable phase-2
integration test accepts an administrator DSN without a database:

```sh
RELAYIM_TEST_MYSQL_ADMIN_DSN='root:<local-password>@tcp(127.0.0.1:3306)/?parseTime=true&loc=UTC' \
  GOTOOLCHAIN=local go test ./tests/schema -run TestMySQL8MigrationIntegration -count=1
```

It owns and removes only `relayim_phase2_test`. Never point this variable at a
shared or production database.
