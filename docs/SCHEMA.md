# RelayIM schema contract

## Source and execution

Ordered immutable migrations are the domain-schema source. Migration 2 creates
the baseline domain tables, migration 3 adds the phase-4 single-session
invariant, migration 4 adds RedPacket request/message uniqueness, recoverable
Outbox claims, and balance-ledger business-effect uniqueness, and migration 7
adds message receiver identity, delivery receipts, and the independent
composite read cursor. The runner splits ordinary MySQL DDL without enabling
the driver's
`multiStatements` option, serializes runners with an advisory lock, and records
checksums. Applied migration files must never be edited.

RelayIM stores money as signed `BIGINT` cents and timestamps as `DATETIME(3)` in
UTC. JSON is used only for typed event/notification payloads, never for money.

## Tables and idempotency boundaries

| Table | Responsibility | Key indexes / idempotency boundary |
|---|---|---|
| `user` | Account and profile | PK `user_id`; unique nullable `email` and `phone`; state/role/creation indexes |
| `user_balance` | Current balance in cents | PK `user_id`; non-negative check |
| `balance_log` | Immutable balance ledger | `(user_id,created_time,balance_log_id)` and unique `(user_id,type,related_id)` business effect |
| `apply_friend` | One reusable application state per directed pair | unique `(sender_id,receiver_id)`; sender/receiver status indexes |
| `friend` | Directed friendship state | unique `(user_id,friend_id)`; reverse and user/status indexes |
| `session` | Single/group/robot-compatible metadata | PK `session_id`; type/status index |
| `user_session` | Membership, role, offline ACK, and read cursor | PK `(user_id,session_id)`; session/status/member, ACK, and read indexes |
| `message` | Canonical persisted messages | PK `message_id`; unique sender/client key; composite history cursor |
| `message_delivery_receipt` | Single-chat client receipt confirmation | PK `(message_id,receiver_user_id)`; receiver/time index |
| `system_notification` | Durable notifications | unique `message_id`; receiver/read/time index |
| `red_packet` | Monetary aggregate and conditional state | unique sender/request and message IDs; version, refund/complete/expire fields; status/expiry index |
| `red_packet_receive` | Settled claims | unique `(red_packet_id,receiver_id)`; packet/time and receiver/time indexes |
| `outbox_event` | Transactional cross-system work | schedule, aggregate, event/time, and timeout-recoverable claim indexes |
| `dead_letter_event` | Redacted permanent-failure metadata | payload SHA-256 digest only; event/source/type indexes |
| `single_session_pair` | One single-chat session per unordered user pair | PK ordered `(user_low_id,user_high_id)`; unique `session_id` |

No generic `consumer_dedup` table is created in phase 2. Existing domains have
natural unique barriers. A later consumer may add one only after documenting
why no natural business key exists.

## Important rules

`message.client_message_id` is nullable. Old clients that omit
`clientMessageId` store SQL `NULL`; MySQL permits multiple NULL values in the
unique `(sender_id,client_message_id)` index. Empty strings are rejected. Phase
6 requires a non-empty value from new clients. Realtime derives
`legacy:<connectionId>:<sequence>` before persistence for old clients; this is
stable only within that connection, so reconnect retries may duplicate.

`MessageStoreConsumer` inserts the canonical event directly. Duplicate
`message_id` or sender/client keys are idempotent only when every stored field
matches the canonical identity; conflicting reuse is a permanent redacted DLQ
record. Transient MySQL errors remain uncommitted and retry.

The unique directed friend-application pair is the concurrency barrier. A
repeat updates or conditionally transitions the existing row rather than
creating a second effective request.

`last_ack_offline_sequence` starts at zero. Offline resolves the ACK's
message ID to its sequence in the same session, then updates both fields only
when the sequence advances. Pull uses `offline_sequence > last_ack_offline_sequence`
with `idx_message_session_offline`. Store acquires a per-session lock before
the insert to keep the sequence aligned with commit visibility. History uses the indexed composite
`(session_id,created_time,message_id)` predicate and order. Phase-7 MySQL E2E
confirms `idx_message_session_cursor` in `EXPLAIN`.

`last_read_message_id` is a separate cursor and starts at zero with a NULL
message-created time. ReadAck locks the active membership row and advances only
when the target `(created_time,message_id)` is later than the stored tuple.
`last_read_time` records the server receive time for the winning cursor. It
never reads or modifies `last_ack_message_id`.

Friend acceptance inserts its `system_notification` and notification
`outbox_event` in the same transaction. Outbox retries are at-least-once;
`system_notification.message_id` is the consumer idempotency barrier.

Dead letters store a digest, classification, static safe message, and routing
metadata—not raw payload. Model validation rejects credential-like error text.

The single-session pair stores users in ascending order and rejects equal or
reversed IDs. Concurrent friend acceptance relies on this database key and
reuses the winning session instead of racing on an application pre-check.

RedPacket send retries use unique `(sender_id,client_request_id)` and return the
winning aggregate/message IDs. Settlement uses unique
`(red_packet_id,receiver_id)`; send, receive, and refund ledgers use distinct
type values under unique `(user_id,type,related_id)`. These are idempotency
barriers for at-least-once recovery, not an Exactly Once claim.

## Rollback policy

`000002_create_domain_schema.down.sql` drops all 13 tables in reverse order. It
is not executed automatically: MySQL DDL commits implicitly and destructive
rollback would erase identity, message, and money data. It is only for an
explicitly disposable database. Production rollback uses a forward corrective
migration after backup/restore planning.
