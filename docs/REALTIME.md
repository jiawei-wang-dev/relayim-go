# Realtime WebSocket lifecycle

Phase 5 established authenticated connection lifecycle at `GET /ws/chat`.
Phase 6 connects that boundary to canonical Kafka publication and per-node
Redis Stream delivery.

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
the replacement. Before handling every client business frame, the read pump
checks the current Redis route owner. A connection replaced on another node is
therefore rejected on its next send instead of remaining authorized until its
lease-renew interval.

The handshake also binds a session validator to the exact access JTI and token
expiry. Every inbound business frame and every route-renew tick rechecks it
with a deadline. Logout, password-change revocation, single-login replacement,
access rotation and expiry close an established socket with code 1008. Idle
connections are detected within the route-renew interval plus check timeout
(defaults: 30s + 3s); this is bounded revocation, not an instantaneous broadcast.
Already in-flight operations are not rolled back. The browser asks for a new
login after this close and retains durable pending work for that account.

Before dispatching to RPC/Kafka, Redis Lua enforces separate per-user message
and receipt windows across nodes and reconnects. Defaults are 20 chat frames
and 60 ACK frames per one-second window, configured by
`RELAYIM_REALTIME_MESSAGE_RATE` and `RELAYIM_REALTIME_RECEIPT_RATE`.
`RATE_LIMITED` preserves request correlation; Redis failures fail closed with
`DEPENDENCY_UNAVAILABLE`. Fixed windows may allow adjacent-window bursts;
these are admission limits, not a strict sliding-window bandwidth guarantee.

Only `writePump` calls the socket write API. Business frames, errors, ACKs,
protocol Ping, and Close therefore cannot write concurrently. `readPump` owns
all reads, enforces the size limit, installs Pong deadline renewal, binds sender
identity, calls User RPC with a deadline, and enqueues the result. A full queue
closes the slow client; business frames are never silently dropped.

## Online route lease

`<namespace>:ws:user:<userId>` is a Redis Hash owned by Realtime and consumed by
the phase-6 router. Fields are `nodeId`, `connectionId`, `sessionId`, and
`expiresAt`; the key also has a TTL. Handshake upgrades the socket, constructs
and registers the local connection, and only then publishes the Redis route.
A route-registration failure compare-removes and closes the local connection.
Lua atomically registers, compare-renews,
and compare-deletes the lease. An old connection cannot renew or delete a new
owner. Redis failure fails the handshake or closes an established connection;
online state is never treated as durable message truth.

Realtime registers under `/relayim/services/realtime/<nodeId>/...` with an etcd
lease. The registration value is the configured public `ws://` or `wss://` URL,
which lets User API return a usable endpoint without exposing credentials.

## Message publish and delivery

The server assigns message ID/time and derives a missing `clientMessageId` as
`legacy:<connectionId>:<sequence>`. Realtime reserves message identity via
User RPC before publish, with a Redis lease and accepted-event cache. Kafka
publish success or a previously stored message establishes acceptance. The
canonical event is keyed by session on `message-topic` for independent Store
and Route groups. Retries can replay the same event identity.

PusherManager uses the existing kafka-go dependency with synchronous
`RequireAll` publication and `Hash` balancing. Merely enabling kq's synchronous
executor mode is insufficient: its raw Writer defaults to `RequireNone`.
SendAck therefore waits for the broker's ISR acknowledgement, not just a
successful local socket write. A timeout remains an unknown outcome, retried
under the same durable identity. Local Compose has replication factor one;
`acks=all` does not make that a replicated production cluster.

The accepted-event cache uses the `:accepted:v2` suffix. Old `acks=0` cache
entries are not trusted as broker acceptance; retries recover the original
identity from MySQL and take the confirmed publication path. Old cache keys
expire normally without a destructive namespace flush.

Upgrading from the old LeastBytes producer changes key-to-partition affinity.
Stop old producers and drain old Store/Route consumer work before deploying
the new producers. Keep the partition count fixed during this transition;
adding partitions also requires an ordering-aware migration. This is not an
online mixed-producer ordering guarantee. See the upstream
[Writer acknowledgement contract](https://pkg.go.dev/github.com/segmentio/kafka-go#Writer).

Realtime and User RPC share `RELAYIM_INTERNAL_IDENTITY_SECRET` for message
identity reservations. Browser connections can request the
`relayim.string-ids.v1` subprotocol. With the existing opt-in query token
mode, a native browser WebSocket can authenticate using `access_token`.

Each node consumes `<namespace>:realtime:deliver:<nodeId>` with a unique
consumer name. A Stream entry is delivered only when user and connection ID
still match the local ChannelManager, and only through the bounded write pump.
Successful enqueue precedes XACK; idle Pending entries use XAUTOCLAIM after a
node failure. If Redis already advertises the exact local connection while its
handshake has not yet reached local readiness, the consumer leaves the entry
Pending; it ACKs only after delivery or after route ownership genuinely moves
or expires.

Shutdown first makes readiness fail, stops the node Stream consumer, cancels
and closes all connections, waits for pumps through HTTP draining,
compare-deletes routes, revokes the etcd lease, flushes/closes the synchronous
Kafka producer, and then closes RPC/Redis dependencies.
