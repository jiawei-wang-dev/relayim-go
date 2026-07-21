# Reference Inventory

## Audit scope

- Reference archive: `infinitechatgo.zip`
- Archive root: `infinitechatgo-feature-hgc-52c4009bd62da9657d6e63cb2b263f40c3d83b00/`
- Archive revision identifier: `52c4009bd62da9657d6e63cb2b263f40c3d83b00`
- Local read-only extraction: `.reference/infinitechatgo-feature-hgc-52c4009bd62da9657d6e63cb2b263f40c3d83b00/`
- Study document: `千言_InfiniteChat-Go_源码逐行讲解_3天面试版.docx` (2,552 paragraphs, 59 tables; the original Word-layout content reaches page 60)
- Page-count note: the DOCX metadata is stale (`Pages=1`). The local headless LibreOffice audit produced 50 PNG pages because font substitution and layout reflow differ from the original Word environment; missing Chinese glyphs were visible in that render. Therefore 50 is only the local audit-render count, not the source document's authoritative page count.
- Inventory size: 239 files: 213 Go, 11 SQL, 7 YAML, 4 API, 1 Proto, `go.mod`, and `go.sum`

The reference tree is excluded by `.gitignore` and is not part of RelayIM-Go.

## Service and process entry points

| Reference process | Entry point | Listen address | Discovery | RelayIM disposition |
|---|---|---:|---|---|
| Gateway | `service/gateway/gateway.go` | `0.0.0.0:10010` | Reads `/services/*` from etcd | Rebuild as `relayim-gateway` |
| User API | `service/user/api/user.go` | `0.0.0.0:8104` | Registers `/services/user.api` | Rebuild as `relayim-user-api` |
| User RPC | `service/user/rpc/user.go` | `0.0.0.0:8105` | Registers `user.rpc` | Rebuild as `relayim-user-rpc` |
| Realtime | `service/realtime/realtime.go` | REST `:8102`, WS `:9101/ws/chat` | Registers under `/services/realtimeservice` | Rebuild as `relayim-realtime` |
| Offline API | `service/offline/api/offline.go` | `0.0.0.0:8101` | Registers `/services/offline.api` | Rebuild as `relayim-offline` |
| RedPacket API | `service/redpacket/api/redpacket.go` | `0.0.0.0:8103` | Registers `/services/redpacket.api` | Rebuild as `relayim-redpacket` |
| AI API skeleton | `service/ai/api/api.go` | YAML says `:8888`; Gateway points to `:8886` | Static route only | Explicitly excluded from this rebuild |

## HTTP API inventory

The reference contains 44 declared routes. The 42 non-AI routes are compatibility inputs; the 2 AI routes are intentionally out of scope.

### User identity and profile (`/api/user`)

| Method | Path | Handler |
|---|---|---|
| GET | `/api/user/sendCaptcha` | `sendCaptcha` |
| POST | `/api/user/loginPassword` | `loginPassword` |
| POST | `/api/user/loginCode` | `loginCode` |
| POST | `/api/user/register` | `register` |
| POST | `/api/user/logout` | `logout` |
| GET | `/api/user/getUserInfo` | `getUserInfo` |
| POST | `/api/user/updatePassword` | `updatePassword` |
| GET | `/api/user/refresh/uri` | `refreshUri` |
| GET | `/api/user/uploadUrl` | `getUploadUrl` |
| POST | `/api/user/update/avatar` | `updateAvatar` |
| GET | `/api/user/balance/:userId` | `getUserBalance` |
| GET | `/api/user/balanceDetail/:userId` | `getBalanceDetail` |
| POST | `/api/user/auth/refresh` | `refreshToken` |

### Contacts (`/api/contact`)

| Method | Path | Handler |
|---|---|---|
| GET | `/api/contact/:userId/user/search` | `searchUser` |
| GET | `/api/contact/:userId/friend` | `getFriends` |
| POST | `/api/contact/:userId/friend/:receiveuserId` | `sendFriendRequest` |
| GET | `/api/contact/:userId/apply` | `getApplyList` |
| GET | `/api/contact/:userId/applyCount` | `getUnreadApplyCount` |
| DELETE | `/api/contact/:userId/friend/:receiveuserId` | `deleteFriend` |
| POST | `/api/contact/:userId/block/:receiveuserId` | `blockFriend` |
| DELETE | `/api/contact/:userId/block/:receiveuserId` | `unblockFriend` |
| POST | `/api/contact/:userId/application/:status` | `modifyFriendApplicationStatus` |
| GET | `/api/contact/:userId/friend/:friendId` | `getFriendDetail` |

