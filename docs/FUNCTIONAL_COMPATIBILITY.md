# Functional Compatibility Baseline

## Compatibility policy

RelayIM-Go will preserve the reference project's public HTTP paths, request/response fields, six User RPC methods, table names, and core business semantics where they are safe. Security and reliability defects are corrected even when that requires additive fields or stricter identity handling. Such changes will be documented before contract generation in phase 2.

Status terms:

- **Preserve**: rebuild the external behavior with the same contract.
- **Preserve + fix**: retain the capability/path but replace unsafe or unreliable internals.
- **Additive fix**: add a field/endpoint/table needed to make an existing feature correct.
- **Excluded**: deliberately not part of this rebuild.

## Capability matrix

| Area | Reference behavior | RelayIM target | Compatibility | Planned phase |
|---|---|---|---|---:|
| Shared responses/errors | Common envelope and `ErrorCode`; panic used for business flow | Same envelope/error meanings; explicit error returns; boundary recover only | Preserve + fix | 1 |
| Cross-model transaction | `WithTransaction` and context-bound session | Retain pattern, require every participating model to use one session | Preserve + fix | 1/4/8 |
| Distributed IDs | Snowflake utility | Configured unique node ID, validated at startup and tested across instances | Preserve + fix | 1 |
| Kafka producer manager | Per-topic pushers | Lifecycle-managed producer, typed events, returned errors | Preserve + fix | 1/6 |
| etcd registration/discovery | HTTP leases and Gateway watch | RelayIM keys, full initial load, watch recovery, lease-safe shutdown | Preserve + fix | 1/3 |
| Gateway routes | `/api/user`, `/api/contact`, `/api/group`, `/api/offline`, `/api/chat/redPacket` | Same prefixes; remove AI route | Preserve except excluded AI | 3 |
| Gateway auth | Redis lookup of client token, inject `X-User-Id` | Verify signed Access Token and Redis session; overwrite spoofed identity | Preserve + fix | 3 |
| Registration | Creates user/balance/session-related state | Same business result with secure password hash and transactional writes | Preserve + fix | 3 |
| Password/code login | Password or testable verification code | Same endpoints; secure hashing, test adapter, atomic token rotation | Preserve + fix | 3 |
| Access/refresh token | Stateful Redis tokens | Correct four-way index, signed access token, random refresh token, rotation | Preserve + fix | 3 |
| Logout | Deletes partial refresh/WS state | Revoke active access and refresh tokens immediately | Preserve + fix | 3 |
| Profile/password/avatar | Existing user endpoints | Same endpoints with authenticated identity and validation | Preserve + fix | 3 |
| MinIO upload URL | Presigned upload | Configured bucket/public URL, object/content/size/expiry validation | Preserve + fix | 3/9 |
| Balance/list | Query current balance and ledger | Same endpoints; authenticated ownership/authorization | Preserve + fix | 3 |
| Friend search/application | Existing contact paths | Same paths and status semantics | Preserve | 4 |
| Accept/reject application | Writes friend/session relations and notifications | One MySQL transaction; idempotent state transition | Preserve + fix | 4 |
| Delete/block/unblock | Directed friend status | Keep semantics; invalidate validation caches correctly | Preserve + fix | 4 |
| Single-chat session | Session plus two `user_session` rows | Same model and IDs, atomic creation | Preserve + fix | 4 |
| Group creation/membership | Session-based group, role in `user_session` | Preserve model and API, enforce operator identity/role | Preserve + fix | 4 |
| Group lists/counts | Existing list/count APIs | Batch/JOIN assembly, no per-row RPC/query loop | Preserve + fix | 4 |
| User RPC | Six methods from `user.proto` | Preserve method names and wire meanings | Preserve | 2/4 |
| WS endpoint | `/ws/chat` | Same path, Access Token handshake required | Preserve + fix | 5 |
| WS sender identity | Client supplies user/sender ID | Identity derived from authenticated session; client value ignored/rejected | Security correction | 5 |
| WS connection manager | One in-memory connection per user | Connection ID/epoch, one read pump, one write pump, bounded queue | Preserve + fix | 5 |
| WS heartbeat | Text ping/pong plus deadlines | Protocol Ping/Pong and deadlines; optional compatible text heartbeat | Preserve + fix | 5 |
| Message validation | User RPC checks single/group permission | Preserve checks and bind sender to connection identity | Preserve + fix | 5 |
| Message identifiers | Server Snowflake ID/time | Server ID/time plus client-supplied `clientMessageId` | Additive fix | 6 |
| Kafka chat pipeline | Entry double-writes store/push topics | One canonical `message-topic`, keyed by session ID, two consumer groups | Reliability correction | 6 |
| Multi-node delivery | Shared group consumes then checks local map | Router resolves node and writes `realtime:deliver:<nodeId>` Stream | Reliability correction | 6 |
| Message persistence | Offline consumer exists but is not started | Started and supervised `MessageStoreConsumer`, idempotent insert, retries/DLQ | Preserve + fix | 6/7 |
| Notification persistence | Consumer exists but is not started | Started and supervised, idempotent by message/event ID | Preserve + fix | 7 |
| Canal hot cache | Insert handler exists but is not started | Supervised runner, reconnect/backoff, explicit ACK/rollback/error path | Preserve + fix | 7 |
| Seven-day hot history | Redis ZSet plus MySQL fallback | Same storage split with stable payload/message identity | Preserve + fix | 7 |
| Historical pagination | Time-only cursor | `(created_time,message_id)` composite cursor | Additive fix | 7 |
| Offline summary | Redis hashes deleted during read | Pending/ACK model; read does not destroy unacknowledged state | Reliability correction | 7 |
| Offline messages | Latest N selected from unread count | `messageId > lastAckMessageId`; keep old fields as deprecated fallback | Preserve + additive fix | 7 |
| Offline ACK | Missing | Add ACK endpoint and monotonic stored cursor | Additive fix | 7 |
| Notification read APIs | List/count/single/batch/all read | Preserve paths and ownership checks | Preserve + fix | 7 |
| Send red packet | Balance debit and packet row in local transaction, then Redis/Kafka | Add Outbox to the same transaction; idempotent initialization/publish | Preserve + fix | 8 |
| Normal/random allocation | Normal works; random can loop forever at tight bounds | Bounded algorithm, min 1 cent, exact sum | Preserve + fix | 8 |
| Receive red packet | Redis Lua claim then Kafka publish | Lua atomically claims and appends Redis Stream event; relay is retryable | Preserve + fix | 8 |
| Claim settlement | Consumer writes record/balance non-atomically and ignores errors | One MySQL transaction plus unique idempotency barrier | Preserve + fix | 8 |
| Completion | Kafka event updates status and clears Redis | Conditional idempotent transition; retryable cleanup | Preserve + fix | 8 |
| Expiration/refund | Removes schedule before Kafka publish | Move to processing, publish/settle/ACK, reaper retries; one refund transaction | Preserve + fix | 8 |
| Docker/local operations | Missing | Pinned Compose stack, migrations, topic/bucket/Canal init, health/readiness | Add missing runtime | 9 |
| AI API/robot reply | Inconsistent scaffold only | Not built or routed; enum may remain for compatibility | Excluded | — |
| Moments/new contacts/media/LLM/MCP/RAG | Not part of established core | Not added | Excluded | — |

