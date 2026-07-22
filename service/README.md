# RelayIM service boundaries

The repository contains the following implemented runtime boundaries:

- `gateway`: authenticated HTTP reverse proxy and trusted identity injection;
- `user`: account/authentication API, social/group API, and User RPC;
- `realtime`: authenticated WebSocket lifecycle and per-node delivery;
- `message`: canonical Kafka persistence/routing workers;
- `offline`: durable Pull/ACK/history, notification reads, and Canal hot cache;
- `redpacket`: debit, allocation, claim relay, settlement, expiration, and recovery;
- `contract/httpgen`: deterministic goctl HTTP routes, Handler/Logic adapters, and types;
- `model`: generated compatibility models and shared persistence access.

User, Offline, RedPacket, and Gateway HTTP processes register the generated
go-zero REST routes. Generated Logic delegates to the existing service HTTP
adapter; database and financial business logic remains in the owning service,
not generated files. Realtime keeps its dedicated HTTP/WebSocket server because
WebSocket pump deadlines and upgrades have a different lifecycle.
