# Known Issues Baseline

This register records defects confirmed from the reference source, the study document, and the rebuild requirements. “Target phase” is the earliest phase in which the defect should be closed. New defects must be added here before their fix.

| ID | Severity | Area | Confirmed issue and impact | Planned correction | Target phase |
|---|---|---|---|---|---:|
| KI-001 | Critical | Secrets | JWT secret, SMTP account/app password, MinIO defaults, and database credentials are present in source/YAML. | Environment-backed configuration, `.env.example`, secret scanning, rotate exposed credentials outside this repository. | 1/3/9 |
| KI-002 | Critical | Passwords | Passwords use salted MD5 with a fixed salt (`crypto/md5`, `PasswordSalt = "USER"`). | bcrypt or Argon2 with migration-safe login behavior. | 3 |
| KI-003 | Critical | Auth | Gateway accepts a token by Redis lookup only; it does not verify signature, expiry claims, subject, or token class. | Verify signed Access Token then verify its server-side session. | 3 |
| KI-004 | Critical | Auth | Refresh token is stored under `access_token:<refreshToken>`, while refresh logic reads `refresh_token:<refreshToken>`. Refresh is broken. | Central key builders and atomic four-way session mapping. | 3 |
| KI-005 | Critical | Auth | Logout deletes `user:refresh:<refreshToken>` instead of `refresh_token:<refreshToken>` and has no user-to-access index. The Access Token remains usable. | Add `user:access:<userId>` and atomically revoke both token classes. | 3 |
| KI-006 | High | Auth/logging | Login logs full Access and Refresh Tokens; old Refresh Token is also logged. | Structured redacted logs; tests assert secrets are absent. | 3 |
| KI-007 | Critical | Authorization | Many APIs trust `userId` in path/body. Although Gateway injects `X-User-Id`, handlers/logic do not consistently bind mutations to it. | Treat Gateway identity as authoritative and enforce ownership/roles. | 3/4 |
| KI-008 | Critical | WebSocket | WS handshake trusts `UserId` header/query and does not authenticate an Access Token, enabling impersonation. | Token-authenticated handshake; derive user/sender identity server-side. | 5 |
| KI-009 | High | WebSocket | `CheckOrigin` always returns true. | Configured origin allowlist with explicit development policy. | 5 |
| KI-010 | Critical | WebSocket | Heartbeat, error responses, and Kafka consumers call `WriteMessage` directly from multiple goroutines. Gorilla permits one concurrent writer, so connections can panic/corrupt writes. | One `writePump` per connection and bounded send channel. | 5 |
| KI-011 | High | WebSocket | Replacement/cleanup lacks a connection epoch/ID; an old connection's deferred cleanup can delete a newer online mapping. | Compare-and-delete by connection ID in memory and Redis. | 5 |
| KI-012 | High | WebSocket | Goroutines and HTTP/WS servers are not supervised by one cancellation tree; shutdown is incomplete. | `signal.NotifyContext` plus coordinated group and ordered close. | 5 |
| KI-013 | Critical | Routing | All Realtime nodes share a Kafka consumer group, but the chosen node checks only its local `ChannelManager`; a user connected to another node misses the push. | One router group plus per-node Redis Stream delivery. | 6 |
| KI-014 | High | Routing | `wsServerUri` is a non-expiring global Hash without heartbeat/connection ID, leaving stale routes after crashes. | Leased `ws:user:<userId>` records with node/connection/expiry. | 5/6 |
| KI-015 | Critical | Messaging | WS publishes `store-topic` and `message-topic` separately. One may succeed while the other fails; store publication is not keyed by session. | Publish once to canonical `message-topic` keyed by session ID; independent store/route groups. | 6 |
| KI-016 | High | Messaging | Publish failures are logged but the WS flow can continue; client retry/idempotency is absent. | Return failure/ack status and enforce `(senderId,clientMessageId)` plus `messageId` uniqueness. | 6 |
| KI-017 | High | Events | Long-lived events use unversioned DTOs or `map[string]interface{}` and there is no DLQ policy. | Typed envelope with event ID/type/version/time/trace/payload and permanent-error DLQ. | 6 |
| KI-018 | Critical | Offline | `MessageStoreConsumer`, `NotificationStoreConsumer`, and `CanalRunner` exist but `offline.go` starts none of them. Messages and notifications are not durably processed through the intended service. | Explicit supervised startup and shutdown of all three components. | 7 |
| KI-019 | Critical | Consumers | `MessageStoreConsumer.saveToMySQL` returns no error and `Consume` returns nil after logged database/serialization failures, causing Kafka acknowledgement and data loss. | Classify transient/permanent/duplicate errors; return retryable errors or write DLQ. | 6/7 |
| KI-020 | High | Canal | Canal connect failure exits the runner; processing uses ignored errors and `context.Background()`, with no robust reconnect/ACK/rollback semantics. | Backoff reconnect, propagated errors, request context, explicit Canal acknowledgement. | 7 |
| KI-021 | High | Offline | Offline summary Lua performs `HGETALL` then deletes both hashes. A lost response permanently loses the summary. | Pull-without-delete plus pending/ACK or equivalent state machine. | 7 |
| KI-022 | High | Offline | `UnreadOfflineCount` is used as a message cursor and fetches latest N. Counts cannot identify which exact messages the client has persisted. | Monotonic `last_ack_message_id` and explicit ACK endpoint. | 7 |
| KI-023 | High | History | History uses a time-only boundary. Multiple messages in the same millisecond can be skipped or duplicated across pages. | Composite `(created_time,message_id)` cursor and index. | 7 |
| KI-024 | Medium | Time | Core paths hard-code `Asia/Shanghai` and ignore location errors. | Store/compare UTC; format at API boundary by documented convention. | 7 |
| KI-025 | High | Groups | Group listing performs repeated lookups/RPCs, creating an N+1 pattern at scale. | Batch RPC/IN/JOIN plus map assembly and index verification. | 4 |
| KI-026 | Critical | RedPacket | Send commits debit/packet/ledger, then initializes Redis and publishes Kafka with ignored errors. A crash leaves money deducted without a usable packet/message. | Transactional Outbox and idempotent publisher/Redis initialization. | 8 |
| KI-027 | Critical | RedPacket | Red packet chat events use `message-store-topic`/`message-push-topic`; actual consumers use `store-topic`/`message-topic`. Both are orphaned. | Publish canonical typed message event once. | 6/8 |
| KI-028 | Critical | RedPacket | Claim Lua removes an amount before Kafka publication. Kafka failure loses the settlement event while the pool is already decremented. | Lua also appends to a Redis Stream; relay publishes then ACKs. | 8 |
| KI-029 | Critical | RedPacket | Receive consumer inserts a record, adjusts balance, and writes status/ledger through non-atomic operations; several errors are ignored. | One local transaction with unique claim barrier and checked errors. | 8 |
| KI-030 | Critical | RedPacket | Expiration Lua removes due IDs from the expiration ZSet before Kafka publish. Publish failure permanently drops refund work. | Atomic move to processing ZSet, ACK after settlement, timeout reaper. | 8 |
| KI-031 | Critical | RedPacket | Completion and expiration use unconditional/non-transactional updates, allowing race-induced invalid state or duplicate refund. | Conditional state transitions and refund/status/ledger in one transaction. | 8 |
| KI-032 | High | RedPacket | Random allocation demands `totalCount+1` unique cuts from `remainAmount+1` positions. When remaining cents are fewer than required unique interior positions, the loop never terminates. | Bounded allocation allowing repeated boundaries or another proven algorithm. | 8 |
| KI-033 | High | Kafka | `friend-request-expiration-topic` has no producer or consumer; `friend-request-creation-topic` and `redpacket-creation-topic` have no consumers. | Remove/merge ghost topics or implement the required reliable worker; document the decision. | 6/8 |
| KI-034 | High | IDs | Snowflake uniqueness is not configured/validated for multiple instances. | Required unique node ID per instance; range/conflict tests. | 1 |
| KI-035 | High | Runtime | No Docker/Compose, migrations, topic init, Canal config, bucket init, health/readiness, or E2E workflow. | Reproducible pinned deployment and initialization. | 1/9 |
| KI-036 | High | Dependencies | Reference declares Go 1.25.0. Under Go 1.24.10, `validator/v10@v10.30.2` and pinned `x/*` modules reject the toolchain. | Build a minimal Go 1.24.10-compatible graph; record every downgrade. | 1 |
| KI-037 | Medium | Configuration | YAML alternates database names `infiniteChat` and `infinite_chat`, ports disagree for AI, and service branding/keys contain InfiniteChat. | One RelayIM naming/config schema with startup validation. | 1/3/9 |
| KI-038 | High | Quality | Reference has zero `_test.go` files, so concurrency, transaction, idempotency, and failure behavior are unverified. | Add the layered test suite phase by phase. | 1–10 |
| KI-039 | Medium | Schema | `balance_log.idx_related_id` redundantly starts with the primary key, making related-ID lookup ineffective. Other required composite/idempotency indexes are missing. | Versioned migrations with purpose-built indexes and EXPLAIN checks. | 2/4 |
| KI-040 | Medium | Brand/scope | Reference contains InfiniteChat names, hard-coded old avatar URL, and an incomplete AI service/Gateway route. | RelayIM naming only; omit AI service/route; retain only compatibility enum if useful. | 1–3 |
| KI-041 | High | Deployment | The verified Compose topology uses standalone Redis and single-node infrastructure; it does not prove Redis Cluster slot safety or production HA. | Keep the supported topology explicit; require a designed hash-slot/key migration and replicated dependency plan before production. | Open |
| KI-042 | Medium | Observability | Some process-local readiness checks cannot immediately reflect every already-established dependency failure. | Compose health combines service readiness with direct dependency probes; production requires external probes, metrics, and alerts. | Open |
| KI-044 | Critical | RedPacket claim recovery | A valid claim that exhausts Kafka relay retries is reduced to Redis DLQ metadata before the source entry is ACKed/deleted, losing the payload required for settlement. | Persist every valid exhausted claim durably with its original identity before ACK; provide idempotent replay. | Independent remediation |
| KI-045 | High | Realtime routing | Redis route registration precedes local `ChannelManager` readiness, and delivery currently ACKs a matching route when the local connection is absent. | Register locally before publishing the route, roll back on failure, and keep initialization-race deliveries Pending. | Independent remediation |
| KI-046 | High | Offline cache | Per-user ACK removes session-wide shared hot history through an O(N) scan. | ACK only the membership cursor; retain shared history by retention policy. | Independent remediation |
| KI-047 | High | HTTP runtime | User, Gateway, Offline, and RedPacket HTTP runtimes bypass the generated go-zero REST Handler/Logic chain. | Adapt existing services behind one go-zero REST runtime source and verify it live. | Independent remediation |
| KI-048 | High | API contract | Generated `.api` paths/response shapes and hand-written runtime behavior have drifted, including group slash and legacy history cursor behavior. | Reconcile one canonical contract and add live black-box route/shape tests. | Independent remediation |
| KI-049 | High | RedPacket Redis | The records Hash is absent when initialization calls `EXPIRE`, and claim creation does not apply `claimRetention`. | Apply a non-renewing claim retention deadline atomically on first HSET. | Independent remediation |
| KI-050 | High | RedPacket Outbox | Terminal status 2 has no guarded replay or compensation path after money was debited. | Add locked, audited, conditional terminal replay and recovery tests. | Independent remediation |
| KI-051 | Medium | Realtime replacement | Cross-node single-login replacement is only eventually enforced until the old node renews its route. | Validate route ownership before sends or add an immediate kick mechanism; document remaining semantics. | Independent remediation |
| KI-052 | Medium | Trace semantics | Event `traceId` is a correlation identifier, not an OpenTelemetry distributed trace. | Correct documentation; the added metrics/dashboards do not claim tracing. | Independent remediation |
| KI-053 | Medium | Final configuration | `service/README.md` and `.env.example` retain phase-1/duplicated or disabled foundation defaults. | Reconcile final service/config documentation without adding features. | Independent remediation |

