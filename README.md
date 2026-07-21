# RelayIM-Go

RelayIM-Go is a Go 1.24.10 rebuild of the RelayIM messaging backend. The current
baseline includes the shared foundation, database/API/RPC contracts, User
authentication, Gateway routing, service discovery, avatar storage, and the
friend/group/session and User RPC implementation, plus the phase-5 authenticated
Realtime WebSocket lifecycle.

Copy `.env.example` to an ignored `.env`, replace every `CHANGE_ME` value, then
validate infrastructure with `make compose-config`. Run migrations with `make
migrate`; start the User API, User RPC, and Gateway with `make run-user`, `make
run-user-rpc`, `make run-realtime`, and `make run-gateway`.

Authentication uses bcrypt, short-lived signed Access Tokens, one-time random
Refresh Tokens backed by Redis, and a configured HTTPS verification provider.
Clients call the Gateway only. The Gateway strips client identity headers and
injects a signed server identity for downstream services.

Useful checks are `make test`, `make test-race`, `make vet`, `make verify`, and
`./scripts/check-no-secrets.sh`; phase integration is available through
`make e2e-phase4` and `make e2e-phase5`. See [configuration](docs/CONFIGURATION.md),
[architecture](docs/ARCHITECTURE.md), and [progress](docs/PROGRESS.md).
