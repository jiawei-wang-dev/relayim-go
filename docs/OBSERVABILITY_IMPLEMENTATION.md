# RelayIM Observability Implementation Audit

## Baseline audit

The audit was performed from commit `f01072c79a32a293f779f64edc380bced234fb23` before implementation.

| Area | Baseline finding | Implementation decision |
| --- | --- | --- |
| Metrics endpoint | No RelayIM process exposed a runtime `/metrics` endpoint. go-zero brought Prometheus client packages transitively, but no application registry or scrape contract existed. | Each process owns an explicit Prometheus registry. REST and WebSocket processes expose `/metrics` on their existing HTTP listener; User RPC exposes a dedicated metrics listener. |
| Application metrics | Health endpoints and structured logs existed; business counters, latency histograms, current WebSocket connections, durable backlog, and Stream pending gauges did not. | Add bounded-label HTTP/RPC and business metrics at the existing execution boundaries. |
| Kafka lag | No consumer lag collector or exporter existed. | Use `kafka_exporter` as the sole lag source. RelayIM does not manufacture high-watermark or committed-offset values inside consumers. |
| Redis | Redis routing, deduplication, Stream delivery, and pending recovery existed, with no Prometheus surface. | Use `redis_exporter` for server health and memory/command data; collect application-owned Stream consumer-group pending counts with real `XPENDING` calls. |
| MySQL durable queues | Outbox and dead-letter tables existed, with no current backlog gauges. | Poll the durable tables read-only on a bounded interval and export status counts. The collector does not affect readiness. |
| Realtime lifecycle | Channel replacement and route-registration rollback were implemented, but current connection count and disconnect reasons were not externally visible. | Instrument successful local registration, compare-delete removal, replacement, queue-full closure, route rollback, and graceful shutdown without double-decrementing the gauge. |
| Logs | RelayIM already used `logsafe` redaction and structured fields in critical paths. | Collector failures use the same redacted logger and the stable fields `service`, `component`, `operation`, `result`, `reason`, and `error_type`. No IDs, payloads, tokens, or credentials are metric labels. |
| Prometheus/Grafana | No services, scrape config, provisioning, dashboards, or observability commands existed. | Add pinned Compose services, a file-provisioned Prometheus datasource, two version-controlled dashboards, health/smoke scripts, and operator documentation. |

## Process and endpoint inventory

| Process | Metrics listener |
| --- | --- |
| Gateway | Existing HTTP port `8080`, path `/metrics` |
| User API | Existing HTTP port `8081`, path `/metrics` |
| User RPC | Dedicated configurable HTTP listener, default `9091`, path `/metrics` |
| Realtime node A/B | Existing HTTP port `8083`, path `/metrics` |
| Message worker | Existing health HTTP port `8084`, path `/metrics` |
| Offline API and Canal projection runner | Existing HTTP port `8085`, path `/metrics` |
| RedPacket API and background runners | Existing HTTP port `8086`, path `/metrics` |

Canal is an in-process runner owned by the Offline process, not an independent service. Its metrics therefore appear on the Offline target. Realtime nodes remain separate Prometheus targets and retain their bounded `node` label.

## Metric-source boundaries

RelayIM exports application behavior and the state it owns:

- HTTP/RPC request rate and duration;
- WebSocket connections, lifecycle, and queue saturation;
- message validation/publication, Kafka-handler outcomes, storage, routing, and realtime delivery;
- Offline pull/ACK behavior;
- actual Redis Stream `XPENDING` summaries and claim outcomes;
- actual MySQL Outbox and dead-letter row counts;
- RedPacket create, claim, settlement, refund, and recovery replay outcomes;
- Canal projection activity and last successful event timestamp.

Exporters provide broker/datastore facts:

- Kafka consumer-group lag comes from broker offsets observed by `kafka_exporter`;
- Redis availability, memory, clients, commands, and keyspace facts come from `redis_exporter`.

This split avoids placeholder lag values and avoids duplicating exporter internals inside application code.

## Cardinality and privacy constraints

Metric labels are allowlisted and normalized. The implementation deliberately excludes user IDs, session IDs, message IDs, client message IDs, connection IDs, trace IDs, RedPacket IDs, claim IDs, raw paths, content, payloads, tokens, and error strings. Error dimensions use bounded outcome, reason, operation, topic/event type, consumer, table, node, stream, and group values. Runtime error details remain in redacted structured logs.

## Explicit non-goals

This enhancement does not add OpenTelemetry, distributed tracing, exemplars, alert delivery, recording rules, SLO automation, Kubernetes resources, long-term metric storage, or business changes. Dashboard panels are operational views, not availability guarantees. Alert thresholds and production retention must be designed from measured production traffic in a later change.