## Phase-1 status update

| ID | Status after phase 1 | Evidence / remaining work |
|---|---|---|
| KI-001 | Partially closed | Public `.env.example`, ignored private env files, candidate-file credential scan, and redacting logger are present. Rotation of credentials exposed by the reference remains an external owner action; auth/deployment secrets return in phases 3 and 9. |
| KI-034 | Foundation closed | Worker/datacenter values are required, range-validated, and tested for cross-node uniqueness. Deployments must still assign a unique pair to every concurrent instance. |
| KI-035 | Partially closed | Versioned migrations, a runner, pinned foundation Compose, health conventions, and Make targets now exist. Full topic/bucket/Canal/service initialization and E2E remain phase 9. |
| KI-036 | Closed | A fresh minimal graph passes tidy, verify, test, and vet with `GOTOOLCHAIN=local` on Go 1.24.10; Go-1.25-only reference pins were not copied. |
| KI-037 | Foundation closed | Shared environment names and etcd keys use RelayIM naming and validate at startup. Later service-specific configuration remains phase-scoped. |
| KI-038 | In progress | Phase-1 transaction, ID, lifecycle, error, health, migration, configuration, recovery, and redaction behavior has tests. Coverage must continue in every later phase. |
| KI-040 | Foundation closed | All new source, configuration, paths, and runtime keys use RelayIM branding; excluded business and AI code was not introduced. |
| KI-039 | Partially closed | Versioned MySQL 8.0 migration and integration tests replace the ineffective balance-log index, add message/ACK indexes, and verify unique barriers. Workload-specific EXPLAIN evidence remains for the owning business phases. |

