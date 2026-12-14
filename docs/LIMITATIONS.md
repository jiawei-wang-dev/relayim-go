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

## Web conversation features

- Current chat clients and services should be upgraded together. Text remains
  compatible. Older clients may show the raw body of a new rich message.
- Editing, recall and announcements converge through foreground HTTP polling.
  Disconnected clients, old caches, an in-flight event and downloaded copies
  can retain previous content. Recall prevents later authorized downloads after
  the change commits. Object deletion, abandoned-upload collection, antivirus
  scanning and end-to-end encryption are outside this release.
- Each attachment is bounded to 10 MiB. Upload retries resend the entire file.
  Pending bytes use browser storage and may run out of quota. Per-process
  limits do not replace tenant quotas. The timing samples from local tests
  do not establish service capacity.
- Comments are one level deep. Mention badges follow the existing read
  position. A mention added to an already read message does not move it back
  into the unread window. A group tracks the viewer's own read position.
- A custom wallpaper is local to a browser origin. Shared browsers may reuse
  the same wallpaper after account changes. Demo reactions, typing indicators
  and the simulated peer are local examples. [Details](CHAT_TOOLS.md).
