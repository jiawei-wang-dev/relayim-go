# Troubleshooting

## Compose does not start

Run `make bootstrap` and replace every `CHANGE_ME` in `.env`. Then inspect
`docker compose --env-file .env -f deploy/compose/docker-compose.yml config`.
A failed `migration`, `mysql-init`, `kafka-init`, or `minio-init` intentionally
prevents dependent services from becoming ready.

Use `docker compose ... ps --all` and `make logs`. Logs expose safe error types
and component names, not DSNs, credentials, tokens, verification codes, or
message bodies.

## Gateway returns 503

Check Gateway `/readyz`, etcd health, and the User API, Offline, and RedPacket
registrations. A running process is insufficient: an expired etcd lease or an
unhealthy upstream keeps Gateway unready by design.

## Messages are accepted but not visible

Inspect the `relayim-message-store-v1` and `relayim-message-route-v1` Kafka
groups, Offline readiness, and node-specific Redis Stream Pending counts. Do
not reset offsets before checking MySQL unique keys and `dead_letter_event`.
Canal affects only hot-cache visibility; MySQL history remains authoritative.

## RedPacket is pending

Check the Outbox row status/retry count, Redis receive Stream Pending entries,
the settlement consumer, and expiration processing ZSet. Do not manually edit
balances. Replaying the same request/event is safe only with its original
client/event identity. The system promises a single-refund business effect,
not Kafka Exactly Once.

If a valid claim exhausted its Stream relay budget, query
`red_packet_claim_failure`; do not delete its Redis records or expiration work.
The automatic replayer keeps the original claim identity until Kafka accepts
it. If a send Outbox row is `status=2`, first repair Redis/Kafka, verify the row
belongs to `relayim.redpacket.created`, then follow the audited
`replay-redpacket-outbox` procedure in `docs/OPERATIONS.md`. Direct balance,
packet, Outbox, or retry-count edits bypass the safety invariants and are not a
supported recovery method.

## Canal does not project

Verify MySQL `binlog_format=ROW`, `binlog_row_image=FULL`, server ID, the
least-privilege Canal account, destination `relayim`, and schema/table filter.
Restart Canal and wait for Offline readiness; never delete its position data in
a non-disposable environment.

## Local reset

`make compose-reset` deletes only the `relayim` Compose project's containers,
network, and named volumes. It permanently removes that project's local MySQL,
Redis, etcd, MinIO, and Canal state. Back up anything needed first. It does not
run `docker system prune` and does not touch other projects.