## Contract change guardrails

1. Existing non-AI routes remain present unless a later documented conflict makes that impossible.
2. User identity may still appear in legacy request shapes, but authorization uses the trusted identity from Gateway/WS authentication.
3. The offline ACK endpoint and optional cursor/client message fields are additive bug fixes.
4. Internally, duplicate/mismatched topics are consolidated; clients do not observe Kafka topic names.
5. `SessionTypeRobot` may remain in enums and schemas, but no AI service or hard-coded robot account is introduced.
6. Any phase-2 contract deviation must be recorded in a dedicated API compatibility document before generated code is committed.

## Phase-2 evidence

- Contract tests assert the 42-route non-AI baseline, the additive ACK route,
  absence of AI routes, and all six User RPC descriptors.
- MySQL 8.0 tests assert empty initialization, repeat execution,
  table/column/index presence, and required unique barriers.
- Generated HTTP/RPC boundaries return explicit not-implemented errors;
  declaring a contract does not mark later business behavior complete.
- `docs/API_COMPATIBILITY.md` and `docs/SCHEMA.md` freeze phase-2 additions.

## Phase-3 evidence

- All 13 User account/profile/auth/balance/upload routes are implemented behind
  Gateway identity; later route groups remain explicit unavailable boundaries.
- JWT plus Redis sessions, random Refresh rotation, bcrypt, verification-code
  controls, service discovery, proxying, and MinIO ownership rules have unit and
  race coverage.
- No robot user, AI session/route, WebSocket, messaging, Offline, Canal,
  RedPacket, friend, or group behavior was introduced.

## Phase-4 evidence

- All ten Contact and seven Group routes run behind trusted Gateway identity;
  spoofed legacy identity values are rejected.
- Friend acceptance is one transaction and one ordered-pair single session;
  repeated acceptance is idempotent and rollback tests cover injected failure.
- Group role checks and batch JOIN/IN reads close the authorization and N+1
  defects without changing public paths or fields.
- The six `user.UserRpc` methods are implemented by the runtime zrpc server and
  exercised against live MySQL in `scripts/e2e_phase4.sh`.

## Phase-5 evidence

- `/ws/chat` authenticates the signed Access Token against the exact live Redis
  session before upgrade; query tokens remain disabled unless explicitly
  enabled for compatibility, and Origin checks are exact.
- Each connection has one reader and one writer, a bounded send queue, protocol
  Ping/Pong deadlines, and immutable ownership used by in-memory and Redis
  compare-delete cleanup during single-login replacement.
- Redis route leases are renewed only by their owning connection, and leased
  etcd registration advertises the public WebSocket URL for discovery.
- Single/group frames use the real User RPC permission methods and server-owned
  sender, message ID, and timestamp. Until phase 6 supplies canonical Kafka
  publication, an accepted frame returns `PUBLISHER_UNAVAILABLE`, never success.

## Phase-6 evidence

- An authenticated frame publishes one typed version-1 event to
  `message-topic`, keyed by session ID; independent Store and Route groups both
  consume it without a second producer write.
- Redis proposal/lease/accepted state and MySQL's two unique identities make a
  repeated `(senderId,clientMessageId)` return the original message result;
  Kafka or dependency failure cannot produce a successful ACK.
- Routing uses one group, one member RPC per group message, leased route
  ownership, and per-node Redis Streams. Realtime verifies connection ID and
  XACKs only after bounded-queue enqueue.
- Fresh two-node E2E proves cross-node single/group delivery, session ordering,
  offline persistence, one canonical publication, and Pending recovery through
  XAUTOCLAIM. These are at-least-once/idempotent effects, not Exactly Once.
