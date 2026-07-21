# Migration and Rewrite Map

## Repository identity

| Reference | RelayIM-Go | Reason |
|---|---|---|
| Module `infinitechatgo` | `github.com/jiawei-wang-dev/relayim-go` | Git remote identifies the owner; removes placeholder and old brand |
| Product/service text `InfiniteChat` | `RelayIM` / `RelayIM-Go` | Required project identity |
| Database names `infiniteChat` / `infinite_chat` | `relayim` | One consistent configured schema |
| etcd `/services/user.api` | `/relayim/services/user.api` (provisional) | Avoid cross-project collisions; final key fixed in phase 1 |
| etcd `/services/offline.api` | `/relayim/services/offline.api` (provisional) | Same |
| etcd `/services/redpacket.api` | `/relayim/services/redpacket.api` (provisional) | Same |
| etcd `/services/realtimeservice` | `/relayim/services/realtime/<nodeId>` | Phase-5 leased node registration with public WS URL value |
| RPC key `user.rpc` | `/relayim/rpc/user` | Consistent namespaced discovery; finalized in phase 4 |
| Hard-coded old MinIO/avatar URL | Configured RelayIM public object URL | Remove old brand and infrastructure coupling |

Discovery names marked provisional are internal and will be finalized with the phase-1 configuration schema.

## Source-to-target package map

| Reference area | RelayIM target | Rewrite approach |
|---|---|---|
| `common/common` | `common/common` | Preserve response/error concepts; replace panic-driven business flow |
| `common/txctx` | `common/txctx` | Preserve `WithTransaction`; add rollback/error tests |
| `common/utils/snowflake_util.go` | `common/utils` | Replace fixed identity with validated configuration |
| `common/kafka` | `common/kafka` | Lifecycle, typed errors, canonical events |
| `common/etcd` | `common/etcd` | Context/lease-safe registration and shutdown |
| `service/gateway` | `service/gateway` | Preserve routing concepts; rebuild auth, resolver recovery, proxy errors |
| `service/user/api` | `service/user/api` | Regenerate API layer; rewrite business logic and service composition |
| `service/user/rpc` | `service/user/rpc` | Preserve six RPCs; regenerate stubs and batch implementations |
| `service/user/model` | `service/user/model` | Recreate from versioned migrations; custom transaction extensions separate |
| `service/realtime` | `service/realtime` | Replace connection lifecycle and routing; preserve `ChannelManager` name |
| `service/offline/api` | `service/offline/api` | Explicitly start/supervise consumers and Canal; add ACK workflow |
| `service/offline/model` | `service/offline/model` | Regenerate models and add cursor/idempotency methods |
| `service/redpacket/api` | `service/redpacket/api` | Preserve API/function names; replace cross-system reliability chain |
| `service/redpacket/model` | `service/redpacket/model` | Regenerate plus conditional/idempotent transaction methods |
| `service/ai` | none | Explicitly excluded |

Generated Go files will be recreated by goctl/protoc; reference generated files are not copied or hand-edited.

## Public contract map

- All 42 non-AI HTTP paths in `REFERENCE_INVENTORY.md` are compatibility targets.
- All six `UserRpc` methods retain their method names and message semantics.
- Existing request/response fields remain unless security requires ignoring a client identity field.
- Additive fixes planned for phase 2:
  - `clientMessageId` on client-originated messages;
  - stable cursor fields on history/offline requests/responses;
  - an offline message ACK request and route;
  - server event/version metadata where it does not leak into legacy client shapes.
- Legacy `UnreadOfflineCount` behavior may remain temporarily as a deprecated compatibility fallback, never as the authoritative cursor.

## Database migration map

| Reference object | RelayIM phase-2 result |
|---|---|
| Eleven existing table names | Retained |
| Hand-run per-model SQL files | Ordered, versioned, repeatable migrations |
| `user_session` | Add `last_ack_message_id` and optional `last_ack_time` |
| `message` | Add `client_message_id`; unique `(sender_id,client_message_id)`; index `(session_id,created_time,message_id)` |
| `apply_friend` | Enforce one active application under concurrent requests with a suitable active-state design |
| `balance_log` | Replace ineffective related-ID index with query-driven indexes |
| `red_packet` | Add fields/version needed for conditional completion/expiration/refund |
| Missing `outbox_event` | Add with `(status,next_retry_at)` scheduling index |
| Missing dead-letter storage | Add `dead_letter_event` or equivalent |
| Missing consumer dedup | Add only where a natural business unique key is insufficient |
| Single session pair implicit in membership | Add `single_session_pair` ordered-pair uniqueness barrier |

All monetary values remain `int64` cents. Core timestamps are UTC.

## Kafka topic migration

