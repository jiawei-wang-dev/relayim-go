# Reliable multi-node messaging

## Publish and idempotency

After WS authentication and one User RPC permission check, Realtime constructs
the server-owned message and publishes exactly one canonical event to
`message-topic`, keyed by `sessionId`. A synchronous publish deadline is
mandatory; Kafka failure returns a failed ACK.

For `(senderId,clientMessageId)`, Redis stores a long-lived canonical proposal,
a short publish-owner lease, and the accepted canonical event. Concurrent
retries receive `DUPLICATE_IN_PROGRESS`; accepted retries receive the original
message ID/time and `DUPLICATE`. Reusing the client ID for different intent is
rejected. A crash after Kafka accepts but before the accepted marker can cause
the same canonical event to be published again after lease expiry; database
keys make this safe. Legacy clients get
`legacy:<connectionId>:<sequence>`, which cannot deduplicate reconnect retries.

MySQL independently enforces primary `message_id` and unique
`(sender_id,client_message_id)`. The system is at-least-once with idempotent
business effects; it does not claim Kafka Exactly Once.

## Independent Kafka groups

| Consumer group | Responsibility |
|---|---|
| `relayim-message-store-v1` | Offline owns this group: validate and idempotently insert MySQL `message`; record permanent poison/conflict metadata in `dead_letter_event` |
| `relayim-message-route-v1` | Resolve online targets and append per-node Redis Stream entries |

The groups each receive the same event. A transient MySQL, RPC, Redis, or Kafka
error is returned and retried before offset commit. Permanent malformed events
are committed only after their redacted dead-letter record succeeds.

`sessionId` preserves partition order only within the current partition set.
There is no global ordering between sessions or target users. Do not change the
topic partition count casually: existing keys may map to new partitions, so an
expansion requires a recorded drain/cutover boundary where per-session order is
allowed to restart.

## Routing and node Streams

Single chat routes only to the receiver. Group chat calls
`GetGroupMemberIds` once, enforces a configured maximum, deduplicates members,
and excludes the sender because its accepted ACK is the local echo. Each valid
online lease produces an entry in
`<namespace>:realtime:deliver:<nodeId>` containing message ID, target user ID,
connection ID, and the original event bytes. Offline or expired routes do not
block the independent Store group.

Every Realtime node consumes only its Stream using group
`relayim-realtime-delivery-v1` and a unique process consumer name. It verifies
the current local connection ID and enqueues through the connection's bounded
write pump. It XACKs only after enqueue. A missing/replaced connection is
ACKed because MySQL remains authoritative and phase 7 Offline sync can recover
it. Queue pressure first leaves the item pending and closes the slow client.

`XAUTOCLAIM` reassigns idle Pending entries after a node crash. Invalid or
retry-exhausted Stream entries are copied to a node DLQ Stream with only IDs,
reason, time, and payload digest before ACK. Redis/XADD/XACK failures are
returned; a Router retry may create duplicate Stream entries, and clients must
deduplicate by `messageId`.

The node process owns these Stream keys. Successfully acknowledged entries are
deleted after XACK so the online transport does not grow forever. The
operational DLQ Stream is approximately capped at 10,000 entries per node; it
is not message truth, because the independent Store group persists MySQL first
or continues retrying until it does.

## Lifecycle and observability

Realtime readiness requires Redis, User RPC, Kafka topic access, its Stream
group, and etcd registration. The Message Worker now owns only the Route group;
Offline owns the final Store wiring plus notification and Canal runners. Shutdown stops readers,
waits in-flight handlers, closes Kafka readers, closes the synchronous producer
(including flush errors), then closes RPC/Redis dependencies. Expanded SQL
statement logging is disabled in the Worker because message content is a bind
parameter; operational logs contain classifications and IDs, never content.
