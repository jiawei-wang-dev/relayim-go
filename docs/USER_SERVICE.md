# User Service

Phase 3 implements the 13 User routes for verification, registration,
password/code login, refresh, logout, profile, password, Realtime URI, avatar,
balance, and stable balance-ledger pagination.

Registration consumes a purpose-bound code, bcrypt-hashes the password, and
inserts `user` plus zero-cent `user_balance` in one MySQL transaction. Unique
indexes are the concurrency barrier. Session creation follows commit: Redis
failure returns a dependency error while the account remains available for a
later login; no cross-store transaction is claimed.

Personal operations use signed identity context. Legacy `userId` body/path
values are hints only; balance mismatches are forbidden. Responses exclude
password hashes and mask account values. Money is `int64` cents and ledger pages
use `(created_time,balance_log_id)`.

Friends, groups, sessions, User RPC business logic, WebSocket, Kafka, Offline,
Canal, RedPacket, and AI remain unimplemented.
