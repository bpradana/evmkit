# Observability

Use `WithLogger` to supply an application-owned structured logger. RPC debug
logs include the method, redacted endpoint, and elapsed time. `client.Providers()`
reports verification status and recent successful latency without probing the
network.

Use `WithTelemetry` for per-provider RPC middleware and wallet hooks.
`middleware.OpenTelemetry` records latency, request counts, retries, failovers
and acknowledged sends. Endpoints are reported by host. Keep method names
within a bounded set when accepting RPC requests from outside the application.
Use receipt gas consumption for actual gas metrics. The wallet's cost estimate
uses fee caps and belongs in a separate observation.

Callbacks run synchronously on the goroutine performing the operation. The
reorganization callback runs on a client-owned receipt watcher and may fire
after Wait returns. Close cancels owned watchers and waits for them to exit.
Callbacks should be safe for concurrent invocation and should complete quickly.
Avoid calling Close or reentering the same wallet's send pipeline from a
callback.

Keep arbitrary payment IDs, addresses and hashes out of metric labels. Use
transaction hashes in access-controlled diagnostic logs or traces. Signed bytes
are broadcastable and should stay in the store. Never record private keys,
mnemonics or provider credentials.

[Transaction recovery](recovery.md) · [Client configuration](configuration.md)
