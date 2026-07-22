# Final audit

> Independent-audit addendum (2026-07-22): the original phase-10 gate snapshot
> below is historical evidence. A later independent audit found additional
> recovery, routing, cache, runtime-contract, TTL, and operator-replay gaps.
> Those findings and their post-remediation evidence are recorded in
> [INDEPENDENT_REAUDIT.md](INDEPENDENT_REAUDIT.md). This addendum does not alter
> the historical autonomous-run report, and KI-043 remains open.

Audit completed on 2026-07-22 using local Go 1.24.10 on macOS arm64 and the
pinned Docker Compose topology. The phase-10 commit containing this report uses
message `docs: finalize architecture operations and release readiness`; its
immutable hash is obtained with `git log -1 --format=%H` after commit and is
reported in the run handoff rather than guessed inside its own contents.

## Phase history

| Phase | Commit | Result |
|---:|---|---|
| 0 | `668b9db`, cleanup `1bc4cd6` | audit/baseline complete |
| 1 | `e95eba8` | shared foundation complete |
| 2 | `609a3fb` | schema/API/RPC contracts complete |
| 3 | `ac0ac6b` | authentication/Gateway/MinIO complete |
| 4 | `114d36c` | social/session/User RPC complete |
| 5 | `5cdfd26` | authenticated Realtime lifecycle complete |
| 6 | `8beaa2c` | canonical message delivery complete |
| 7 | `e496de8` | Offline/Canal/cursor sync complete |
| 8 | `314210f` | reliable RedPacket complete |
| 9 | `b1ef378` | reproducible deployment/E2E complete |
| 10 | final report commit | audit/docs/release preparation complete |

## Static, concurrency, and reliability audit

No unresolved TODO/FIXME/HACK/XXX marker, application panic, business
`log.Fatal`, mutable image tag, unpinned generator, old source brand, or
unstarted declared runner remains. `os.Exit` is limited to unrecoverable command
startup/migration/generator boundaries. Root `context.Background` uses are main
process roots, bounded cleanup fallbacks, logger fallbacks, or tests; request and
dependency work carries cancellation/timeouts.

Ticker owners stop their tickers. Long-lived goroutines share cancellation and
bounded shutdown. Channel closure is single-owner/once guarded. Gorilla
`WriteMessage` occurs only in the connection write pump (including Ping/Close),
never in competing reader/consumer goroutines. Send queues and event/frame
sizes are bounded. Connection replacement and Redis route cleanup compare the
immutable connection ID. Stream Pending/XAUTOCLAIM and Kafka commits preserve
retry-before-ACK semantics. Transaction sessions are context-reused. Outbox
claims have expiring ownership. RedPacket receive/refund effects have database
unique barriers and conditional state transitions. Full `go test -race ./...`
passed; no race, concurrent map write, send-on-closed-channel, double close,
stale-route deletion, duplicate credit/refund, or erroneous consumer ACK was
observed.

Ignored errors are confined to best-effort response encoding after headers,
idempotent close/rollback cleanup, or tests; critical persistence, publication,
lease, ACK, cache invalidation, and financial paths propagate or classify
errors. Redis keys and Kafka topics are constructed from centralized constants
or builders documented in the data/event contracts.

## Compatibility and performance evidence

Automated tests freeze 43 HTTP routes (42 preserved plus Offline ACK), zero AI
routes, exactly six `user.UserRpc` methods and their field numbers, and exactly
the eleven compatibility plus two reliability tables in migration 2. Migration
3 adds the documented `single_session_pair` invariant. Additive
`clientMessageId`, composite history cursor, and `lastAckMessageId` remain
available; `unreadOfflineCount` is deprecated and non-authoritative. Money is
`BIGINT`/Go `int64` cents and time boundaries use UTC.

The critical history query's live MySQL `EXPLAIN` selects
`idx_message_session_cursor`. Social assembly uses JOIN/batch reads, message
and ledger pagination use composite cursors, Outbox and expiration scans use
indexed bounded batches, group fan-out has a configured maximum, Kafka/frame
sizes and channels are bounded, and no unbounded worker creation exists. Some
compatibility list endpoints still use bounded offset pagination. No QPS or
latency claim is made because no repeatable capacity benchmark was run.

## Security audit

bcrypt, JWT algorithm/signature/issuer/audience/type/time/subject/JTI checks,
Redis session binding, refresh rotation/replay denial, logout/password-change
revocation, Gateway header replacement/signing, WS authentication/Origin
allowlist, resource authorization, MinIO user-owned object keys, verification
limits, log redaction, and digest-only DLQ behavior are covered by unit/race/E2E
tests. Runtime images use a nonroot user and production-mode configuration fails
without required secrets. Candidate/tracked-file scans found no private env,
credential, reference/course/archive, runtime data, or tracked file above 1 MiB.

## Verification matrix

| Gate | Result |
|---|---|
| `gofmt -w .` | Pass |
| two consecutive `make generate` runs | Pass; identical SHA-256 file set |
| `GOTOOLCHAIN=local go mod tidy`; `go mod verify` | Pass |
| `GOTOOLCHAIN=local go test ./...` | Pass |
| `GOTOOLCHAIN=local go vet ./...` | Pass |
| `GOTOOLCHAIN=local go test -race ./...` | Pass; macOS linker emitted non-fatal LC_DYSYMTAB warnings |
| Compose config/reset/up/health/down | Pass from empty phase-10 project |
| `make e2e` | Pass from empty volumes |
| fault recovery | Pass: Kafka/Redis/MySQL outages and Canal/Offline/Realtime/RedPacket restarts |
| `git diff --check`, secret/reference/archive/brand/tag/large-file scans | Pass |
| local Markdown links and executable shell scripts | Pass |

The E2E verifies auth/refresh/logout, trusted identity, MinIO private upload,
friends/groups, two-node WS order and recovery, message persistence, repeatable
Pull/ACK/history, notifications, RedPacket normal/random claim and single refund,
initialization idempotency, dependency health degradation, clean shutdown, and
safe logs.

## Known issues and release conclusion

All original Critical/High repository defects have code and test evidence for
closure; external credential rotation remains an owner action. Open KI-041
(single-node/Redis Cluster limitation), KI-042 (readiness observability depth),
and KI-043 (license/provenance clearance) are fully described in
[known issues](KNOWN_ISSUES.md) and [limitations](LIMITATIONS.md).

Conclusion: technically ready for public GitHub review, reproducible empty-state
startup, and interview demonstration. Not production-HA or capacity-certified,
and not legally cleared for public redistribution until KI-043 is resolved. No
push, tag, release, production deployment, AI, or additional feature phase was
performed.