## Phase-3 status update

| ID | Status after phase 3 | Evidence / remaining work |
|---|---|---|
| KI-001 | Repository side closed | JWT, Redis, webhook, MinIO, database, and internal-signing credentials are environment-only examples and redacted from logs. Reference credential rotation remains an external owner action. |
| KI-002 | Closed | bcrypt password hashes and validated policy/cost replace fixed-salt MD5. |
| KI-003 | Closed | Gateway validates JWT algorithm, signature, issuer, audience, type, time, subject, JTI, and its Redis session. |
| KI-004 | Closed | Central Redis key builders and atomic four-way rotation reject replay. |
| KI-005 | Closed | Logout and password change revoke indexed access and refresh state; logout is idempotent. |
| KI-006 | Closed | Authentication paths do not log tokens/codes and configured secrets use redacting logs. |
| KI-007 | Phase-3 User scope closed | Signed Gateway identity is authoritative for password/avatar/balance operations; phase-4 resource authorization remains. |
| KI-035 | In progress | Fixed Redis/MinIO infrastructure and health checks are added; full business Compose remains phase 9. |
| KI-037 | Phase-3 closed | Gateway/User/Redis/MinIO/JWT/verification configuration is RelayIM-namespaced and validated. |
| KI-038 | In progress | Auth, transaction, discovery, Gateway, verification, and object-boundary tests exist; later phases remain. |
| KI-040 | Closed through phase 3 | All new source, config, headers, routes, and object paths use RelayIM names; no AI route exists. |

