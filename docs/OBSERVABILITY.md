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

## Important metrics

| Concern | Metric families |
| --- | --- |
| HTTP/RPC | `relayim_http_requests_total`, `relayim_http_request_duration_seconds`, `relayim_rpc_requests_total`, `relayim_rpc_request_duration_seconds` |
| Realtime | `relayim_websocket_connections`, `relayim_websocket_connect_total`, `relayim_websocket_disconnect_total`, `relayim_websocket_send_queue_full_total` |
| Messaging | `relayim_message_received_total`, `relayim_message_publish_total`, `relayim_message_store_total`, `relayim_message_route_total`, `relayim_message_delivery_total` and duration histograms |
| Kafka | `relayim_kafka_consumer_total`, exporter metric `kafka_consumergroup_lag` |
| Redis Streams | `relayim_redis_stream_pending`, `relayim_redis_stream_claim_total` |
| Offline | `relayim_offline_pull_total`, `relayim_offline_pull_messages`, `relayim_offline_ack_total`, `relayim_offline_pull_duration_seconds` |
| Reliability | `relayim_outbox_events`, `relayim_outbox_publish_total`, `relayim_dead_letter_events`, `relayim_dead_letter_total` |
| RedPacket | `relayim_redpacket_create_total`, `relayim_redpacket_claim_total`, `relayim_redpacket_settlement_total`, `relayim_redpacket_refund_total`, `relayim_redpacket_replay_total` |
| Canal | `relayim_canal_events_total`, `relayim_canal_last_event_timestamp_seconds` |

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

## Scope limits

This stack is a local operational baseline. It does not include OpenTelemetry,
distributed tracing, Alertmanager delivery, recording rules, production SLOs,
Kubernetes, or long-term metrics storage. Seven-day retention is the local
default and is configurable with `RELAYIM_PROMETHEUS_RETENTION`.
