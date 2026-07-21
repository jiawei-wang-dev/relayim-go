# Canal hot-cache projection

RelayIM pins `canal/canal-server:v1.1.8` and `canal-go v1.1.2`. MySQL uses ROW
binlogs with FULL row images. The subscription is exactly
`relayim\\.message`; the runner also verifies schema, table, ROWDATA, and INSERT
before parsing, so a broad or incorrect server subscription cannot populate an
unowned key.

`GetWithOutAck` is required. A batch is ACKed only after every valid message
row is written to Redis. A Redis write failure causes Rollback, disconnect, and
exponential reconnect. Malformed committed rows are classified in
`dead_letter_event` without content and are then ACKed so one poison row cannot
block the binlog indefinitely. Socket/idle timeouts bound shutdown and fetches
use the service context.

## Redis key contract

| Key | Type | Value / owner | Lifetime and deletion |
|---|---|---|---|
| `<ns>:offline:session:<id>:ids` | ZSET | member decimal `messageId`, score UTC epoch milliseconds; Offline owns | eight-day key TTL; entries older than seven days pruned on write |
| `<ns>:offline:session:<id>:payload` | HASH | field `messageId`, stable typed message JSON; Offline owns | same TTL/pruning as index |

The member is never full JSON, so replay is idempotent and same-millisecond
messages remain distinct. ACK may remove entries through its verified message
ID as an optimization. Redis loss or restart does not lose truth: history and
summaries fall back to MySQL and Canal/new reads rebuild the hot projection.
`CanalRunner.Lag()` exposes the latest projected row age for later metrics.