## Phase-4 status update

| ID | Status after phase 4 | Evidence / remaining work |
|---|---|---|
| KI-007 | Closed for social resources | Contact/Group mutations derive the actor from signed Gateway identity; legacy creator/inviter/operator/user fields cannot grant authority. |
| KI-025 | Closed | User-group assembly uses one grouped JOIN; member/profile RPCs use ordered batch queries, with query-count regression tests and live E2E. |
| KI-038 | In progress | Friend aggregate rollback/idempotency, directed block/cache invalidation, group authorization, RPC batching, schema constraints, and phase-4 E2E are covered. Later phases remain. |
| KI-039 | Phase-4 closed | Ordered single-session pair, directed relationship, membership, role, and grouped-list indexes/queries are validated by migration and integration tests. |

## Phase-5 status update

| ID | Status after phase 5 | Evidence / remaining work |
|---|---|---|
| KI-008 | Closed | `/ws/chat` verifies signed Access Token plus exact Redis session and derives user/sender exclusively from the subject. |
| KI-009 | Closed | Upgrade requires an exact configured Origin; wildcard and empty lists fail validation/tests. |
| KI-010 | Closed | One `writePump` owns all data/Ping/Close writes; 100-goroutine and race tests observe one underlying writer. |
| KI-011 | Closed | ChannelManager and Redis Lua use connection-ID compare-delete; live replacement proves old cleanup preserves the new route. |
| KI-012 | Closed for Realtime | Signal context, readiness transition, connection cancellation, pump waits, HTTP drain, lease revoke, and dependency close are bounded. |
| KI-014 | Phase-5 closed | TTL Hash leases replace the global non-expiring route; renew/delete validate ownership. Phase 6 consumes the route. |
| KI-038 | In progress | Handshake, revocation, origin, replacement, queue pressure, writer serialization, publisher failure, Lua ownership, shutdown, and E2E tests are added. |

