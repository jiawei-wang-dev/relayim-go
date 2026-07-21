# RelayIM HTTP API compatibility

The final contract keeps all 42 non-AI reference routes and adds one reliability
route, `POST /api/offline/messages/ack`. All 43 routes are implemented by their
owning User, Offline, or RedPacket service and are exposed only through the
authenticated Gateway. Generated contract boundaries remain deterministic;
runtime handlers return explicit errors and never fabricated success.

| Area | Reference routes | RelayIM result |
|---|---:|---|
| `/api/user` | 13 | Same methods and paths |
| `/api/contact` | 10 | Same methods and paths |
| `/api/group` | 7 | Same methods and paths |
| `/api/offline` | 3 | Same 3 plus `/messages/ack` |
| `/api/offline/notification` | 5 | Same methods and paths |
| `/api/chat/redPacket` | 4 | Same methods and paths |
| AI `/from/:name`, `/test` | 2 | Excluded; not generated or routed |

The full method/path list remains in `docs/REFERENCE_INVENTORY.md` and is
asserted by `tests/contracts`.

## Additive fields

| Contract | Field | Requirement/default | Compatibility and implementation phase |
|---|---|---|---|
| Message/red-packet submission | `clientMessageId` | Optional for legacy clients; non-empty when supplied | New message clients use it as a stable retry identity; legacy WS connections derive a connection-scoped ID |
| Historical request | `beforeCreatedTime` + `beforeMessageId` | Optional pair | Preferred stable cursor; old `time` remains deprecated; phase 7 implements reads |
| Offline request | `lastAckMessageId` | Optional, defaults to stored cursor | Phase 7 implements synchronization |
| Offline request | `unreadOfflineCount` | Optional and deprecated | UI compatibility only; never an authoritative cursor |
| Offline response | `messageId`, optional `clientMessageId` | Server identity authoritative | Supports client deduplication in phases 6–7 |
| Offline ACK | `sessionId`, `lastAckMessageId` | Both required | Additive endpoint; phase 7 implements ownership and update |

Phase 7 implements all Offline and Notification routes. Pull derives its cursor
from stored membership even when deprecated client count/cursor hints are
present, does not advance ACK, and returns the current `lastAckMessageId`.
History requires the complete composite cursor. Notification path IDs are
checked against signed identity; forged path/body user IDs are forbidden.

Legacy `userId`, `senderId`, `creatorId`, `inviterId`, and `operatorId` fields
remain compatibility hints. From phase 3 onward, Gateway-authenticated identity
is authoritative and conflicting client identity is overwritten or rejected.

Phase 3 implements all 13 `/api/user` routes. Refresh returns the additive
`TokenResponse` pair; avatar presign accepts additive `fileSize`; password
update accepts `oldPassword`/`newPassword`; balance detail accepts the stable
composite cursor. No existing method or path was removed.

## RPC compatibility

The Proto wire package remains `user`, existing field numbers are retained, and
`UserRpc` exposes exactly `GetGroupMemberIds`, `GetUserInfo`,
`BatchGetUserInfos`, `GetUserSessionRole`, `ValidateSingleMessage`, and
`ValidateGroupMessage`. The runtime zrpc server implements all six methods;
the regeneration-only scaffold remains separate and cannot overwrite it.

## Phase-4 implementation

All ten Contact and seven Group routes are now served by the User API and routed
through Gateway authentication. Their methods, paths, and legacy request fields
remain unchanged. Trusted identity overrides legacy identity hints. The six RPC
methods are implemented by the runtime `relayim-user-rpc` server; generated
contract artifacts remain regeneration-safe and are not the runtime server.

`ValidateSingleMessage` adds reject code 91008 for a mismatched single-session
ID. This is a security correction: a valid friendship cannot authorize sending
into an unrelated session.

## Final implementation status

Realtime implements authenticated message submission outside the 43 HTTP
routes. Phase 6 implements canonical message persistence/routing, phase 7 all
Offline/notification routes and cursor behavior, and phase 8 all four
RedPacket routes. Client identity fields remain shape-compatible but cannot
authorize an action. Contract tests assert the exact route and RPC counts,
field numbers, absence of AI routes, and the additive/deprecated cursor fields.
