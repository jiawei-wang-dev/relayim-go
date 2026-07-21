# Authentication

RelayIM combines signed Access Tokens with Redis server-side sessions. Access
Tokens are HS256 JWTs containing issuer, audience, subject, `access` type, JTI,
session ID, issued-at, not-before, and expiry. Gateway validates every claim and
then requires an exactly matching active Redis session.

Refresh Tokens are 256-bit `crypto/rand` values, not JWTs. Only their SHA-256
hashes enter Redis. Lua rotation verifies the old mapping, deletes the prior
Refresh and Access entries, and writes the replacement four-way mapping
atomically. Replay fails. Logout removes both classes idempotently. Password
changes revoke the user's session; single-login creation revokes its predecessor.

Central builders create `relayim:access_token:<jti>`,
`relayim:refresh_token:<hash>`, `relayim:user:access:<userId>`,
`relayim:user:refresh:<userId>`, purpose/account-hashed verification keys, and
account-hashed login-failure keys. Each mapping uses the corresponding token or
operation TTL.

Passwords use bcrypt. Verification codes use `crypto/rand`, HMAC storage,
purpose separation, throttling, attempt limits, and one-time consume. Production
requires an HTTPS sender; tests inject a capture sender. Legacy MD5 is not
supported in the clean database. A future migration can rehash only after a
valid legacy login, without putting MD5 in the normal write path.

Gateway removes client identity headers and signs user/session/method/path/time
with a separate internal HMAC secret. User API verifies it and never falls back
to body/path identity. Direct User API exposure outside the trusted service
network is unsupported.

Realtime independently validates the same signed Access Token and exact Redis
session during `/ws/chat` upgrade. It does not accept Gateway identity headers
or a standalone user ID. Authorization-header transport is the default; the
query token compatibility switch is off because URLs are frequently logged.