## Phase-6 status update

| ID | Status after phase 6 | Evidence / remaining work |
|---|---|---|
| KI-013 | Closed | One Router group resolves leased node ownership and writes node-specific Streams; two-node E2E delivers across nodes and XAUTOCLAIM recovers Pending work. |
| KI-015 | Closed | Realtime publishes one versioned event to `message-topic` with Kafka key `sessionId`; Store and Route groups independently consume it. |
| KI-016 | Closed | Publish errors fail the ACK; Redis proposal/lease/accepted-event state and MySQL unique keys return the original result for client retries. |
| KI-017 | Closed for messages | Typed version-1 envelope, strict one-pass JSON codec, central validation, unsupported-version rejection, and redacted poison DLQ are tested. Notification events remain phase 7. |
| KI-019 | Message consumer closed | Transient MySQL errors retry before commit; matching duplicates succeed idempotently and permanent conflicts/poison events require a DLQ write. Phase-7 notification wiring remains. |
| KI-027 | Messaging side closed | The canonical message path no longer defines store/push duplicates. RedPacket Outbox integration remains phase 8. |
| KI-033 | Phase-6 messaging closed | Only `message-topic` is configured for this phase; friend/notification/RedPacket ghost topics are absent until a real owning flow exists. |
| KI-038 | In progress | Event, publish failure/idempotency, Store retry/duplicate/DLQ, route batching/failure, Stream Pending/reclaim, ordering, offline, two-node, race, and shutdown coverage is added. |

## Phase-7 status update

| ID | Status after phase 7 | Evidence / remaining work |
|---|---|---|
| KI-017 | Closed for notifications | Strict version-1 notification event, transactional-Outbox producer, independent Store group, idempotent key, and poison DLQ are implemented and tested. |
| KI-018 | Closed | Offline explicitly starts and supervises HTTP, MessageStoreConsumer, NotificationStoreConsumer, Outbox publisher, and CanalRunner; readiness requires every runner. |
| KI-019 | Closed | Both Store consumers return transient errors before Kafka commit; poison events commit only after safe DLQ persistence. |
| KI-020 | Closed | Canal uses bounded socket fetches, service context, exponential reconnect, target filtering, explicit ACK after cache write, and Rollback on transient failure. |
| KI-021 | Closed | Summaries are recomputed from MySQL and reads never delete; only verified ACK advances durable state, so response loss is retry-safe. |
| KI-022 | Closed | Pull authority is stored `last_ack_message_id`; deprecated unread count is display-only and cannot advance it. |
| KI-023 | Closed | History uses the exact `(created_time,message_id)` predicate/order, hot/cold merge/dedup, same-millisecond tests, and MySQL EXPLAIN evidence. |
| KI-024 | Closed for Offline | Canal parsing, Redis scores, SQL parameters, API cursors, and ACK timestamps use UTC. |
| KI-035 | In progress | Pinned Canal infrastructure and phase-7 E2E are added; complete service Compose and production initialization remain phase 9. |
| KI-038 | In progress | Offline/Canal/cache/cursor/ACK/notification failure and live E2E coverage is added; RedPacket/deployment/final-audit phases remain. |

## Phase-8 status update

| ID | Status after phase 8 | Evidence / remaining work |
|---|---|---|
| KI-026 | Closed | Debit, packet, send ledger, and recoverable Outbox are one transaction; Redis/Kafka work begins only after commit and is idempotently replayed. |
| KI-027 | Closed | RedPacket Outbox emits the same validated canonical message event to `message-topic`; no store/push ghost topics remain. |
| KI-028 | Closed | One Lua operation records the receiver, pops the server-owned amount, and XADDs the claim; relay publishes before XACK and reclaims Pending work. |
| KI-029 | Closed | Unique receive, recipient credit, receive ledger, aggregate counters, version, and completion are one transaction with checked row counts. |
| KI-030 | Closed | Due IDs move atomically to processing; failures remain recoverable and Reaper returns timed-out work. |
| KI-031 | Closed | Locked/conditional version transitions prevent completion/expiration overwrite; unique refund ledger plus terminal status produces one refund business effect. |
| KI-032 | Closed | Both allocation algorithms are bounded, preserve at least one cent per share, and have randomized property/boundary tests. |
| KI-033 | Closed | The only added RedPacket domain topic has a real producer, relay, settlement consumer, owner, schema, and E2E. |
| KI-038 | In progress | Critical RedPacket outage/restart paths now have unit and live E2E coverage; deployment and final-audit phases remain. |

