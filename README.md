# RelayIM-Go

RelayIM-Go is a Go 1.24.10 rebuild of the RelayIM messaging backend. The current
baseline includes the shared foundation, database/API/RPC contracts, and phase-3
User authentication, Gateway routing, service discovery, and avatar storage.

Copy `.env.example` to an ignored `.env`, replace every `CHANGE_ME` value, then
validate infrastructure with `make compose-config`. Run migrations with `make
migrate`; start the User API and Gateway with `make run-user` and `make
run-gateway`.

Authentication uses bcrypt, short-lived signed Access Tokens, one-time random
Refresh Tokens backed by Redis, and a configured HTTPS verification provider.
Clients call the Gateway only. The Gateway strips client identity headers and
injects a signed server identity for downstream services.

Useful checks are `make test`, `make test-race`, `make vet`, `make verify`, and
`./scripts/check-no-secrets.sh`. See [configuration](docs/CONFIGURATION.md),
[architecture](docs/ARCHITECTURE.md), and [progress](docs/PROGRESS.md).
