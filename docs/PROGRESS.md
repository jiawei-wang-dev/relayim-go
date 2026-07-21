# RelayIM-Go Progress

## Milestone status

| Phase | Status | Summary |
|---:|---|---|
| 0 — Audit and baseline | Complete | Reference inventory, compatibility matrix, issue register, architecture, rewrite map, dependency decisions |
| 1 — Repository/shared foundation | Not started | Awaiting user instruction |
| 2 — Schema/API/RPC contracts | Not started | — |
| 3 — User auth and Gateway | Not started | — |
| 4 — Friends/groups/sessions/User RPC | Not started | — |
| 5 — Realtime WS lifecycle | Not started | — |
| 6 — Canonical messages/multi-node routing | Not started | — |
| 7 — Offline/Canal/hot-cold/ACK | Not started | — |
| 8 — Reliable RedPacket | Not started | — |
| 9 — Deployment/E2E | Not started | — |
| 10 — Final audit/release docs | Not started | — |

## Phase 0 — Audit and baseline

### Completed

- Located the reference archive root and extracted it under ignored `.reference/`.
- Confirmed the target repository's Git remote and selected module path `github.com/jiawei-wang-dev/relayim-go` for phase 1.
- Audited `go.mod`, all seven `package main` entry points, four `.api` files, `user.proto`, all eleven `.sql` files, seven YAML files, consumers, scheduler, WebSocket, token, Offline, Canal, group-query, and RedPacket critical paths.
- Extracted the study DOCX content and cross-checked its 60-page original Word layout. The local headless LibreOffice audit emitted 50 PNG pages because missing/substituted Chinese fonts changed pagination; the stale DOCX metadata reports `Pages=1`, so neither metadata nor local render count is treated as authoritative.
- Inventoried 44 HTTP routes (42 in scope, 2 excluded AI), six RPCs, eleven tables, Redis state, twelve Kafka topic names, five service-facing entry points plus Gateway/User RPC, all consumers, and the scheduler.
- Confirmed the Offline startup gap, Kafka ghost/mismatched topics, auth/WS vulnerabilities, message routing/durability defects, RedPacket loss windows, and missing deployment/test baseline.
- Tested the reference dependency graph in an isolated copy with the local Go 1.24.10 toolchain and recorded the incompatible pins.
- Added `.reference/`, ZIP, and DOCX exclusions to `.gitignore`.
- Created all seven required phase-0 documents. No business code or Go module was added.

### Phase-0 documents

- `docs/REFERENCE_INVENTORY.md`
- `docs/FUNCTIONAL_COMPATIBILITY.md`
- `docs/KNOWN_ISSUES.md`
- `docs/ARCHITECTURE.md`
- `docs/MIGRATION_MAP.md`
- `docs/DEPENDENCY_DECISIONS.md`
- `docs/PROGRESS.md`

### Verification summary

| Check | Result |
|---|---|
| Reference archive listing/extraction | Pass: root identified; 239 files |
| Contract counts | Pass: 44 HTTP routes, 6 RPC methods, 11 SQL tables |
| Reference tests | None exist (`find ... -name '*_test.go'` returned zero files) |
| Go target toolchain | Pass: local `go1.24.10 darwin/arm64` |
| Reference graph on Go 1.24.10 | Expected incompatibility confirmed; see dependency decisions |
| Target `go test ./...` / `go vet ./...` | Executed with `GO111MODULE=off`; both report “matched no packages” because phase 0 forbids the phase-1 `go.mod` and contains no Go code. Classified N/A, not a test failure. |
| Documentation link/content audit | Pass before commit |
| `git diff --check` | Pass before commit |
| Reference/source material staged | Must remain absent from staged set |

### Open risks carried forward

- A full Go 1.24.10-compatible dependency graph still needs to be resolved and compiled in phase 1.
- Internal etcd key names in the migration map are provisional until phase-1 configuration is implemented.
- Exact Kafka event schemas/topic names are frozen only when the phase-6 and phase-8 implementations/tests exist.
- Exposed reference credentials must be treated as compromised and rotated by their owner; RelayIM-Go will not copy them.
- Docker image versions remain intentionally undecided until phase-9 compatibility testing.

### Commit

- Planned message: `docs: establish rebuild baseline and compatibility plan`

## Next: phase 1 plan

Do not start until explicitly requested.

1. Initialize `github.com/jiawei-wang-dev/relayim-go` with Go 1.24.10 and a minimal compatible dependency graph.
2. Add RelayIM configuration validation, logging/error conventions, and secret-safe examples.
3. Rebuild `ErrorCode`, response helpers, `txctx.WithTransaction`, configurable Snowflake node identity, Kafka producer lifecycle, and etcd registration primitives with tests.
4. Create the migrations framework and base infrastructure-only Compose files with pinned versions as far as phase-1 scope requires.
5. Add test utilities and Make targets; run format, tidy/verify, test, vet, and diff checks.
