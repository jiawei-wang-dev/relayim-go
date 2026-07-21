# MinIO Avatar Storage

Keys are server-generated as
`avatar/<authenticated-userId>/<128-bit-random>.<allowed-extension>`. Separators,
traversal, absolute paths, unsupported types, zero/oversize payloads, and custom
keys are rejected.

Bucket, endpoint, public URL, extensions, maximum bytes, and the 1–60 minute
presign TTL are startup validated. Avatar update accepts only the configured
origin/bucket and authenticated user's exact namespace. Query strings,
fragments, nested names, external URLs, and another user's object are rejected.
Signed URLs and credentials are never logged.
