# Gateway

The order is CORS, exact method/path whitelist, JWT and Redis validation, signed
identity injection, discovery, then reverse proxy. Only five authentication
routes are public; similar names and wrong methods remain protected.

etcd supplies an initial snapshot and Watch updates. A disconnected Watch is
rebuilt after bounded backoff and a fresh snapshot. User instances are selected
round-robin. There is no AI route. Contact, Group, Offline, and RedPacket
prefixes return explicit 503 until their owning phases.

The shared transport bounds dial, TLS, response-header, request, idle, and pool
settings. No instance returns 503 and connection failure returns unified 502.
Shutdown drains HTTP within a deadline and closes discovery, Redis, and idle
proxy connections.

Realtime is not reverse-proxied through the HTTP Gateway. Clients discover a
leased `/relayim/services/realtime/<nodeId>` etcd value containing the public
`ws://` or `wss://` URL and connect directly to `/ws/chat`. The Realtime service
then performs its own JWT and exact Redis-session validation before upgrade.
