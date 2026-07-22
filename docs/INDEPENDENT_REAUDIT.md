# Independent re-audit

Date: 2026-07-22

Branch: `fix/independent-audit`

Audited baseline: `a622f01e521f1f1e3cdbe43ef03109a9c5955e8b`

## Scope and method

The independent report was checked against the current functions and complete
call paths rather than relying on its original line numbers. Each confirmed
defect was first represented by a failing regression test, then repaired. No
reference source, archive, course document, credential, observability feature,
Agent feature, tag, release, or remote push was added.

## Finding-by-finding result

| Finding | Before evidence | Remediated implementation and regression evidence | Result |
|---|---|---|---|
| KI-044 valid Claim payload loss | `ClaimRelay` reduced an exhausted valid entry to Redis metadata before ACK/XDEL. | `claim_recovery.go` durably stores the complete claim before source acknowledgement and replays the original `claimId`. `TestExhaustedValidClaimReplaySettlesExactlyOnce` covers max retry → durable record → replay → one balance/counter effect; `TestExpirationWaitsForUnsettledReplayThenDoesNotRefundCompletedPacket` covers the refund boundary. | Closed |
| KI-045 route/local registration race | The distributed route could be visible before the local connection was ready, and delivery could ACK that gap. | `server.go` registers locally before publishing the Redis route and rolls back on failure. `delivery_stream.go` preserves an owned-but-not-ready delivery as Pending; send-time route ownership rejects replacement races. Deterministic tests include `TestDeliveryVisibleRouteBeforeLocalReadyRemainsPending`. | Closed |
| KI-046 shared hot-history deletion | A per-user ACK invoked session-wide cache deletion through an O(N) scan. | `Service.ACK` now updates only the user's durable membership cursor; retention owns cache deletion. `TestGroupMemberACKPreservesSharedHotHistoryForOtherMembers` covers a three-member session. | Closed |
| KI-047 generated runtime bypass | User, Gateway, Offline, and RedPacket started hand-wired HTTP servers while generated Logic remained a stub. | All four entrypoints register generated routes on go-zero REST. Generated Handler → Logic delegates to the existing service adapter, and no generated Logic contains `ErrNotImplemented`. `TestGeneratedRoutesUseRuntimeLogicAdapter` and the live route test exercise the chain. Realtime intentionally retains its dedicated WebSocket server. | Closed |
| KI-048 API/runtime drift | Group slash handling, Offline DTOs, notification DTOs, and legacy history cursor semantics diverged. | The `.api` file is the canonical generated route source; `/api/group` is canonical with explicit compatibility routing, time-only history uses `MaxInt64`, and response DTOs match runtime. `TestAll43RoutesReachGeneratedHandlerLogicRuntimeOverHTTP`, `TestGroupCreationUsesOneNoTrailingSlashPath`, and handler shape tests cover the result. Full E2E additionally found and fixed legacy identity hints incorrectly marked required for RedPacket send/receive and logout. | Closed |
| KI-049 missing Records TTL | Initialization expired a hash that did not yet exist; first claim did not apply `claimRetention`. | The claim script applies a non-renewing retention deadline after first HSET. `TestClaimRecordsReceiveRetentionWithoutRetryExtension` verifies positive TTL and no duplicate-claim extension. | Closed |
| KI-050 terminal Outbox dead end | Status 2 had no guarded recovery entrypoint. | `ReplayTerminalOutbox` uses locking, conditional state transition, and a durable operator audit row. `relayim-redpacket-outbox-replay` is the explicit one-shot entrypoint. `TestTerminalOutboxReplayIsLockedAuditedAndConditional` covers repeat safety. | Closed |
| KI-051 cross-node replacement | An old socket could remain physically open after route replacement. | Route ownership changes immediately and is checked before business sends. The old socket is not actively kicked until it next acts or closes. | Mitigated; limitation remains explicit |
| KI-052 trace wording | Documentation could imply a real distributed trace. | Event `traceId` is documented only as a correlation identifier. No OpenTelemetry or other observability feature was added. | Documentation defect closed |
| KI-053 stale final configuration | The service inventory and public environment example retained foundation-era names and duplicated/default values. | Service inventory, `relayim-go` app name, the exact three Kafka topics, etcd defaults, and one Canal password placeholder are reconciled. | Closed |

## Verification evidence

The final worktree was checked with Go 1.24.10 and `GOTOOLCHAIN=local` where
specified. Results:

| Gate | Result |
|---|---|
| `gofmt -w .` | Passed |
| `make generate` twice, with generated-path diff checks after each run | Passed; no generated diff |
| `GOTOOLCHAIN=local go mod tidy` | Passed; no module drift |
| `go mod verify` | Passed; all modules verified |
| `GOTOOLCHAIN=local go test ./...` | Passed |
| `GOTOOLCHAIN=local go vet ./...` | Passed |
| `GOTOOLCHAIN=local go test -race ./...` | Passed; no race report. The macOS linker emitted non-fatal `LC_DYSYMTAB` warnings. |
| `docker compose config` | Passed with the public example plus isolated local gate overrides |
| `make compose-reset`, `make compose-up`, `make health` | Passed in project `relayim-independent-reaudit`; all 13 running services were healthy, then the isolated containers and volumes were removed |
| `make e2e` | Passed: `full-system e2e passed`, including authentication, social/group, multi-node messaging, Offline pull/ACK/history, RedPacket settlement/refund, Kafka failure recovery, Canal catch-up, Redis/MySQL outages, service restarts, logout/token invalidation, and log-secret scanning |
| `git diff --check` | Passed |

During the gate run, Docker Desktop initially exhausted host free space and its
content metadata returned an I/O error. Only local Go/build caches were cleared;
Docker Desktop was restarted, the content store became readable, and all Docker
gates above were then rerun successfully. This infrastructure incident is not
counted as a product pass or failure.

## Remaining risks

- KI-041 remains open: the Compose topology is single-node and Redis Cluster
  hash-slot behavior is not validated.
- KI-042 remains open: production metrics, alerts, SLOs, and synthetic checks
  are not implemented and were outside this remediation.
- KI-043 remains an open release blocker: the reference snapshot supplies no
  verifiable license grant. Technical readiness is not legal redistribution
  clearance.
- KI-051 remains bounded: route ownership is immediate, but cross-node physical
  socket closure is eventual.
- External credential rotation remains an owner action. No external/reference
  credential was imported or modified.

The remediation supports technical public review under these explicit
limitations. It does not justify a production-HA, performance, Exactly Once,
observability, or legal-release claim.
