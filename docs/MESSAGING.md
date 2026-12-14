# Reliable multi-node messaging

## Publish and idempotency

After WS authentication and one User RPC permission check, Realtime constructs
the server-owned message and publishes its canonical event to `message-topic`,
keyed by `sessionId` using Hash partitioning. Publication is synchronous with
`RequireAll` broker/ISR acknowledgements and a deadline. A Kafka failure returns
a failed ACK. Ambiguous outcomes can repeat the same canonical event.

For `(senderId,clientMessageId)`, MySQL reserves the canonical event via an
authenticated User RPC call before the first publish. Redis holds a short
publish-owner lease and caches accepted events. A retry after cache loss can
recover the original ID from either the stored message or the reservation.
A reservation still requires a successful Kafka publish. The stored message
already proves the earlier acceptance. Reusing the client ID for different
intent is rejected. An ambiguous publish can replay the same canonical event
and ID. Legacy clients get
`legacy:<connectionId>:<sequence>`, which cannot deduplicate reconnect retries.

MySQL independently enforces primary `message_id` and unique
`(sender_id,client_message_id)`. The system is at-least-once with idempotent
business effects.

## Independent Kafka groups

| Consumer group | Responsibility |
|---|---|
| `relayim-message-store-v1` | Offline inserts validated messages idempotently, persists verified receipts and read cursors, and records permanent failures in `dead_letter_event` |
| `relayim-message-route-v1` | Resolve online chat-message targets and append per-node Redis Stream entries. Skip ACK requests |

The groups each receive the same event. Required persistence and routing
operations retry before offset commit. Permanent malformed events are
committed only after their redacted dead-letter record succeeds.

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
write pump. For a live connection it XACKs after enqueue. A missing/replaced connection is
ACKed because MySQL remains authoritative and phase 7 Offline sync can recover
it. Queue pressure first leaves the item pending and closes the slow client.

`XAUTOCLAIM` reassigns idle Pending entries after a node crash. Invalid or
retry-exhausted Stream entries are copied to a node DLQ Stream with only IDs,
reason, time, and payload digest before ACK. Redis/XADD/XACK failures are
returned. [The router](../service/message/router.go) uses a bounded seven-day
Redis enqueue receipt keyed by target node, message, user, connection and
event digest. A new connection or changed receipt event remains eligible.
On a dead-letter transition the node checks the current pending owner before
writing and clearing work. Retries can still cause duplicate deliveries, so
clients deduplicate by `messageId`.

The node process owns these Stream keys. Successfully acknowledged entries are
deleted after XACK so the online transport does not grow forever. The
operational DLQ Stream is approximately capped at 10,000 entries per node; it
is not message truth, because the independent Store group persists MySQL first
or continues retrying until it does.

## Message ACK Semantics

RelayIM keeps five independent confirmation boundaries. None implies a later
boundary:

| Boundary | Meaning | Does not mean |
|---|---|---|
| SendAck (`type: "ack"`) | Realtime accepted the canonical message. First publication requires Kafka acknowledgement | MySQL stored it, the receiver got it, or the receiver read it |
| Redis Stream XACK | The node completed the queue item. Normal online delivery has enqueued it. Stale connections and terminal dead letters can also complete an item | The WebSocket peer received or read it |
| DeliverAck | A single-chat receiver client explicitly confirmed receipt | The user read it; group delivery state is not supported |
| ReadAck | A session member explicitly confirmed reading through a validated message position | The client durably synchronized every message |
| Offline ACK | A client confirmed how far it synchronized/persisted offline data | The user read through that position |

Incoming receipt frames are separate protocol objects, never chat content:

```json
{"type":"deliver_ack","messageId":100,"sessionId":200}
{"type":"read_ack","messageId":100,"sessionId":200}
```

Realtime immediately returns `deliver_ack_ack` or `read_ack_ack` only after the
ACK request event is accepted by Kafka. The Store Group later sends
`deliver_ack_result`/`read_ack_result` to the current requester after durable
processing; business rejection results carry the stable DLQ error code. This
keeps Kafka acceptance distinct from durable receipt/read state.

Realtime ignores any client-supplied user/receiver identity and binds the ACK
event to the authenticated Connection user. It publishes the versioned event
to the existing `message-topic` with the same decimal `sessionId` key. This
keeps the accepted message ahead of its later receipt event in that Kafka
partition. The Store Group validates the stored message and membership before
changing MySQL. Permanent invalid/nonexistent/mismatched/forbidden ACKs are
recorded in the existing safe DLQ. Transient persistence failures retry.
The subsequent online notifications and result frames are best-effort, with a
bounded attempt per target. A Redis error logs a warning and lets the Store
Consumer continue.

DeliverAck is single-chat only. `message_delivery_receipt` has primary key
`(message_id,receiver_user_id)`, preserves the first `delivered_at`, and makes
duplicates/concurrent repeats idempotent. After persistence, an online sender
notification uses Redis Route → node Stream → Realtime → Connection.Enqueue;
an offline sender does not fail or undo the receipt.

ReadAck supports single and group sessions. Each `user_session` row stores an
independent `last_read_message_id`, its `last_read_message_created_time`, and
`last_read_time`. The Store Group locks the membership row and compares the
same `(created_time,message_id)` tuple used by History, so delayed and
concurrent ACKs cannot move the cursor backward. A single-chat advance/repeat
notifies the other member with the persisted current cursor. Group ReadAck only
updates the reader's cursor: it does not fan out, count readers, or cache member
lists.

Read notifications include `messageCreatedTime` with the cursor's message ID.
The client can apply the composite cursor even when the exact target row is
outside the currently loaded page.

Offline synchronization stores a separate durable sequence and its associated
`last_ack_message_id`. ReadAck advances the existing History position.

Current scope is one user/one current connection, single-chat DeliverAck, and
single/group ReadAck with per-user cursors. It excludes multi-device ACK merge,
group DeliverAck, group read aggregation/member lists, and a new conv-seq or
sync-key system. Delivery remains at-least-once with idempotent business
effects; RelayIM does not claim Exactly Once.

### Recovering missed single-chat ACK notifications

Redis Route and node Streams provide immediate `delivery_ack`/`read_ack`
notifications while the other party is online. If the sender is offline or
misses that transient notification, reopening single-chat History reconstructs
the final state from MySQL: one batched `message_delivery_receipt` query for the
page and one peer `user_session` read-cursor query. Enrichment happens after
MySQL has selected the page and the cache/database have supplied its bodies.

This recovery is limited to the sender's own single-chat messages and exposes
`delivered`, optional receipt-backed `deliveredAt`, and `read`. It is not a
sync-key, Inbox, login-wide ACK replay, multi-device protocol, or group read
aggregation mechanism.

Browser clients can negotiate `relayim.string-ids.v1` on the WebSocket to
receive decimal string IDs. This applies to chat deliveries, SendAck and
receipt frames. Send, DeliverAck and ReadAck inputs accept decimal strings or
exact JSON integers. Kafka and Redis Stream event schemas retain integer IDs.

## Lifecycle and observability

Realtime readiness requires Redis, User RPC, Kafka topic access, its Stream
group, and etcd registration. The Message Worker now owns only the Route group;
Offline owns the final Store wiring plus notification and Canal runners. Shutdown stops readers,
waits in-flight handlers, closes Kafka readers, closes the synchronous producer
(including flush errors), then closes RPC/Redis dependencies. Expanded SQL
statement logging is disabled in the Worker because message content is a bind
parameter; operational logs contain classifications and IDs, never content.
