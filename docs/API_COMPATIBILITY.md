# RelayIM-Go HTTP and RPC contracts

[Gateway routes](../api/relayim.api) · [User RPC](../service/user/rpc/user.proto) · [Contract tests](../tests/contracts/contracts_test.go) · [Chat tools](CHAT_TOOLS.md)

## Current HTTP routes

The Gateway exposes **49 application routes**, split across the User API (38) and Offline (11). Each row below covers distinct paths. These counts exclude probes, metrics and the separate WebSocket endpoint `/ws/chat`.

| Path group | Routes | Owner and behavior |
| --- | ---: | --- |
| `/api/user` excluding chat | 13 | User API handles registration, login, access renewal, profile, avatar and historical balance reads |
| `/api/user/chat` | 8 | User API handles attachments, revisions, bookmarks, announcements, state, lists and threads |
| `/api/contact` | 10 | User API handles search, friends, requests and blocking |
| `/api/group` | 7 | User API handles creation, invitations, removals, exits and membership queries |
| `/api/offline` excluding notification | 6 | Offline handles summaries, session pages, reading windows, Pull, ACK and history |
| `/api/offline/notification` | 5 | Offline handles unread lists and counts, single, batch and all-read actions |

The [runtime tests](../tests/contracts/generated_runtime_test.go) compare generated route scopes with the API definition and send real HTTP requests to the generated handlers and a test adapter. The [integration suite](../tests/messaging/chat_e2e_test.go) exercises the live chat APIs separately.

The Gateway accepts five public authentication routes. Protected calls use the signed identity from the authenticated Gateway. A client-supplied `userId`, `senderId`, `creatorId`, `inviterId` or `operatorId` cannot confer authority. RedPacket routes are retired and earlier financial records remain readable under the existing permissions.

## Wire compatibility

- Login responses expose `chatVersion: 1` for clients that support [attachments, comments and message changes](CHAT_TOOLS.md). Earlier backends can omit the field.
- The authenticated WebSocket owns the sender identity. Use a stable `clientMessageId` across retries. Legacy connections can receive a connection-local identifier, which cannot deduplicate a reconnect. See [message publication](MESSAGING.md#publish-and-idempotency).
- Send long IDs as decimal strings in the web client. Use `idFormat=string` with the supported history and sync APIs to avoid JavaScript number rounding.
- Historical pagination uses `beforeCreatedTime` and `beforeMessageId` together. The old `time` field is deprecated. The authenticated membership determines Pull progress, regardless of legacy `unreadOfflineCount` or cursor hints.
- Persist a page before acknowledging it with `sessionId` and `lastAckMessageId` at `POST /api/offline/messages/ack`. The server resolves the ID to its stored sequence. Reading has an independent cursor. See [Offline](OFFLINE.md).
- Refresh returns a token pair. Avatar upload requests accept `fileSize`. Avatar presigning and the chat attachment endpoints use different object paths and access checks.

## User RPC

The `user.UserRpc` wire service exposes seven methods. The [protobuf contract](../service/user/rpc/user.proto) retains method names and field numbers, and the [runtime implementation](../service/user/rpc/server.go) stays separate from generated scaffolding.

| Purpose | Methods |
| --- | --- |
| Profiles and membership | `GetGroupMemberIds`, `GetUserInfo`, `BatchGetUserInfos`, `GetUserSessionRole` |
| Message authorization | `ValidateSingleMessage`, `ValidateGroupMessage` |
| Retry identity | `ReserveMessageIdentity` |

A mismatched direct session is rejected even when the users are friends. Identity reservation verifies the signed sender and checks any referenced message, attachment or mentioned members. See [caller permissions](USER_RPC.md).

```sh
go test -count=1 -mod=readonly ./tests/contracts
```
