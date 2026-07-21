# Realtime WebSocket lifecycle

Phase 5 provides authenticated connection lifecycle at `GET /ws/chat`. It does
not yet provide Kafka persistence or multi-node message delivery; those are
phase 6 responsibilities.

## Handshake and identity

The server accepts an Access Token in `Authorization: Bearer`. Query token
compatibility is disabled by default because URLs commonly enter browser and
proxy logs. JWT signature, algorithm, issuer, audience, type, time, subject,
JTI, and session claims are verified, then the exact Redis session is required.
The authenticated subject is the only sender identity; query/body `userId` and
`senderId` values cannot override it. Origin must exactly match the configured
HTTP(S) allowlist before upgrade.

## Connection ownership

Each Connection has immutable user, token-session, node, and connection IDs;
one bounded send queue; one reader; one writer; and an idempotent cancellation
boundary. `ChannelManager` keeps one active connection per user. Replacement
stores the new connection before closing the old one. Both memory removal and
Redis cleanup compare the connection ID, so delayed old cleanup cannot remove
the replacement.

Only `writePump` calls the socket write API. Business frames, errors, ACKs,
protocol Ping, and Close therefore cannot write concurrently. `readPump` owns
all reads, enforces the size limit, installs Pong deadline renewal, binds sender
identity, calls User RPC with a deadline, and enqueues the result. A full queue
closes the slow client; business frames are never silently dropped.

## Online route lease

`<namespace>:ws:user:<userId>` is a Redis Hash owned by Realtime and consumed by
the phase-6 router. Fields are `nodeId`, `connectionId`, `sessionId`, and
`expiresAt`; the key also has a TTL. Lua atomically registers, compare-renews,
and compare-deletes the lease. An old connection cannot renew or delete a new
owner. Redis failure fails the handshake or closes an established connection;
online state is never treated as durable message truth.

Realtime registers under `/relayim/services/realtime/<nodeId>/...` with an etcd
lease. The registration value is the configured public `ws://` or `wss://` URL,
which lets User API return a usable endpoint without exposing credentials.

## Message boundary in phase 5

The server assigns message ID/time and derives legacy missing
`clientMessageId` as `legacy:<connectionId>:<sequence>`. This only preserves old
client connectivity; phase 6 finalizes cross-reconnect idempotency. Permission
validation is real. The production publisher is intentionally unavailable, so
a validated send returns `PUBLISHER_UNAVAILABLE` with `success=false`; no fake
delivery acknowledgement is possible.

Shutdown first makes readiness fail, cancels and closes all connections, waits
for pumps through HTTP draining, compare-deletes routes, revokes the etcd lease,
and then closes RPC/Redis dependencies.