## Phase-9 status update

| ID | Status after phase 9 | Evidence / remaining work |
|---|---|---|
| KI-001 | Closed in repository/deployment scope | Public examples contain placeholders only; runtime secrets are generated or environment-backed, `.env*` is ignored, Docker build context excludes local material, and source/image/log/reference scans pass. Any credential once exposed outside this repository still requires owner-side rotation. |
| KI-035 | Closed | Pinned Canal runs in the complete Compose stack with a least-privilege replication account, health checks, restart, and post-restart cache catch-up verification. |
| KI-038 | Closed for phases 1–9 | Full-system fresh-start and injected Kafka/Redis/MySQL/Canal/service restart tests cover the required critical paths; phase 10 still performs the independent final audit and release recommendation. |

## Phase-10 final status

All Critical and High defects KI-002 through KI-040 are closed where the target
repository can close them, with code plus regression or E2E evidence. KI-001 is
closed for repository/runtime handling, but rotation of credentials exposed by
an external reference remains the original owner's action. KI-038 is closed for
the rebuild after exact contract tests, full repository race, fresh full-system
E2E, fault recovery, and final static/security scans.

| ID | Final status | Impact | Current mitigation | Future plan |
|---|---|---|---|---|
| KI-001 external rotation | Open owner action | A credential exposed outside this repository may still be abused. | No reference value is copied; examples are placeholders and logs/scans are secret-safe. | Original owner rotates/revokes every exposed credential and audits its use. |
| KI-041 | Open | Standalone dependency loss causes temporary unavailability; Redis Cluster may reject cross-slot scripts. | Scope is explicitly local/demo; retries, durable MySQL state, Pending recovery, and idempotency are tested. | Design hash tags and multi-key ownership, then validate replicated Redis/MySQL/Kafka/etcd/MinIO/Canal. |
| KI-042 | Open | A narrow process readiness signal can lag an established-client outage. | Compose health performs direct dependency probes; Prometheus exposes process/business/exporter state; E2E checks degradation/recovery. | Define production alerts, SLOs, and external synthetic checks from measured traffic. |

No remaining issue is described as solved merely because it has a design.

## Independent remediation status

The independent audit was verified against functions and actual call chains,
not frozen line numbers. The following status supersedes the initial Open state
of KI-044 through KI-053.

| ID | Status | Evidence / remaining boundary |
|---|---|---|
| KI-044 | Closed | Valid exhausted claims are durably stored with their complete replay identity before Stream ACK. The supervised replayer preserves `claimId`; a chained regression test proves max-retry → durable record → replay → one recipient credit/counter effect, and expiration waits while that claim is unsettled. |
| KI-045 | Closed | Handshake order is local registration before Redis publication with rollback/close on failure. A matching owned route without a local connection remains Pending, and send-time ownership validation invalidates a replaced old connection. |
| KI-046 | Closed | ACK updates only the user's durable cursor. Session history has retention-only cleanup; the O(N) shared deletion path is removed and a three-member cache test protects other readers. |
| KI-047 | Closed | User, Offline, RedPacket, and Gateway run on go-zero REST routes. Generated Handler → Logic delegates to the existing service adapter and generated Logic contains no `ErrNotImplemented`. Realtime's dedicated WebSocket server is intentional. |
| KI-048 | Closed | `.api` and generated live routes are equal; `/api/group` is canonical with router-level trailing-slash compatibility. Offline/notification response DTOs match runtime, legacy `time` maps to `MaxInt64`, and all 43 routes pass a live socket black-box table. |
| KI-049 | Closed | First claim applies `claimRetention` after HSET and later duplicate/new claims do not extend the deadline. |
| KI-050 | Closed | Terminal Outbox replay is locked, conditionally reset, audited, operator-invoked, and repeat-safe. |
| KI-051 | Mitigated; documented limitation | Redis route ownership changes immediately and old connections are rejected before their next business send. Cross-node active socket kick remains eventual and is documented; no new kick feature was added. |
| KI-052 | Closed as a documentation defect | `traceId` is explicitly a correlation identifier, not an OpenTelemetry trace. Prometheus/Grafana remain metrics-only and make no tracing claim. |
| KI-053 | Closed | Final service inventory, application name, exact Kafka topics, etcd defaults, and the single Canal password placeholder are reconciled. |

