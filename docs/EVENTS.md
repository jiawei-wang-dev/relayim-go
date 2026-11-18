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

## RedPacket claim event

Relay publishes `RedPacketClaimedEvent` version 1 to
`redpacket-claimed-topic`, keyed by decimal `redPacketId`. Its type is
`relayim.redpacket.claimed`; payload fields are server-owned `claimId`,
`redPacketId`, authenticated `receiverId`, cent `amount`, and UTC
`receivedAt`. The source Redis Stream is ACKed only after Kafka accepts the
validated encoded event.

Settlement uses consumer group `relayim-redpacket-settlement-v1`. The unique
`(red_packet_id,receiver_id)` record and balance-ledger business key absorb
at-least-once duplicates. Unsupported/malformed events and permanent state
conflicts are recorded by safe classification and payload digest; transient
database failures remain uncommitted for retry.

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
  `relayim-notification-store-v1` persists independently of chat messages.
  After persistence it may enqueue a best-effort `notification_new` refresh
  hint to the recipient's existing Realtime stream. The hint is not a second
  durable notification, and failure does not hold the Kafka offset.
  `relayim-notification-route-v1` remains reserved and is not started.
- RedPacket delivery is at-least-once and does not claim Exactly Once.
