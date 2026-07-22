# Operations runbook

## Normal commands

- `make bootstrap`: validate tools, local runtime directory, secrets file, and
  Compose model.
- `make compose-up`: build and start the complete topology, then wait for
  healthchecks.
- `make health`: verify all public service readiness endpoints and list running
  containers.
- `make logs`: show the latest 200 lines per component.
- `make compose-down`: graceful stop without deleting durable local volumes.
- `make compose-reset`: warned, project-scoped deletion of local volumes.
- `make e2e`: isolated empty-state full-system and recovery workflow.
- `make observability-up`: start the complete stack and verify Prometheus,
  Grafana, application targets, and exporters.
- `make observability-health`: check Prometheus readiness, Grafana database
  health, eight application targets, and two exporter targets.
- `make observability-smoke`: provision two users, connect two real WebSockets,
  send one message, verify connection/message metric changes, execute every
  dashboard PromQL expression, and verify both provisioned dashboards.
- `make observability-down`: stop the Compose project without deleting volumes.

All scripts use `set -euo pipefail`, bounded waits, and non-zero failure exits.
They never print generated passwords or tokens. E2E credentials live in a
mode-0600 temporary env file and are removed on exit.

## Health and shutdown

Liveness means the HTTP process can respond. Readiness also requires service
discovery/background workers; Compose health adds direct probes for each
required MySQL, Redis, Kafka, etcd, MinIO, Canal, or User RPC dependency.
Gateway returns 503 when a required discovered upstream is absent.

During planned shutdown, stop Gateway first, then Realtime, workers, and APIs;
Compose sends SIGTERM and each RelayIM process drains within its configured
timeout. Infrastructure stops last. `compose-down` performs this ordering and
preserves named volumes.

## Recovery expectations

- Kafka: canonical message clients receive explicit publish failure; financial
  Outbox and Redis Stream entries remain retryable.
- Realtime: node Stream Pending entries are reclaimed by the restarted owner;
  connection leases expire or compare-delete safely.
- Redis: MySQL remains message/money truth; services retry or restart and hot
  cache rebuilds from Canal/new reads.
- Offline: Kafka offsets commit only after durable writes or safe poison DLQ.
- Canal: explicit ACK/Rollback and persistent server position resume projection.
- RedPacket: Pending claims, unique settlement keys, expiration processing, and
  Reaper prevent dropped money work.
- MySQL: dependent container health becomes unhealthy; pools and restarted
  workers reconnect after the pinned server is healthy.

No local single-node component provides production redundancy. Production
planning still needs multi-broker Kafka, replicated MySQL/Redis/etcd/object
storage, secret management, TLS, backups, resource limits, alerting, and tested
restore procedures.

## Observability diagnosis

Start with `make observability-health`. If it fails, inspect the Prometheus
target API and its `lastError`, then query the affected process `/metrics`
inside the Compose network. Collector failures are redacted structured logs
with `service`, `component`, `operation`, `result`, `reason`, and `error_type`.
MySQL Outbox/DLQ and Redis Stream Pending collectors are asynchronous and do
not control readiness.

Grafana is file-provisioned. A missing dashboard usually indicates a read-only
mount/provisioning error in Grafana logs; do not hand-import a replacement.
Dashboard JSON can be exported through Grafana's dashboard API for comparison,
but the checked-in file remains authoritative. Full commands and PromQL probes
are in `OBSERVABILITY.md`.

## RedPacket terminal Outbox recovery

An Outbox row reaches terminal status only after its configured retry budget is
exhausted. Inspect the row, its packet, send ledger, dependency health, and
`last_error` before replay. After correcting the dependency, use a unique
Snowflake pair and an accountable operator identifier:

```bash
EVENT_ID=123 OPERATOR=oncall-a make replay-redpacket-outbox
```

The command locks the terminal RedPacket event, requires `status=2`, writes
`red_packet_outbox_replay_audit`, then conditionally returns it to pending.
Repeated invocation while it is pending/published is rejected. Redis
initialization and canonical publication retain their existing idempotency
barriers; the command never debits money or edits packet state directly.

Valid claim relay failures have a separate automatic recovery path. Before the
source Redis Stream entry is ACKed, its complete validated payload is inserted
into `red_packet_claim_failure`. The supervised replayer republishes the
original `claimId`; settlement uniqueness prevents a second credit/counter
effect. Invalid poison entries remain digest-only and are not treated as money.
