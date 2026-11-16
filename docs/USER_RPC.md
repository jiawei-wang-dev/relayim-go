# User RPC

RelayIM exposes the six preserved `user.UserRpc` methods plus message identity reservation from `user.proto` on
the `relayim-user-rpc` process and registers it under `/relayim/rpc/user`.

| Method | Behavior |
|---|---|
| `GetGroupMemberIds` | Returns active members ordered by user ID |
| `GetUserInfo` | Returns one active database profile boundary |
| `BatchGetUserInfos` | Deduplicates at most 500 IDs and executes one `IN` query |
| `GetUserSessionRole` | Returns the role of an active member in an active session |
| `ValidateSingleMessage` | Verifies active users, exact single-session pair, and both directed friend states |
| `ValidateGroupMessage` | Verifies an active sender membership in an active group session |
| `ReserveMessageIdentity` | Reserves/reuses a canonical event; additionally verifies a signed end-user identity matching its sender |

## Internal access boundary

All seven unary business methods require an HMAC service signature through the
server unary interceptor. The deterministic protobuf request, full method,
service principal and timestamp are bound together. Missing, duplicate,
tampered, expired or wrong-key credentials fail with `Unauthenticated` before
business handlers/SQL. An authenticated but unauthorized service gets
`PermissionDenied`; new unary methods and unknown service names are denied by default.
The unary `/grpc.health.v1.Health/Check` is exempt for probes. The existing
streaming Health Watch exposes health only; there are no business streaming
methods. A future business stream would require its own authentication design.

| Principal | Allowed methods |
|---|---|
| `realtime` | `ValidateSingleMessage`, `ValidateGroupMessage`, `ReserveMessageIdentity`, `GetUserInfo`, `GetUserSessionRole` |
| `message-worker` | `GetGroupMemberIds` |
| `redpacket` (frozen compatibility caller) | `BatchGetUserInfos` |

The existing `RELAYIM_INTERNAL_IDENTITY_SECRET` signs service requests using a
separate domain from user/HTTP signatures. Workers do not impersonate a user.
The one-minute validity window bounds replay age, not replay count: request
idempotency remains necessary. All services share this key, so the allowlist
does not isolate a compromised key-holding service from other principals.

Compose publishes User RPC on `127.0.0.1` only; internal containers still use
the Docker service address. Deploy the server and callers together; old unsigned
callers intentionally fail closed. This is authentication, **not encryption**:
gRPC still uses the existing private-network transport. Production must use a
private network/firewall and TLS/mTLS; do not expose the service or shared key
to browsers or untrusted networks.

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
