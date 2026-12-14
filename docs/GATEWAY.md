# Gateway

The order is CORS, exact method/path whitelist, JWT and Redis validation, signed
identity injection, discovery, then reverse proxy. Only five authentication
routes are public. Similar names and wrong methods remain protected.

etcd supplies an initial snapshot and Watch updates. A disconnected Watch is
rebuilt after bounded backoff and a fresh snapshot. User instances are selected
round-robin. The [49 application routes](API_COMPATIBILITY.md) include 38 for User API
and 11 for Offline. The User API handles contacts, groups and chat tools.

The shared transport bounds dial, TLS, response-header, request, idle, and pool
settings. When discovery has no ready instance, the Gateway returns 503.
A connection failure returns 502.
Shutdown drains HTTP within a deadline and closes discovery, Redis, and idle
proxy connections.

The WebSocket handshake goes to Realtime independently of the HTTP Gateway.
The local web client uses its development proxy and the configured
`RELAYIM_FRONTEND_REALTIME` upstream. Native clients can use the advertised
WebSocket address from the service. Realtime validates the JWT and checks the
exact Redis session before upgrading the connection.
