# User RPC

RelayIM exposes the six preserved `user.UserRpc` methods from `user.proto` on
the `relayim-user-rpc` process and registers it under `/relayim/rpc/user`.

| Method | Behavior |
|---|---|
| `GetGroupMemberIds` | Returns active members ordered by user ID |
| `GetUserInfo` | Returns one active database profile boundary |
| `BatchGetUserInfos` | Deduplicates at most 500 IDs and executes one `IN` query |
| `GetUserSessionRole` | Returns the role of an active member in an active session |
| `ValidateSingleMessage` | Verifies active users, exact single-session pair, and both directed friend states |
| `ValidateGroupMessage` | Verifies an active sender membership in an active group session |

Invalid identifiers return gRPC `InvalidArgument`; absent resources return
`NotFound`; authorization failures return a stable denied response for message
validation or `PermissionDenied` for role lookup. Dependency details are not
exposed to callers. Validation reject codes preserve `NOT_FRIEND` 91002,
`BLOCKED_BY_RECEIVER` 91003, `FRIEND_DELETED` 91004, `NOT_GROUP_MEMBER` 91005,
`SENDER_DISABLED` 91006, and `RECEIVER_DISABLED` 91007; `INVALID_SESSION` 91008
closes the prior session-confusion gap.

The checked-in goctl output remains a reproducible contract artifact. Runtime
registration deliberately uses the handwritten `service/user/rpc.Server`, so
generation cannot overwrite business behavior. The server uses the same social
Service/Model rules as HTTP, and no generated protobuf or goctl file contains
handwritten business logic.
