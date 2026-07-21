# Dependency Decisions

## Baseline decisions

| Item | Decision | Status/rationale |
|---|---|---|
| Go | Pin `go 1.24.10` | Required target; installed toolchain verified as `go1.24.10 darwin/arm64` |
| Module | `github.com/jiawei-wang-dev/relayim-go` | The configured Git remote is `github.com/jiawei-wang-dev/relayim-go` |
| go-zero | Prefer `github.com/zeromicro/go-zero v1.9.2` | Matches reference line and requested stack; must pass phase-1 compile/test |
| REST/RPC | go-zero REST and zrpc/gRPC | Preserve architecture; no replacement framework |
| Kafka | `github.com/zeromicro/go-queue v1.2.2` initially | Matches reference; verify error/retry semantics from the actual source/API |
| WebSocket | `github.com/gorilla/websocket v1.5.0` initially | Matches reference and supports required one-reader/one-writer model |
| etcd | `go.etcd.io/etcd/client/v3 v3.5.15` initially | Matches reference; use leases and context-aware clients |
| MySQL | `github.com/go-sql-driver/mysql` through go-zero/sqlx | Keep current storage direction; final version comes from the minimal resolved graph |
| Redis | go-zero Redis client, plus only the APIs needed for locks/streams/scripts | Avoid a second Redis abstraction unless Stream coverage proves insufficient |
| Canal | `github.com/withlin/canal-go v1.1.2` initially | Matches reference; verify reconnect and ACK/rollback behavior against the library |
| MinIO | `github.com/minio/minio-go/v7` | Preserve presign capability; select the newest version proven compatible with Go 1.24.10 and current API use |
| Password hashing | Go `x/crypto` bcrypt or a reviewed Argon2 implementation | MD5 is prohibited; exact package/version fixed by the compatible graph |
| Money | `int64` cents; decimal only at the input conversion boundary if needed | Core arithmetic must not use floating point |
| JWT | A maintained JWT implementation compatible with Go 1.24.10 | Access Tokens remain signed; version chosen during phase 1 after API/security verification |

All direct and Docker dependencies will be explicitly pinned. No image may use `latest`.

## Go 1.24.10 compatibility audit

The reference cannot compile unchanged under Go 1.24.10:

1. Its `go.mod` declares `go 1.25.0`.
2. In an isolated copy, changing only the directive to `go 1.24.10` and running `GOTOOLCHAIN=local go test ./...` failed immediately:

   ```text
   github.com/go-playground/validator/v10@v10.30.2 requires go >= 1.25.0
   ```

3. Replacing that single direct requirement with cached `validator/v10@v10.30.1` (whose module declares Go 1.24) exposed another pinned incompatibility:

   ```text
   golang.org/x/net@v0.51.0 requires go >= 1.25.0
   ```

4. A subsequent isolated `go mod tidy` also stopped at:

   ```text
   golang.org/x/crypto@v0.49.0 requires go >= 1.25.0
   ```

5. Cached module metadata confirms other explicit reference pins also cross the target boundary, including `golang.org/x/sys v0.42.0`, `golang.org/x/term v0.41.0`, and `golang.org/x/text v0.35.0`, all declaring Go 1.25.

This is a dependency-graph issue, not a reason to raise the project Go version.

## Phase-1 resolution strategy

1. Create a new minimal `go.mod` rather than copying the reference's large indirect block.
2. Add only dependencies used by the phase-1 code.
3. Keep `GOTOOLCHAIN=local` in the compatibility check so an automatic toolchain download cannot hide a Go-version violation.
4. Resolve transitive dependencies under Go 1.24.10 and commit the resulting `go.sum`.
5. For every forced downgrade/substitution, record:
   - selected version;
   - previous reference version;
   - minimum Go declaration;
   - API/security impact;
   - `go test`, `go vet`, and relevant integration result.
6. Run `go mod tidy`, `go mod verify`, `go test ./...`, and `go vet ./...` before the phase-1 commit.

`validator/v10@v10.30.1` is a viable Go-version candidate based on its module metadata, but it is not yet adopted: the full minimal graph and validation behavior still require phase-1 verification.

## Dependencies intentionally not introduced

- Eino, LLM SDKs, MCP, RAG, vector databases, PgVector/PostgreSQL
- Kubernetes clients added by project code
- A replacement web/RPC framework
- An ORM replacing go-zero/sqlx models
- A second event bus or workflow engine

The reference's indirect Kubernetes modules appear through dependencies; RelayIM-Go will not use Kubernetes as a product/runtime feature.

## Docker image policy for phase 9

The exact image tags will be selected and tested in the deployment phase, then recorded here. Required images are MySQL 8.0, Redis, Kafka, etcd v3, MinIO, Canal, and RelayIM services. Each selection must include:

- immutable version tag (digest where practical);
- architecture compatibility;
- health-check command;
- configuration/migration impact;
- local Compose verification result.

No unverified version or performance/security claim is approved by this phase-0 document.
