# RedPacket reliability

Status: **frozen by user request (2026-11-16)**. This document describes retained
historical implementation, not an active development plan or an attribution of
personal work. No new RedPacket features, business fixes or schema changes are
included in the current IM improvement round. Existing regression tests remain.
The process entrypoint only adopts the shared RPC signing configuration needed
to remain compatible with the secured User RPC server; its business logic is
unchanged. Freeze does not disable or remove existing endpoints. Do not expose
this demonstration module as a production payment system.

## Financial invariants

All amounts are signed `int64` cents; API decimal strings are parsed without
floating point. Every allocated share is at least one cent and the allocation
sum equals `total_amount`. A terminal packet satisfies
`received_amount + refunded_amount = total_amount` and cannot transition
between `completed` and `expired`.

The state machine is `active (0) -> completed (1)` or `active (0) -> expired
(2)`. MySQL is the financial source of truth. Redis is a recoverable
high-concurrency projection and work queue.

## Send and Outbox

Send authenticates the Gateway identity, verifies active session membership,
conditionally debits `user_balance`, creates `red_packet`, appends the send
ledger, and inserts `outbox_event` in one MySQL transaction. Unique
`(sender_id,client_request_id)` makes retries return the original packet and
message IDs without a second debit.

Publishers claim rows with `locked_by`/`locked_until` and `FOR UPDATE SKIP
LOCKED`. Expired claims are recoverable by another instance. Redis pool
initialization is one idempotent Lua operation; the canonical RedPacket chat
message is then published to `message-topic`. Kafka failure retains the Outbox
for retry. The API response means only that the local financial transaction
committed, not that every downstream system completed.

## Redis keys and ownership

| Key suffix | Type | Writer / deletion authority |
|---|---|---|
| `redpacket:<id>:pool` | List of cent shares | Outbox initializes; claim Lua pops; settlement/expiration cleans |
| `redpacket:<id>:records` | Hash `receiverId -> cents` | Claim Lua writes; terminal cleanup deletes |
| `redpacket:<id>:meta` | Hash with status/expiry | Outbox initializes; claim Lua updates; terminal cleanup deletes |
| `redpacket:expire` | ZSet by expiry milliseconds | Outbox schedules; expiration mover/reaper owns |
| `redpacket:expire:processing` | ZSet by recovery deadline | expiration mover/reaper owns |
| `redpacket:receive:stream` | Stream | claim Lua appends; relay ACKs/deletes after Kafka publish |
| `redpacket:receive:dlq` | Stream | relay records safe poison classifications |
| `redpacket:expire:lock` | String owner token | expiration scheduler compare-renews/deletes |

Pool, records, and metadata TTL exceed validity plus the processing recovery
window. The current supported Redis deployment is the single primary in
Compose. Claim Lua touches packet-local keys and the shared receive Stream, so
Redis Cluster multi-slot execution is intentionally unsupported until a
compatible stream partitioning design is introduced.

## Claim, settlement, and expiration

One Lua script checks state and duplicate receiver, pops exactly one server
allocated amount, records it, and appends the typed claim to the Stream. The
client never supplies an amount. The relay uses a consumer group, Pending,
`XAUTOCLAIM`, publish-before-ACK, bounded delivery attempts, and a safe DLQ.

The Kafka settlement consumer inserts the unique receive record, credits the
recipient, appends the receive ledger, and conditionally advances aggregate
amount/count/version in one transaction. Duplicate events return success
without another credit. Permanent conflicts go to the SQL dead-letter store;
transient database failures remain retryable.

Expiration atomically moves due work from `expire` to `processing`. Under an
owner-token lock it locks the packet row, computes the remaining amount from
MySQL, credits the sender, inserts the unique refund ledger, and conditionally
marks the packet expired. A Reaper returns timed-out processing entries. Lock
ownership is checked before each packet; compare-and-renew/delete cannot alter
another owner's lock.

This design does not claim Kafka Exactly Once. It provides at-least-once work
delivery with unique business keys, conditional state transitions, and a
single-refund business effect.

## Failure boundaries

- Redis success followed by Kafka failure is safe because initialization is
  idempotent and Outbox remains pending.
- Kafka success followed by Outbox state failure may republish; canonical
  message idempotency absorbs the duplicate.
- Relay failure leaves a Pending Stream entry for reclaim.
- Settlement crashes retry against the unique receive and ledger keys.
- Scheduler crashes leave `processing` work for Reaper recovery.
- Redis terminal cleanup is idempotent. A cleanup outage can retain stale
  cache state but cannot roll back or duplicate MySQL money effects.
