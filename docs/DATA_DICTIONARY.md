# Data dictionary

MySQL 8.0/InnoDB is the durable source of truth. Identifiers and monetary values
are signed `BIGINT`; money is always integer cents. Application timestamps are
UTC and SQL timestamps use `DATETIME(3)`. Exact DDL is authoritative in
`migrations/` and is protected by schema contract tests.

| Table | Purpose | Identity / idempotency | Principal indexes |
|---|---|---|---|
| `user` | account/profile | `user_id`; unique email/phone | state, role, created cursor |
| `user_balance` | current cent balance | `user_id` | primary key |
| `balance_log` | immutable money effects | `balance_log_id`; unique user/type/related effect | user/time cursor, related ID |
| `apply_friend` | directed application state | `apply_friend_id`; unique sender/receiver | sender/status, receiver/status |
| `friend` | directed relationship/block state | unique user/friend | reverse and user/status |
| `session` | single/group session | `session_id` | type/status |
| `user_session` | membership, offline ACK, and independent read cursor | user/session | session/status, offline ACK, composite read cursor |
| `message` | durable accepted messages, including single receiver identity | `message_id`; unique sender/client ID | session composite cursor, receiver/time |
| `message_delivery_receipt` | idempotent single-chat delivery fact | message/receiver | receiver/delivery time |
| `system_notification` | durable notification | `id`; unique event `message_id` | receiver/read/time |
| `red_packet` | packet aggregate in cents | `red_packet_id`; unique sender/request and message | session, sender, status/expiry |
| `red_packet_receive` | settled claim | unique packet/receiver | packet/time, receiver/time |
| `outbox_event` | transactionally pending event | `event_id` | due/claim and aggregate |
| `dead_letter_event` | safe poison metadata | `id` | event, source, type/time |

Migration 3 also creates `single_session_pair`, an invariant table keyed by
ordered `(user_low_id,user_high_id)` and uniquely bound to one session. It is a
structural helper, not one of the eleven compatibility business tables or the
two reliability tables counted in the phase-2 contract.

## State and cursor rules

- `user_session.last_ack_offline_sequence` advances monotonically.
  `last_ack_message_id` identifies the message at that sequence.
- `user_session.last_read_message_id` is independent from Offline ACK and is
  ordered by `(last_read_message_created_time,last_read_message_id)` under a
  locked membership row.
- history ordering is `(created_time DESC,message_id DESC)` and uses the same
  composite index and cursor.
- `client_message_id` is optional for legacy clients; when present, its
  `(sender_id,client_message_id)` uniqueness is the retry barrier.
- RedPacket invariant: `received_amount + refunded_amount <= total_amount`, all
  counts and amounts are nonnegative, and each claimed amount is at least one
  cent.
- Outbox rows are claimed in bounded batches with lease expiry; dead letters
  contain a SHA-256 payload digest, never the raw rejected payload.

## Redis data

All keys are prefixed by the configured namespace (default `relayim`) and are
constructed by centralized builders.

| Pattern | Type | Owner / lifecycle |
|---|---|---|
| `relayim:access_token:<jti>`, `refresh_token:<digest>` | String | auth session TTL and rotation |
| `relayim:user:access:<id>`, `user:refresh:<id>` | Set | auth revocation indexes |
| `relayim:ws:user:<id>` | Hash | Realtime leased route; compare renew/delete by connection ID |
| `relayim:realtime:deliver:<node>` and `:dlq` | Stream | Message Route / owning Realtime node; Pending recovery |
| `relayim:message:dedupe:<sender>:<digest>:accepted` / `:lock` | String | Realtime accepted-event cache and publish lease |
| `relayim:offline:session:<id>:ids|payload` | ZSet/Hash | Offline seven-day hot projection |
| `relayim:redpacket:<id>:pool|records|meta` | List/Hash/Hash | RedPacket claim state with bounded retention |
| `relayim:redpacket:expire`, `:expire:processing` | ZSet | expiration scheduler/reaper |
| `relayim:redpacket:receive:stream`, `:receive:dlq` | Stream | durable claim relay and safe poison records |
| `relayim:redpacket:expire:lock` | String | owner-token compare-delete scheduler lock |

Redis is not the monetary or message source of truth. Key expiry and deletion
authority are detailed in the owning service documents.
