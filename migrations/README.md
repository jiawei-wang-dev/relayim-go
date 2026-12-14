# RelayIM migrations

Up migrations use `NNNNNN_lower_snake_name.up.sql`. Versions are immutable once
applied: the runner stores a SHA-256 checksum and rejects edited history.

The runner reserves one database connection for the connection-scoped MySQL
advisory lock, creates the migration ledger, applies unseen files in numeric
order, and records each successful file. Migration SQL
must be idempotent because MySQL DDL can commit implicitly; this also makes a
rerun safe if the process exits after DDL but before the ledger insert.

Run with `RELAYIM_MYSQL_DSN` set locally:

```sh
./scripts/migrate.sh
```

Phase 1 creates only infrastructure metadata. Phase 2 adds the eleven preserved
domain tables plus the reliability-specific `outbox_event` and
`dead_letter_event` tables in `000002_create_domain_schema.up.sql`.
Migration 3 adds the database-enforced ordered pair used to guarantee one
single-chat session per two users.

The matching down migration is intentionally destructive and is provided only
for disposable development/test databases. Production rollback is forward-only:
restore service compatibility first, then introduce a new versioned migration.

The runner splits ordinary DDL statements and executes them one at a time, so
the DSN does not require `multiStatements=true`. Stored programs and custom SQL
delimiter directives are outside this migration format.

## Offline sequence and identity migrations

Migrations 000008 and 000009 keep per-statement recovery records in
`relayim_schema_migration_steps`. On restart, the runner verifies completed
DDL through information_schema before recording a missing checkpoint. The
Offline cursor reset and its checkpoint commit atomically.

Stop old message writers and Offline API instances for migration 000008.
Discard queued pre-upgrade Offline ACKs, deploy the updated services, and let
clients deduplicate the one-time replay by message ID. Back up before applying
the migration. The down scripts remove schema additions and cannot recover
the old cursor values that were reset.

The identity maintenance runner removes reservations backed by stored messages.
Pending reservations preserve retry identity and are measured through the
identity inventory metrics.

## Chat features and integrity

Apply 000010 and 000011 together with message writers, chat APIs and offline
readers stopped. Back up MySQL and the private object store before the upgrade.
Run the normal migrator with the existing ledger. Historical migrations and
their SHA-256 checksums stay unchanged.

000010 creates the attachment, session state, current revision, favorite and
mention tables. 000011 adds ready and publication markers, re-links matching
published files, adds foreign keys and preserves the history of removed
favorites and mentions. Active links use a generated nullable column and a
unique key. A new save after removal creates a new position.

000011 verifies each of its five DDL operations after a restart. The second
statement is the data backfill. It commits with its checkpoint. Unexpected
columns, index layout, foreign keys or checksums stop migration for review.
Neither migration resets the read cursor or offline sequence. Test with an
isolated MySQL 8 server using `TestMySQLChatResumePreservesLinksAndPositions`.
The test creates and drops its own disposable databases.

Both chat down scripts deliberately signal an error. Reversing the active-link
index could destroy history. Fix forward or restore a coordinated snapshot of
the pre-upgrade state with writes stopped. Do not drop revision rows to roll
back a release because that could disclose previously recalled messages.
