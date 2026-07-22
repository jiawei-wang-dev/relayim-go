# RelayIM Observability

## Local startup

Copy `.env.example` to `.env`, replace all `CHANGE_ME` placeholders, and run:

```sh
make observability-up
make observability-health
```

Prometheus is available at `http://localhost:9090` and Grafana at
`http://localhost:3000` by default. Both ports are configurable. Grafana uses
`RELAYIM_GRAFANA_ADMIN_USER` and `RELAYIM_GRAFANA_ADMIN_PASSWORD`; anonymous
access and self-service signup are disabled. The Prometheus datasource and the
following dashboards are provisioned automatically in the `RelayIM` folder:

- `System Overview`
- `Messaging and Reliability`

Run `make observability-down` to stop the Compose project while retaining data.
Use `make compose-reset` only when intentionally removing local Compose volumes.

## Scrape architecture

Prometheus scrapes eight application targets every 10 seconds: Gateway, User
API, User RPC, two Realtime nodes, Message worker, Offline, and RedPacket. REST,
worker, and Realtime metrics share the service HTTP listener. User RPC has a
dedicated HTTP listener on container port `9091`. Prometheus also scrapes
`kafka_exporter` and `redis_exporter`.

Application target labels include the bounded `service` and `node` dimensions.
Do not add identity, content, raw URL, or arbitrary error labels. The forbidden
dimensions include user/session/message/client-message/connection/trace IDs,
RedPacket/claim IDs, tokens, payloads, and error strings.

## Metric ownership

RelayIM processes own request, connection, messaging, Offline, Outbox,
dead-letter, RedPacket, Canal, and Redis Stream group metrics. Stream pending is
read with actual `XPENDING` summaries. Durable queue gauges are read from MySQL.
Collector queries run asynchronously with five-second timeouts and never decide
readiness.

Kafka lag is `kafka_consumergroup_lag` from `kafka_exporter`, based on broker
offsets. Redis server health and resource metrics come from `redis_exporter`.
RelayIM does not synthesize missing exporter values. Grafana panels display
`N/A` for absent series rather than converting missing observations to zero.

## Metric semantics

| Metric | Business meaning |
| --- | --- |
| `relayim_http_requests_total` | Completed HTTP requests by service, bounded route class, and success/error result. |
| `relayim_http_request_duration_seconds` | Duration of those HTTP requests in seconds. |
| `relayim_rpc_requests_total` | Completed User RPC calls by bounded method and gRPC result. |
| `relayim_rpc_request_duration_seconds` | User RPC handler duration in seconds. |
| `relayim_websocket_connections` | Connections currently registered in a Realtime node's local channel manager. Route-registration rollback removes the provisional registration. |
| `relayim_websocket_connect_total` | Successful and failed WebSocket connection attempts. |
| `relayim_websocket_disconnect_total` | Removed connections by bounded lifecycle reason, including replacement, route loss, slow client, and shutdown. |
| `relayim_websocket_send_queue_full_total` | Full per-connection send queues that caused slow-client closure. |
| `relayim_message_received_total` | Valid/invalid inbound single/group frames observed by Realtime. |
| `relayim_message_publish_total` | Canonical Kafka publication successes and failures returned to Realtime. |
| `relayim_message_publish_duration_seconds` | Synchronous canonical publication duration. |
| `relayim_message_store_total` | Durable Store consumer results, including safe poison-event DLQ. |
| `relayim_message_route_total` | Route consumer results after target resolution and Stream append. |
| `relayim_message_delivery_total` | Target-node outcomes: success, offline, failed, or left Pending. |
| `relayim_message_delivery_duration_seconds` | Time from reading a Redis Stream entry until successful placement in the matching connection's send queue. It is not client receipt or end-to-end latency. |
| `relayim_kafka_consumer_total` | Store/Route/notification/settlement consumer success and retry outcomes. |
| `kafka_consumergroup_lag` | Broker high watermark minus committed group offset, read by `kafka_exporter`. |
| `relayim_redis_stream_pending` | Actual `XPENDING` summary for Realtime delivery and RedPacket claim groups. |
| `relayim_redis_stream_claim_total` | XAUTOCLAIM/Pending recovery success, empty, and failure outcomes. |
| `relayim_offline_pull_total` | Offline Pull results. |
| `relayim_offline_pull_messages` | Total messages returned per successful Pull; no hot/cold source label is fabricated. |
| `relayim_offline_ack_total` | Monotonic Offline ACK results. |
| `relayim_offline_pull_duration_seconds` | Offline Pull duration in seconds. |
| `relayim_outbox_events` | Current MySQL Outbox rows by allowlisted event type and pending/processing/terminal-failed status. |
| `relayim_outbox_publish_total` | Outbox publication attempt outcomes. |
| `relayim_dead_letter_events` | Current durable MySQL dead-letter rows by allowlisted event type. |
| `relayim_dead_letter_total` | New dead letters recorded during this process run by bounded reason. |
| `relayim_redpacket_create_total` | RedPacket send/create results. |
| `relayim_redpacket_claim_total` | Claim success, duplicate, empty, expired, and failed results. |
| `relayim_redpacket_settlement_total` | Idempotent MySQL settlement outcomes. |
| `relayim_redpacket_refund_total` | Expiration refund outcomes; MySQL uniqueness remains the single-refund barrier. |
| `relayim_redpacket_replay_total` | Durable claim-failure replay results, separate from normal claim relay. |
| `relayim_canal_events_total` | Allowlisted message-table projection results. |
| `relayim_canal_last_event_timestamp_seconds` | Timestamp of the last successfully projected message. Dashboard age is `time() - timestamp`; no synthetic binlog delay is claimed. |

