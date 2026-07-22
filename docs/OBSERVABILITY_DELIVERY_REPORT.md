# Basic Observability Delivery Report

Date: 2026-07-22
Branch: `feat/basic-observability`

## Delivered scope

RelayIM now exposes a process-local Prometheus registry from each executable.
The registry includes Go/process collectors, HTTP and RPC request counts and
latency, WebSocket connections and replacement outcomes, message receive,
publish, store, route, delivery, consumer and dead-letter results, Offline
pull/ACK/notification/Canal outcomes, RedPacket create/claim/settlement/refund,
Outbox and replay outcomes, MySQL durable queue gauges, and Redis Stream
`XPENDING` gauges. Labels use bounded service, node, route, method, result,
topic, consumer, stream, and operation values; user and session identifiers are
not labels.

Kafka consumer lag is exported by `kafka_exporter` from broker high watermarks
and committed consumer-group offsets. Redis infrastructure metrics come from
`redis_exporter`; application Stream pending values come from actual
`XPENDING`, not synthetic counters.

## Dashboards and provisioning

Grafana provisions one Prometheus datasource and the `RelayIM` folder from
version-controlled files. The two dashboards are:

- **System Overview** — target health, HTTP/RPC traffic, errors and latency,
  process/runtime state, WebSocket connections, and slow client/queue signals.
- **Messaging and Reliability** — message pipeline rates and delivery latency,
  consumer failures, Kafka lag, Redis Stream pending/reclaim state, Offline
  operations, RedPacket settlement/refund/replay, Outbox and DLQ state.

Every dashboard expression was submitted to the running Prometheus query API
by `make observability-smoke`. Both dashboard UIDs were fetched from Grafana and
confirmed as provisioned.

## Runtime topology and versions

- Prometheus `v3.12.0`
- Grafana `13.1.0`
- `kafka_exporter` `v1.9.0`
- `redis_exporter` `v1.84.0`

Prometheus reported **10/10 targets up**: eight RelayIM application endpoints,
the Kafka exporter, and the Redis exporter. Images use fixed tags; no
observability image uses `latest`.

## Verification evidence

The final local smoke created two users, established WebSocket connections to
the two Realtime nodes, sent and routed a real message, disconnected both
clients, and waited for Prometheus-visible changes. The post-smoke instant
queries returned:

- `relayim_message_received_total`: 2
- `relayim_message_publish_total`: 2
- `relayim_message_store_total`: 2
- `relayim_message_route_total`: 2
- `relayim_message_delivery_duration_seconds_count`: 2
- `relayim_websocket_connections`: 0 after both clients disconnected

The full isolated E2E additionally observed positive Offline pull/ACK,
RedPacket create/claim/settlement/refund/replay, and message-pipeline metrics.
It verified Kafka outage error propagation, durable Outbox and claim replay
after broker recovery, and Canal/service/Redis/MySQL restart recovery. Because
process counters reset on service restart, final E2E assertions use the real
Prometheus samples retained in a ten-minute range.

The following gates passed:

- `gofmt -w .`
- `make generate`
- `GOTOOLCHAIN=local go mod tidy`
- `go mod verify`
- `GOTOOLCHAIN=local go test ./...`
- `GOTOOLCHAIN=local go vet ./...`
- `GOTOOLCHAIN=local go test -race ./...`
- `make compose-config`, `make compose-reset`, `make compose-up`, `make health`
- `make e2e`
- `make observability-health`, `make observability-smoke`
- `git diff --check` and tracked-file safety scans

The macOS race linker emitted its known malformed `LC_DYSYMTAB` warnings but
returned success with all tests passing.

## Boundaries and current limitations

This delivery is metrics and dashboards only. It does not add OpenTelemetry,
distributed tracing, exemplars, Loki, Alertmanager, notification delivery,
automatic alerts, production SLOs, long-term storage, high availability, or
capacity claims. Compose remains a local single-instance infrastructure
topology except for the two Realtime application nodes. Production retention,
TLS, authentication, alert policy, replicated infrastructure, backup/restore,
and external synthetic monitoring remain operator work.

## Commits and final state

- `24d6cd057cc50afeb83be3209908f77fe95c8208` — `feat(metrics): instrument relayim service and messaging metrics`
- `62ac8e354ee15d6d07c8d7a07bc1ce97e6572a86` — `feat(observability): add prometheus and grafana dashboards`
- The commit containing this report is `HEAD` with subject
  `test(observability): verify metrics dashboards and documentation`. Its hash
  is reported by `git rev-parse HEAD` after creation; embedding that hash in
  the same commit would change the hash.

After the third commit, `git status --short` is required to return no output.
No push, tag, release, or deployment is part of this delivery.
