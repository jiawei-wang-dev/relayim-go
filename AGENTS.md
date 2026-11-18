# RelayIM-Go working boundaries

## Retired RedPacket module

RedPacket was removed from the running product at the user's request on 2026-11-18.
Do not reintroduce its routes, services, or workers. Keep applied migrations and
historical data intact; removing code does not authorize financial data purges.
Legacy message and ledger read compatibility may remain.

## IM changes

Preserve the separate SendAck, Stream XACK, DeliverAck, ReadAck and Offline ACK
responsibilities. Read order is `(created_time,message_id)`, not numeric message
ID alone; Offline synchronization uses its separate stored sequence. Realtime
must not access MySQL directly. Delivery remains at-least-once plus idempotency.

Maintain `docs/INTERVIEW_IMPROVEMENTS.md` with failure scenarios, implementation
tradeoffs, regression entrypoints and actual validation results. Distinguish
local/unit tests from real-dependency runs and GitHub CI results.