## Health and diagnosis

`make observability-health` checks Prometheus readiness, Grafana database health,
all eight application scrape targets, and both exporters. For a raw target view:

```sh
curl -fsS 'http://localhost:9090/api/v1/targets?state=active' | jq '.data.activeTargets[] | {job: .labels.job, service: .labels.service, health: .health, error: .lastError}'
```

For a PromQL check:

```sh
curl -fsSG 'http://localhost:9090/api/v1/query' --data-urlencode 'query=up' | jq '.data.result'
```

If a panel is empty, first inspect target health, then query the panel expression
directly in Prometheus. An empty event metric can legitimately mean the process
has not observed that event since startup. Current Outbox, dead-letter, and
Stream pending gauges are backed by datastore reads; a missing gauge points to
a failed scrape or collector, not an assumed zero.

Collector failures are emitted through the redacted structured logger with
`service`, `component`, `operation`, `result`, `reason`, and `error_type`.
Credentials and payloads must never be added to those fields.

## Producing and exporting evidence

Run `make observability-smoke` to create two disposable local users, open one
connection on each Realtime node, send one message, and verify that connection,
publish, store, route, and delivery metrics change through Prometheus. The full
`make e2e` workflow additionally changes Offline Pull/ACK, RedPacket
claim/settlement/refund/replay, Outbox, and Canal metrics.

The checked-in dashboard JSON is authoritative. To export Grafana's provisioned
representation for diagnosis without changing it:

```sh
curl -fsS -u "$RELAYIM_GRAFANA_ADMIN_USER:$RELAYIM_GRAFANA_ADMIN_PASSWORD" \
  http://localhost:3000/api/dashboards/uid/relayim-system-overview \
  | jq '.dashboard' > /tmp/relayim-system-overview.json
```

Do not commit the exported file until its datasource references, variables,
PromQL, and absence of runtime metadata have been reviewed.

## Scope limits

This stack is a local operational baseline. It does not include OpenTelemetry,
distributed tracing, Alertmanager delivery, recording rules, production SLOs,
Kubernetes, or long-term metrics storage. Seven-day retention is the local
default and is configurable with `RELAYIM_PROMETHEUS_RETENTION`.
