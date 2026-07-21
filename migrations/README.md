# RelayIM migrations

Up migrations use `NNNNNN_lower_snake_name.up.sql`. Versions are immutable once
applied: the runner stores a SHA-256 checksum and rejects edited history.

The runner obtains a MySQL advisory lock, creates the migration ledger, applies
unseen files in numeric order, and records each successful file. Migration SQL
must be idempotent because MySQL DDL can commit implicitly; this also makes a
rerun safe if the process exits after DDL but before the ledger insert.

Run with `RELAYIM_MYSQL_DSN` set locally:

```sh
./scripts/migrate.sh
```

Phase 1 creates only infrastructure metadata. Business tables begin in phase 2.
