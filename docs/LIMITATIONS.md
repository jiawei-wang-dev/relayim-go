# Limitations

RelayIM-Go meets the documented local rebuild and demonstration contract, but
the following boundaries remain open and are not hidden behind success claims.

- The Compose topology uses one MySQL, Redis, Kafka broker, etcd, MinIO, and
  Canal instance. Two Realtime nodes demonstrate routing, not infrastructure
  high availability. Production needs replicated services, TLS, secret
  management, backups/restores, resource limits, production monitoring, and
  alerting.
- Redis behavior is verified against standalone Redis, not Redis Cluster.
  Scripts and multi-key operations require a deliberate hash-slot design before
  clustered deployment.
- Snowflake node ranges are validated locally, but operators must assign a
  unique worker/datacenter pair; there is no central allocator.
- One active WebSocket per user is intentional. Multi-device fan-out is not
  implemented. A replaced connection loses route ownership immediately and is
  rejected before its next business send, while the old socket is not actively
  kicked across nodes until it next acts or closes; single connection is thus
  eventually enforced at the socket-lifecycle level.
- Delivery is durable at-least-once with idempotency barriers. Network
  partitions can produce retries and duplicates; no Exactly Once claim is made.
- Readiness is process/service-specific and Compose adds dependency probes; it
  is not a substitute for production traffic management or SLO monitoring.
- Event `traceId` is a compatibility correlation ID, not an OpenTelemetry trace.
  Basic Prometheus metrics and Grafana dashboards are included for local
  operation. Distributed tracing, OpenTelemetry, exemplars, Alertmanager,
  notification delivery, production SLOs, and long-term metrics storage are
  not included.
- Offset pagination remains on compatibility list endpoints. Cursor pagination
  is used on the critical message/history and balance-ledger paths.
- No repeatable capacity benchmark supports QPS or latency claims. Bounds,
  indexes, EXPLAIN evidence, and race/E2E correctness are the current evidence.
- Credentials exposed by any external/reference copy must be rotated by their
  original owner. RelayIM-Go cannot perform that external action.

AI, Eino, LLM, MCP, RAG, PgVector, moments, and unrelated product features are
out of scope rather than incomplete advertised features.
