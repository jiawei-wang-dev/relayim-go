# Event contracts

RelayIM uses typed JSON envelopes, validates before produce and after consume,
and encodes once. Unsupported versions and permanent malformed events go to a
safe dead-letter record; transient failures remain uncommitted. Delivery is
at-least-once with domain idempotency and does not claim Exactly Once.

| Topic | Event type/version | Kafka key | Producer | Consumer groups |
|---|---|---|---|---|
| `message-topic` | `relayim.message.accepted`, `relayim.message.delivery_ack`, `relayim.message.read_ack` / 1 | decimal `sessionId` | Realtime; RedPacket Outbox | `relayim-message-store-v1`, `relayim-message-route-v1` |
| `notification-topic` | `relayim.notification.created` / 1 | decimal `receiverId` | social notification Outbox | `relayim-notification-store-v1`; Route boundary reserved |
| `redpacket-claimed-topic` | `relayim.redpacket.claimed` / 1 | decimal `redPacketId` | Redis claim relay | `relayim-redpacket-settlement-v1` |

The common envelope has `eventId`, `eventType`, `version`, UTC `occurredAt`,
optional correlation/request IDs, and a typed `payload`. The compatibility
field named `traceId` is currently a correlation identifier; it is not an
OpenTelemetry span/trace context and no distributed-tracing claim is made.
Server-owned message payload
fields are message/client/session IDs, session/message types, sender/receiver,
content, reply ID, and UTC creation time. Notification payloads bind a unique
message ID to an authenticated receiver, type, content, and time. Claim payloads
bind claim/packet/receiver IDs, integer-cent amount, and receive time.

Receipt payload identities are server-owned: Realtime derives
`receiverUserId`/`readerUserId` from the authenticated Connection. Delivery
ACK contains message/session/receiver and server receive time; Read ACK contains
message/session/reader and server receive time. The Store Group processes them
after accepted messages in the same session-keyed partition. The Route Group
recognizes and skips receipt request events because post-persistence receipt
notifications use the existing Redis node Streams.

## Ordering, retry, and evolution

- message session keys preserve order within a Kafka partition; no global order
  is promised;
- Store and Route groups commit only after durable effect, successful stream
  append, duplicate recognition, or recorded permanent DLQ classification;
- Redis source Streams are ACKed after their downstream durable handoff;
- additive optional fields may remain in v1; required or semantic changes need
  a new version and consumer migration before producer rollout;
- secrets and credential-shaped extension names are rejected;
- no ghost reference topic is initialized. Compose creates exactly the three
  topics above, each with three partitions and local replication factor one.

Canonical JSON examples and size limits are in [events](EVENTS.md); operational
retention is in [deployment](DEPLOYMENT.md).
