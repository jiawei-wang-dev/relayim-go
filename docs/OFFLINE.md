# Offline synchronization and history

MySQL is the complete source of truth for messages, notifications, membership,
and `last_ack_message_id`. Redis is a rebuildable seven-day acceleration layer.
The Offline process owns the message Store consumer, notification Store
consumer, notification Outbox publisher, Canal projection, and authenticated
HTTP API; all are supervised by the same cancellation tree and readiness
requires every runner.

## Pull and ACK

The authoritative pull condition is `message_id > last_ack_message_id` for the
authenticated user/session membership. Pull never changes the cursor. After a
client durably saves the response it calls `POST /api/offline/messages/ack`.
ACK verifies that the target message exists in that session, uses
`GREATEST(last_ack_message_id, ?)` under a membership predicate, and returns the
stored value. A smaller/repeated ACK is successful, concurrent ACKs converge on
the maximum, and an unknown forward boundary is rejected. ACK updates only the
authenticated member's `user_session` row. It never deletes the session-wide
Redis history used by other members; the shared ZSet/Hash is pruned solely by
the seven-day retention boundary during projection writes.

Because summaries and unread counts are recomputed from MySQL and reads do not
delete state, a process/client failure after reading but before returning or
ACKing cannot lose work. This is the selected pull-without-delete + ACK model;
there is no Processing state to become permanently stuck. The deprecated
`unreadOfflineCount` remains response metadata only.

## History

History uses the exclusive cursor `(beforeCreatedTime,beforeMessageId)` and the
matching predicate/order:

```sql
WHERE session_id = ?
  AND (created_time < ? OR (created_time = ? AND message_id < ?))
ORDER BY created_time DESC, message_id DESC
```

The limit is at most 100. Membership is checked before either cache or database
access. Hot Redis rows and MySQL rows are merged by `messageId`, sorted by the
same tuple, and trimmed; a Redis error falls back to MySQL. Phase-7 E2E records
an `EXPLAIN` using `idx_message_session_cursor` and covers same-millisecond and
seven-day-boundary rows.

## Notifications

Friend acceptance writes its durable notification and versioned notification
Outbox record in the same transaction. The Outbox publisher sends to
`notification-topic`; `relayim-notification-store-v1` persists idempotently by
unique `message_id`. The separate `relayim-notification-route-v1` name is
reserved for online delivery and is never shared with persistence.

Unread list/count and single, batch (maximum 100), and all-read updates always
bind `receiver_id` to signed Gateway identity. A path `userId` is only a
compatibility field and cannot grant access.