### Groups (`/api/group`)

| Method | Path | Handler |
|---|---|---|
| POST | `/api/group/` | `createGroup` |
| POST | `/api/group/invite` | `inviteGroup` |
| POST | `/api/group/kick` | `kickGroupMembers` |
| POST | `/api/group/exit` | `exitGroup` |
| GET | `/api/group/:sessionId/members` | `getGroupMembers` |
| GET | `/api/group/user/:userId` | `getUserGroups` |
| GET | `/api/group/:sessionId/count` | `getGroupMemberCount` |

### Offline and notifications

| Method | Path | Handler |
|---|---|---|
| GET | `/api/offline/data` | `offlineData` |
| POST | `/api/offline/messages` | `offlineMessage` |
| POST | `/api/offline/historical/messages` | `historicalMessage` |
| GET | `/api/offline/notification/:userId/unread` | `getUnreadNotifications` |
| GET | `/api/offline/notification/:userId/unread/count` | `getUnreadCount` |
| POST | `/api/offline/notification/:userId/read/:notificationId` | `markAsRead` |
| POST | `/api/offline/notification/:userId/read/batch` | `markAsReadBatch` |
| POST | `/api/offline/notification/:userId/read/all` | `markAllAsRead` |

### RedPacket

| Method | Path | Handler |
|---|---|---|
| POST | `/api/chat/redPacket/send` | `SendRedPacketHandler` |
| POST | `/api/chat/redPacket/receive` | `ReceiveRedPacketHandler` |
| GET | `/api/chat/redPacket/` | `GetRedPacketDetailHandler` |
| GET | `/api/chat/redPacket/basic` | `GetRedPacketBasicInfoHandler` |

### Excluded AI skeleton

- `GET /from/:name`
- `GET /test`

The API file has no `/api/ai` prefix, its configured port is 8888, and the Gateway points at port 8886. It is both incomplete and inconsistent, and is excluded by the master scope.

## User RPC inventory

Service `UserRpc` exposes six methods:

1. `GetGroupMemberIds(SessionIdReq) -> GroupMemberIdsResp`
2. `GetUserInfo(UserIdReq) -> UserInfoResp`
3. `BatchGetUserInfos(BatchGetUserInfosReq) -> BatchGetUserInfosResp`
4. `GetUserSessionRole(UserSessionRoleReq) -> UserSessionRoleResp`
5. `ValidateSingleMessage(ValidateSingleMessageReq) -> MessageValidateResp`
6. `ValidateGroupMessage(ValidateGroupMessageReq) -> MessageValidateResp`

## Database inventory

| Table | Primary/unique identity | Important reference indexes | Purpose |
|---|---|---|---|
| `user` | PK `user_id`; unique `email`, `phone` | `state`, `role`, `created_time` | Account and profile |
| `user_balance` | PK `user_id` | none | Balance in cents |
| `balance_log` | PK `balance_log_id` | `user_id`; malformed composite `balance_log_id, related_id` | Balance ledger |
| `apply_friend` | PK `apply_friend_id`; unique `sender_id,receiver_id` | sender/status, receiver/status | Friend applications |
| `friend` | PK auto ID; unique `user_id,friend_id` | `friend_id` | Directed friend state |
| `session` | PK `session_id` | none | Single/group/robot session |
| `user_session` | PK `user_id,session_id` | `session_id,status` | Membership and role |
| `message` | PK `message_id` | `session_id,created_time`; sender/time; reply | Message history |
| `system_notification` | PK `id`; unique `message_id` | `receiver_id,is_read` | Durable notifications |
| `red_packet` | PK `red_packet_id` | `session_id`, `sender_id` | Red packet aggregate |
| `red_packet_receive` | PK `red_packet_receive_id`; unique `red_packet_id,receiver_id` | packet, receiver | Claim record |

There are no versioned migrations, foreign keys, outbox, dead-letter table, consumer dedup table, message client idempotency key, or offline ACK cursor.

## Redis key inventory

