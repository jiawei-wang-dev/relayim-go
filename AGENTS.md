# RelayIM-Go working boundaries

## Frozen RedPacket module

RedPacket is frozen by explicit user request (2026-11-16). Do not add features,
fix RedPacket business behavior, change its financial/claim/refund rules or
add RedPacket schema migrations unless the user explicitly reopens that scope.
Do not silently remove or disable existing services/endpoints either.

Preserve `service/redpacket/` and existing regression tests. Shared infrastructure
changes may require minimal process wiring (for example RPC signing); explain
that compatibility exception and run the existing regressions. Retained code is
historical repository functionality, not evidence of the user's authorship.

## IM changes

Preserve the separate SendAck, Stream XACK, DeliverAck, ReadAck and Offline ACK
responsibilities. Read order is `(created_time,message_id)`, not numeric message
ID alone; Offline synchronization uses its separate stored sequence. Realtime
must not access MySQL directly. Delivery remains at-least-once plus idempotency.

Maintain `docs/INTERVIEW_IMPROVEMENTS.md` with failure scenarios, implementation
tradeoffs, regression entrypoints and actual validation results. Distinguish
local/unit tests from real-dependency runs and GitHub CI results.