| Reference topic(s) | RelayIM result | Decision |
|---|---|---|
| `store-topic`, `message-topic` | `message-topic` | One canonical publish; store and route consumer groups |
| `message-store-topic`, `message-push-topic` | `message-topic` | Remove mismatched RedPacket duplicates |
| `system-notification-topic`, `store-notification-topic` | No phase-6 topic; phase 7 adds one versioned notification flow with real producers/consumers | Do not configure a ghost topic |
| `friend-request-creation-topic` | Fold into typed notification/domain events unless a real worker requires it | No orphan topic |
| `friend-request-expiration-topic` | Remove or implement a durable expiry worker | No ghost topic |
| `redpacket-creation-topic` | Outbox event `redpacket.created` | Producer is durable and has an actual publisher/handler |
| `topic-redpacket-receive` | Typed `redpacket.claimed` Kafka event | Redis Stream is the durable pre-Kafka handoff |
| `topic-redpacket-completed` | Typed idempotent completion event or settlement result | Conditional status transition |
| `redpacket-expiration-topic` | Typed expiration work event | Processing/ACK/reaper state machine |

Message event version 1, `message-topic`, `relayim-message-store-v1`, and
`relayim-message-route-v1` are frozen in phase 6. RedPacket event names remain
owned by phase 8 and are not configured early.

## Phase-2 contract result

- The 11 reference table names are preserved. `outbox_event` and
  `dead_letter_event` are added; `consumer_dedup` is omitted while natural
  unique keys remain sufficient.
- `apply_friend` uses one row per directed pair as the concurrency barrier.
- `message.client_message_id` is nullable for legacy clients, rejects empty
  strings, and is unique with `sender_id` when present.
- History uses `(session_id,created_time,message_id)` and the additive
  `beforeCreatedTime`/`beforeMessageId` cursor.
- Offline ACK uses `user_session.last_ack_message_id` and additive
  `POST /api/offline/messages/ack`.
- The User RPC wire package and all method/field-number contracts remain
  compatible. Implementations remain phase 4 work.

## Redis migration

| Reference key | RelayIM key/state | Change |
|---|---|---|
| `access_token:<token>` | same semantic template | Central builder; signed token session |
| broken refresh mapping | `refresh_token:<token>` and `user:refresh:<userId>` | Atomic and symmetric |
| no access reverse index | `user:access:<userId>` | Enables immediate logout/single-login revocation |
| `wsServerUri` Hash | `<namespace>:ws:user:<userId>` | TTL Hash with Lua compare-register/renew/delete ownership |
| none | `realtime:deliver:<nodeId>` Stream | Correct multi-node delivery |
| `session:<sessionId>` JSON-member ZSet | `session:<sessionId>` plus stable message identity/payload design | Avoid unstable member/cursor behavior |
| `user:<id>` / `user:<id>:count` deleted on read | offline pending/summary/ACK keys | Response-loss safe |
| `redpacket-expire-zset` | `redpacket:expire` | Central naming |
| none | `redpacket:expire:processing` | Retryable expiration handoff |
| none | `redpacket:receive:stream` | Atomic claim event creation |

Every key builder will document type, owner, TTL, and deletion authority.

## Phased rewrite plan

| Phase | Deliverable boundary | Exit evidence |
|---:|---|---|
| 0 | Audit, compatibility, architecture, migration and dependency baseline | Seven documents, clean diff, committed baseline |
| 1 | Module, shared packages, config/logging, migrations framework, base Compose deps, test tools | Unit tests, `go test`, `go vet` |
| 2 | Schema, indexes, API and Proto contracts, generated code | Migration/contract checks and compile |
| 3 | Auth/User/Gateway/MinIO basics | Auth and middleware integration tests |
| 4 | Friends/groups/sessions/User RPC | Transaction rollback, permission, batch-query tests |
| 5 | Authenticated WS lifecycle | Race-safe connection/write-pump tests |
| 6 | Canonical message event and multi-node routing | Two-node ordered delivery and retry/DLQ tests |
| 7 | Offline persistence, Canal, hot/cold query, cursor/ACK | Reconnect, boundary, monotonic ACK tests |
| 8 | Reliable RedPacket lifecycle | Concurrent claim, failure recovery, single-refund idempotency tests |
| 9 | Full pinned Compose and E2E | Reproducible end-to-end and recovery run |
| 10 | Final audit/docs/release readiness | Test/vet/race/E2E/secret scan |

## Rewrite constraints

1. Reference source remains read-only and uncommitted.
2. Old Git history, README/course prose, watermarks, credentials, and long teaching comments are not copied.
3. Reasonable domain names such as `ChannelManager`, `PusherManager`, `WithTransaction`, `MessageConsumer`, `CanalRunner`, `SendRedPacket`, and `ReceiveRedPacket` remain where responsibilities still match.
4. Business logic is rewritten and tested; this is not a package-prefix replacement.
5. No later phase begins automatically after its commit.