| Key or template | Data type | Reference role | TTL/status |
|---|---|---|---|
| `access_token:<token>` | String | Access token to user ID | 30 minutes |
| `refresh_token:<token>` | String | Intended refresh token lookup | Intended 7 days; producer writes the wrong prefix |
| `user:refresh:<userId>` | String | User to current refresh token | 7 days |
| `login_code_email:<email>` | String | Login/registration code | 5 minutes |
| `login_code_phone:<phone>` | String | Login/registration code | 5 minutes |
| `wsServerUri` | Hash | user ID to Realtime address | No field TTL/lease |
| `msg:validate:friend:status:<userId>:<friendId>` | String | Single-message permission cache | Local constant; TTL set by RPC logic |
| `session:<sessionId>` | ZSet | Seven-day hot message JSON | Old scores pruned; key has no TTL |
| `session:active` | ZSet | Last activity per session | No TTL |
| `user:<userId>` | Hash | Offline session summaries | Deleted on read |
| `user:<userId>:count` | Hash | Offline unread counts | Deleted on read |
| `redpacket:<id>:pool` | List | Preallocated claim amounts | 25 hours |
| `redpacket:<id>:records` | Hash | claimant to amount | 25 hours |
| `redpacket-expire-zset` | ZSet | Expiration schedule | Entries removed before reliable handling |
| `lock:expiration-dispatcher` | String/lock | Scheduler leader lock | 1 second |
| `prevent:duplicate:<...>` | Declared prefix | Intended duplicate prevention | Declared but unused |
| `AI:ROLE:OPEN:<...>` | Declared prefix | AI compatibility flag | Out of scope/unused |

RelayIM will centralize key builders and replace the global online hash with leased `ws:user:<userId>` records plus per-node delivery streams.

## Kafka topic inventory

| Topic | Producer | Consumer/group | Audit result |
|---|---|---|---|
| `store-topic` | Realtime WS path | `MessageStoreConsumer` intended | Consumer exists but Offline never starts it |
| `message-topic` | Realtime WS path | Realtime `MessageConsumer`; configured shared group | Active, but multi-node delivery is incorrect |
| `system-notification-topic` | User notification service | Realtime `NotificationConsumer` | Active online path |
| `store-notification-topic` | Realtime notification consumer | `NotificationStoreConsumer` intended | Consumer exists but Offline never starts it |
| `friend-request-creation-topic` | Friend application service | None | Orphan producer |
| `friend-request-expiration-topic` | None | None | Ghost topic |
| `redpacket-creation-topic` | RedPacket send | None | Orphan producer; publish errors ignored |
| `topic-redpacket-receive` | RedPacket receive | `redpacket-receive-handler-group` | Wired, but cross-system loss window remains |
| `topic-redpacket-completed` | RedPacket receive | `redpacket-completed-handler-group` | Wired, non-transactional status/cleanup |
| `redpacket-expiration-topic` | Expiration scheduler | `expiration-task-executor-group` | Wired, but ZSet item is removed before publish |
| `message-store-topic` | RedPacket send | None | Name does not match `store-topic`; red packet message is not stored |
| `message-push-topic` | RedPacket send | None | Name does not match `message-topic`; red packet message is not pushed |

## Consumers and scheduled/background work

| Component | Location | Started by reference main? |
|---|---|---|
| Realtime `MessageConsumer` | `service/realtime/internal/consumer/message_consumer.go` | Yes |
| Realtime `NotificationConsumer` | `service/realtime/internal/consumer/notification_consumer.go` | Yes |
| Offline `MessageStoreConsumer` | `service/offline/api/internal/consumer/message_store_consumer.go` | **No** |
| Offline `NotificationStoreConsumer` | `service/offline/api/internal/consumer/notification_store_consumer.go` | **No** |
| Offline `CanalRunner` | `service/offline/api/internal/canal/canal_client.go` | **No** |
| RedPacket `ReceiveConsumer` | `service/redpacket/api/internal/consumer/redpacket_consumer.go` | Yes |
| RedPacket `CompletedConsumer` | same file | Yes |
| RedPacket `ExpirationConsumer` | same file | Yes |
| RedPacket expiration dispatcher | `service/redpacket/api/internal/scheduler/expiration_dispatcher.go` | Yes, one-second ticker |

No friend-application expiration worker, outbox publisher, Redis Stream relay/reaper, DLQ handler, or ACK processor exists.

## Deployment and startup gaps

- No Dockerfile, Docker Compose, database bootstrap, Kafka topic initializer, Canal server configuration, MinIO bucket initializer, Makefile, or operational scripts exist.
- Database names and credentials differ across YAML (`infiniteChat` vs `infinite_chat`; several passwords).
- Secrets and a mail app password are committed in constants/configuration.
- There are no `_test.go` files.
- Offline starts only its REST server; its core persistence and Canal pipeline are dormant.
- Realtime starts unmanaged goroutines and has no coordinated shutdown.
- Gateway uses `ListenAndServe` without signal-driven graceful shutdown.
- Health/readiness behavior is not consistently implemented or wired.
- Default Snowflake node identity is not proven unique across instances.
