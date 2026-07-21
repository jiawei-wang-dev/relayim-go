# Versioned events

## Canonical message event

RelayIM publishes one typed JSON event for every accepted chat message. The
topic is exactly `message-topic`; the Kafka key is the decimal `sessionId`.
The envelope type is `common/event.MessageEvent`, not a map or a JSON string
inside JSON.

```json
{
  "eventId": "message-event-2079000000000000001",
  "eventType": "relayim.message.accepted",
  "version": 1,
  "occurredAt": "2026-07-22T00:00:00Z",
  "traceId": "client-message-42",
  "requestId": "client-message-42",
  "payload": {
    "messageId": 2079000000000000000,
    "clientMessageId": "client-message-42",
    "sessionId": 100,
    "sessionType": 0,
    "senderId": 10,
    "receiverId": 11,
    "messageType": 1,
    "content": "example",
    "createdTime": "2026-07-22T00:00:00Z"
  }
}
```

`eventId`, `messageId`, sender identity, and both timestamps are server-owned.
Version 1 accepts single and group sessions, validates required fields in one
central function, rejects unknown JSON fields and sensitive extension names,
and limits content to 64 KiB. Unsupported versions and malformed payloads are
permanent failures: consumers write only the SHA-256 payload digest and safe
classification to `dead_letter_event`, then commit that poison record.

Encoding occurs once before publication. `KPushBytes` exists specifically to
publish those validated bytes without Base64 or a second JSON string layer.
Consumers decode exactly once into `MessageEvent`.

## Evolution rules

- Additive compatible fields remain optional within version 1.
- A semantic or required-field change creates a new version and a migration
  plan before producers emit it.
- Consumers reject unknown versions; they never silently reinterpret them.
- Passwords, tokens, verification codes, credentials, and credential-shaped
  extension keys are forbidden.
- Notification version 1 uses `relayim.notification.created` on
  `notification-topic`, keyed by authenticated receiver ID. Friend acceptance
  is a real transactional-Outbox producer and
  `relayim-notification-store-v1` persists independently. Online delivery keeps
  the distinct `relayim-notification-route-v1` boundary and never shares Store
  offsets.
