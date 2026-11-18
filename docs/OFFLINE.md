# Offline synchronization and history

MySQL is the complete source of truth for messages, notifications, membership,
and the Offline cursor. Redis is a rebuildable seven-day acceleration layer.
The Offline process owns the message Store consumer, notification Store
consumer, notification Outbox publisher, Canal projection, and authenticated
HTTP API; all are supervised by the same cancellation tree and readiness
requires every runner.

## Pull and ACK

Pull reads `offline_sequence > last_ack_offline_sequence` in ascending sequence
order for the authenticated membership. The Store Consumer allocates the
MySQL auto-increment sequence under a per-session transaction lock, so a
second writer for that session cannot commit a later position first. Gaps
between sequence values are valid. A client durably saves a pulled page, then
submits the last item’s `messageId` to `POST /api/offline/messages/ack`.
The server resolves that ID to its session sequence and conditionally advances
the two stored fields together. Older or repeated positions are idempotent.
The returned `lastAckMessageId` is opaque and can decrease numerically when
a smaller Snowflake ID was persisted later. Offline ACK affects one member.
The shared ZSet/Hash is pruned by retention during projection writes.

Migration 000008 resets old Offline ACKs once to replay existing history.
Clients should discard queued pre-upgrade ACKs, deduplicate this replay by
`messageId` and ACK the final item of each durably saved page. Stop existing message writers and Offline API
instances before migrating, then deploy the updated services together.

Because summaries and unread counts are recomputed from MySQL and reads do not
delete state, a process/client failure after reading but before returning or
ACKing cannot lose work. This is the selected pull-without-delete + ACK model;
there is no Processing state to become permanently stuck. The deprecated
`unreadOfflineCount` remains response metadata only.

## Restoring the requester's own reading state

`GET /api/offline/data?idFormat=string` preserves the existing summary fields
(`SessionID`, `LastMessageID`, `Content`, `CreatedTime`, `Unread`) and adds:

- `lastReadMessageId`: the authenticated member's own read position (0 if unset).
- `lastReadMessageCreatedTime`: UTC message time, omitted when no read position exists.
- `unreadMessageCount`: incoming messages after that composite read position;
  the requester's own messages do not count. Single and group sessions both use
  independent member cursors. Inactive memberships/sessions are excluded.

Legacy `Unread` continues to mean Offline synchronization backlog, including
messages not yet acknowledged as durably synchronized; it is not chat unread.
A single SQL statement snapshots the latest position, own cursor and both
counts. It uses existing indexes and fields; no migration or per-message read
receipt is added. Exact counts are query-time work, not a large-group aggregate
optimization. The existing summary service limit remains 100 sessions.

The browser restores this state on login/refresh/reconnect even for unopened
conversations. Local message pages do not replace the full server count. Live
messages beyond the summary boundary are added once, and older HTTP snapshots
cannot roll back an already confirmed Read Cursor. ReadAck results refresh the
authoritative summaries; missed results are retried by the durable receipt
queue. Offline/IndexedDB sync positions are never used to mark messages read.
As with the independent Store/Route groups, badges are an eventually consistent
projection; a refresh reconciles durable state rather than proving no event is
currently in flight.

## History

### Additive session pagination and own reading window

`GET /api/offline/sessions?afterSessionId=0&limit=100` returns
`items`, `nextSessionId` and `hasMore`. The caller is derived from authenticated
identity; `limit` is 1–100 and the cursor is a nonnegative exact int64. Pages use
stable ascending session IDs, so changes to a conversation's latest message do
not move it across pagination boundaries. New memberships inserted behind a
previously consumed cursor appear on the next refresh; this is not a global
snapshot token. The legacy `/data` list and its ordering/shape remain unchanged.
Use `idFormat=string` for exact browser IDs, including `nextSessionId`.

`GET /api/offline/read-window?sessionId=...&limit=40` validates active membership,
reads that user's persisted Read Cursor, locates the first incoming message
after the composite cursor, and returns it with subsequent context in ascending
History order. The response includes `messages`, `lastReadMessageId` and optional
`lastReadMessageCreatedTime`. Both endpoints are read-only; neither substitutes
for Offline ACK or ReadAck. No new MySQL schema or conversation sequence is used.

History uses the exclusive cursor `(beforeCreatedTime,beforeMessageId)` and the
matching predicate/order:

```sql
WHERE session_id = ?
  AND (created_time < ? OR (created_time = ? AND message_id < ?))
ORDER BY created_time DESC, message_id DESC
```

The limit is at most 100. After membership validation, an indexed MySQL query
selects the ordered page of message IDs. Redis supplies exact-ID bodies with
one HMGET. A single MySQL batch query fills any misses and the response follows
the original SQL order. Phase-7 E2E records
an `EXPLAIN` using `idx_message_session_cursor` and covers same-millisecond and
seven-day-boundary rows.

### Single-chat ACK state recovery

History enriches only single-chat messages sent by the authenticated requester.
The server derives the unique peer from the active `session`/`user_session`
membership. Once all page bodies are assembled, History performs at most one receipt query
for all applicable message IDs and one query for that peer's read cursor:

```sql
SELECT message_id, delivered_at
FROM message_delivery_receipt
WHERE receiver_user_id = ? AND message_id IN (...)
```

The response adds optional `delivered`, `deliveredAt`, and `read` fields to the
requester's outbound single-chat messages. `read` compares each message with
the peer cursor using the same `(created_time,message_id)` ordering as History.
Read implies delivery, so a message at or before the read cursor has
`delivered=true` even if a legacy/missed receipt is absent; `deliveredAt` is
omitted unless a real receipt supplies it. History does not return per-message
`readAt`, because `user_session.last_read_time` describes the latest cursor
advance rather than the read time of every preceding message.

Inbound messages and group History omit these status fields. A receipt/read
database failure fails History instead of being misreported as `false`. Redis
continues to cache message bodies only; MySQL receipts and read cursors remain
the ACK source of truth. Offline Pull uses its own synchronization position.

For browser message APIs, append `?idFormat=string` to History, Offline Data,
Pull or ACK. The response emits message and session identifiers as decimal
strings. The request bodies accept both decimal strings and exact JSON integers.

## Notifications

Friend acceptance writes its durable notification and versioned notification
Outbox record in the same transaction. The Outbox publisher sends to
`notification-topic`; `relayim-notification-store-v1` persists idempotently by
unique `message_id`. Only after the write succeeds, the same handler may send
a best-effort `notification_new` hint through the current Realtime route.
It includes only the notification ID, not the content. When offline or when
the hint is lost, reconnect and periodic unread queries reconcile with the
stored state. The reserved `relayim-notification-route-v1` group is not required.

Unread list/count and single, batch (maximum 100), and all-read updates always
bind `receiver_id` to signed Gateway identity. A path `userId` is only a
compatibility field and cannot grant access.
