# RelayIM-Go

RelayIM-Go is a Go 1.24.10 rebuild of the RelayIM messaging backend. The current
baseline includes the shared foundation, database/API/RPC contracts, User
authentication, Gateway routing, service discovery, avatar storage, and the
friend/group/session and User RPC implementation, authenticated Realtime, and
phase-6 canonical Kafka/MySQL/per-node Redis Stream message delivery, and the
phase-7 Offline/Canal/hot-cold cursor and notification implementation, and the
phase-8 reliable RedPacket financial/Outbox/Stream lifecycle.

Copy `.env.example` to an ignored `.env`, replace every `CHANGE_ME` value, then
validate infrastructure with `make compose-config`. Run migrations with `make
migrate`; start the User API, User RPC, and Gateway with `make run-user`, `make
run-user-rpc`, `make run-realtime`, `make run-message-worker`, `make
run-offline`, `make run-redpacket`, and `make run-gateway`.

For the complete pinned local topology, use `make bootstrap`, `make
compose-up`, and `make health`; stop it with `make compose-down`. `make
compose-reset` deletes only this project's local volumes after a warning.

Authentication uses bcrypt, short-lived signed Access Tokens, one-time random
Refresh Tokens backed by Redis, and a configured HTTPS verification provider.
Clients call the Gateway only. The Gateway strips client identity headers and
injects a signed server identity for downstream services.

Useful checks are `make test`, `make test-race`, `make vet`, `make verify`, and
`./scripts/check-no-secrets.sh`; phase integration is available through
`make e2e-phase4`, `make e2e-phase5`, `make e2e-phase6`, and
`make e2e-phase7`, and `make e2e-phase8`. See
[RedPacket](docs/REDPACKET.md), [offline](docs/OFFLINE.md), [Canal](docs/CANAL.md),
[configuration](docs/CONFIGURATION.md), [events](docs/EVENTS.md),
[messaging](docs/MESSAGING.md), [architecture](docs/ARCHITECTURE.md), and
[progress](docs/PROGRESS.md). Full-system setup and recovery are documented in
[deployment](docs/DEPLOYMENT.md), [operations](docs/OPERATIONS.md), and
[troubleshooting](docs/TROUBLESHOOTING.md).