KI-041, KI-042, KI-051, and external credential rotation remain open or bounded
as described.

## IM-only follow-up (2026-11-16)

RedPacket is frozen by user request. Historical RedPacket resolutions above
remain historical; the request-ID collision/intent findings from the latest
review are deferred, not claimed fixed. See the scope and interview evidence in
[INTERVIEW_IMPROVEMENTS.md](INTERVIEW_IMPROVEMENTS.md#红包冻结后的-im-优化).

| ID | Finding | Implemented correction |
|---|---|---|
| KI-054 | Sub-millisecond Kafka time versus MySQL DATETIME(3) produces false duplicate conflicts. | Canonical UTC millisecond event time; explicit Store precision; compatible legacy replay; real MySQL regression. |
| KI-055 | Own Read Cursor and unread badges disappear after refresh. | Authenticated summary includes own cursor and separate reading unread count; browser restores independently of Offline ACK. |
| KI-056 | Separate XACK/XDEL leaves unreclaimable retained entries after a failure between commands. | Single-key Lua acknowledgement/removal; cancellation/replay and real Redis assertions. |
| KI-057 | Internal User RPC methods accept unsigned calls; host port defaults to all interfaces. | Signed service/method/body/time interceptor, deny-default permissions, loopback host publication; seven-method transport tests. |
| KI-058 | Unsupported client types can poison Store retries after SQL range rejection. | Explicit types 1, 4 and 5 with canonical rich content, storage-bound validation, durable DLQ for permanent SQL data errors. |
| KI-059 | Incoming messages force historical readers to newest and spuriously advance ReadAck. | Visible-anchor restoration, near-bottom following, unread/newest navigation, focused reading only. |
| KI-060 | DeliverAck can overtake asynchronous SendAck persistence and identity binding. | Serialized frame handling plus bounded early-receipt projection and History recovery. |
| KI-061 | Explicit send refusals replay automatically after reconnect. | Durable terminal failures, original-identity retry, explicit cancel management. |
| KI-062 | Empty XAUTOCLAIM results with a nonzero cursor strand older Pending entries. | Cursor continuation, bounded passes and cross-tick resumption; real Redis regression. |

These rows describe this round's implemented and locally tested changes;
verify remote CI against the matching commit separately. Production TLS/mTLS, per-service credentials,
large-group count aggregation and abandoned-node lifecycle automation remain
outside this bounded change.

## Resolution rules

Validated follow-up scope (RedPacket remains frozen): KI-058 rejects invalid
client/storage message types and classifies permanent SQL data failures;
KI-059 preserves reading anchors instead of forcing scroll/ReadAck; KI-060
orders asynchronous frame handling and retains unmatched receipts; KI-061
persists terminal outgoing failures with explicit retry/cancel management;
KI-062 follows XAUTOCLAIM cursors across empty pages with a bounded scan.
Additional work: existing social APIs in the client, account-scoped drafts,
unread navigation, additive summary pagination and real browser/backend E2E.
KI-058 through KI-062 are committed and verified by all four jobs for candidate
`64179b12bf9a22286119f4d242c5ba8df2898418` in
[CI run 43891974678](https://github.com/jiawei-wang-dev/relayim-go/actions/runs/43891974678),
including the real browser/backend scenarios and complete fault-recovery suite.

1. A row is closed only when its fix and regression test are committed.
2. Critical money, message-loss, or identity issues take precedence over minimal code change.
3. A permanent malformed event must not be retried forever; it must be recorded in a DLQ/error store without exposing secrets.
4. “Exactly once” is not a claim. The design target is durable at-least-once delivery with explicit idempotency barriers.
