# Social model and invariants

Phase 4 implements the preserved Contact and Group contracts in the User API.
Gateway-authenticated identity is authoritative; legacy `userId`, `creatorId`,
`inviterId`, and `operatorId` values are compatibility hints and cannot grant
authority.

## Friend applications

`apply_friend(sender_id,receiver_id)` is the concurrency barrier. Sending a
request inserts or refreshes the directed row without creating a second active
application. Status values remain `0 unread`, `1 accepted`, `2 rejected`, `3
read`, and `4 expired`. Accept/reject updates are conditional. Repeating the
same final decision is idempotent; trying to overwrite the opposite final
decision returns a conflict.

Acceptance runs in one `txctx.WithTransaction` session. It conditionally moves
the application, upserts both directed `friend` rows to normal, obtains one
database-enforced single session, activates both `user_session` rows, and writes
one idempotent durable system notification. Any SQL failure rolls the aggregate
back. Phase 7 owns notification consumption and presentation.

## Directed friend state

Friend status is directed: `0 normal`, `1 blocked`, and `2 deleted`. Blocking
changes only the actor-to-friend row. Single-message validation requires both
directions to be normal; the receiver's blocked row produces
`BLOCKED_BY_RECEIVER`. Delete makes both rows deleted and inactivates the shared
single session. Block, unblock, delete, and acceptance invalidate both Redis
validation-cache directions. Cache keys are built as
`<namespace>:msg:validate:friend:status:<userId>:<friendId>` with a two-minute
TTL; MySQL remains authoritative.

## Exactly one single session

Migration 3 adds `single_session_pair(user_low_id,user_high_id,session_id)`.
The ordered user pair is its primary key and `session_id` is also unique. During
acceptance a speculative session and pair insert occur in the same transaction;
if a concurrent acceptance already owns the pair, the speculative session is
removed and the existing ID is reused. This is a database invariant, not an
application-only pre-check.

## Groups and roles

Group sessions use type `1`. Roles remain owner `0`, administrator `1`, and
member `2`; membership status `0` is active and `1` inactive.

- Creation validates all users and atomically writes the session and members.
- Only owner/admin may invite or kick. An operator cannot kick an equal or
  stronger role, so an admin cannot remove an owner or another admin.
- An owner cannot exit while active members remain. The last member exit marks
  the group session inactive.
- Member lists, user-group lists, counts, and RPC lookups use JOIN/IN queries.
  User-group assembly obtains membership counts in one grouped query and does
  not perform per-group lookups.

All social timestamps are UTC. Deleted/inactive membership is retained for
audit and idempotent reactivation; no request relies on hard deletion for
correctness.
