# Configuration

Use `Dial` when you already have an RPC URL, `New` to compose functional options, `NewFromConfig` for decoded configuration, and `NewFromEnv` for environment settings. Functional options have the highest precedence and are applied in order. Constructors validate settings before connecting and return a `*ConfigError` containing invalid fields.

| Setting | Environment | Default |
| --- | --- | --- |
| Chain ID | `EVM_CHAIN_ID` | Detected from the first reachable endpoint |
| Ordered RPC URLs | `EVM_RPC` | Chain preset, when known |
| WebSocket URL | `EVM_WS` | An explicit WebSocket endpoint |
| Routing | `EVM_ROUTING` | `failover` |
| Timeout per attempt | `EVM_TIMEOUT` | `15s` |
| Retry attempts | `EVM_MAX_RETRIES` | `3` |
| Requests per second per endpoint | `EVM_RATE_LIMIT` | Unlimited |
| Concurrent routed RPC attempts per client | `Config.RPCConcurrency` or `WithRPCConcurrency(n)` | 64 |
| Confirmations | `EVM_CONFIRMATIONS` | Chain preset or 1 |
| Automatic fee strategy | `EVM_GAS_STRATEGY` | `auto` |
| Max fee per gas in wei | `EVM_GAS_MAX_FEE` | Unset |
| Replacement increase and limit | `EVM_GAS_FEE_BUMP`, `EVM_GAS_MAX_BUMPS` | Automatic fee bumping disabled |
| Preflight simulation | `EVM_SIMULATE` | Enabled |
| Mode | `EVM_MODE` | `live` |
| Revert call trace | `EVM_REVERT_TRACE` | Disabled |
| Automatic RPC batching | `EVM_AUTO_BATCH` | Disabled |
| ENS mainnet RPC | `EVM_ENS_RPC` | Current client on Ethereum mainnet |

Live clients use a chain-scoped memory store by default. Pass a durable store with `WithStore` to recover across restarts. The CLI journal commands accept their store URL through `EVM_JOURNAL` or `--store`. [Transaction storage](storage.md)

Use `EnvPrefix("BASE_")` to read `BASE_RPC` and the corresponding variables. URLs in `Config.String()` and `Config.GoString()` are redacted. The struct keeps the original URLs for programmatic use.

In `read_only`, wallet writes and unsafe RPC methods return `ErrReadOnly`. In `dry_run`, `Wallet.Send` simulates and signs, peeks at the pending nonce, and produces a synthetic receipt. Check `receipt.DryRun` when reporting results.

Use `WithEndpointMiddleware(url, ...)` for credentials scoped to a single provider. `WithMiddleware` wraps the logical request. `Quorum(n)` checks agreement across configured endpoints for read requests.

## Choose a constructor

| Constructor | When to use it |
| --- | --- |
| `Dial(ctx, url, opts...)` | One explicit primary URL |
| `New(ctx, opts...)` | Compose presets, multiple endpoints, and policy in Go |
| `NewFromConfig(ctx, cfg, opts...)` | Decode an application-owned file or settings struct first |
| `NewFromEnv(ctx, opts...)` | Read deployment settings from environment variables |

Built-in defaults fill zero-valued fields in `Config`. Use an option to express an explicit zero such as `WithRetry(0, nil)`. Environment values supplied to `NewFromEnv` can also set an explicit zero. Use `WithSimulation(false)` or set the pointer in `Config.Simulate` when deliberately disabling preflight simulation. Environment timeouts accept Go duration strings such as `5s`. JSON decoded directly into `Config.Timeout` uses the numeric nanosecond representation of `time.Duration`.

## Chain identity and routing

Supply an expected chain with `WithChain`, or set `Config.ChainID` or `EVM_CHAIN_ID`. Connecting to an endpoint that reports a conflicting chain ID fails with `ErrWrongChain`. If the expected ID is omitted, evmkit discovers it from a reachable endpoint. With a known preset and no explicit RPC list, evmkit uses the preset’s URLs.

| Routing option | Behavior |
| --- | --- |
| `Failover()` | Tries endpoints in configuration order for retryable operations |
| `RoundRobin()` | Rotates the first endpoint |
| `Fastest()` | Prefers endpoints based on observed latency |
| `Quorum(n)` | Sends eligible reads to multiple endpoints and requires `n` agreeing responses, with a height rule for `eth_blockNumber` |

Environment equivalents are `failover`, `round_robin`, `fastest`, and `quorum:N`. For `eth_blockNumber`, quorum returns the highest height reached by at least `n` providers. This establishes a height, and the block at that height still requires its own agreement check. Other quorum methods compare RPC responses. Reads at latest state can legitimately disagree when nodes observe different heads. Pin a block number or hash when the call requires a consistent reference.

## Timeouts, retries, and lifecycle

`WithTimeout` limits a single endpoint attempt. An eligible request can try multiple endpoints and retry rounds, so give the calling context an overall deadline when latency matters. The default retry policy uses exponential backoff, and rate-limit responses can add a server-specified delay. Wallet rebroadcasts reuse the exact signed bytes.

`WithRPCConcurrency(n)` limits simultaneous routed attempts across the client.
`WithRateLimit` limits request rate per endpoint. Set the concurrency limit in
Go or through the `rpc_concurrency` field of client configuration.

`WithAutoBatch` groups eligible read requests into JSON-RPC batches. It differs from the on-chain `Client.Multi(ctx)` helper, which can call Multicall3. Use a caller-owned context for each request and close a shared client only after its consumers are ready to stop.

## WebSocket and middleware

An RPC list can contain HTTP or WebSocket URLs. Set `WithWebSocket` or `EVM_WS` to provide a separate endpoint for live heads. Event watches still query logs through the RPC pipeline. [Event streams](events.md)

Attach cross-cutting behavior with `WithMiddleware`. To send provider-specific headers, attach `middleware.Header` to the matching URL with `WithEndpointMiddleware`. This avoids sending one provider’s credential to another endpoint during failover.

<!-- go:check (ctx context.Context, primaryRPC, fallbackRPC, authorizationHeader string) error -->
```go
client, err := evmkit.New(ctx,
	evmkit.WithChain(chains.Base()),
	evmkit.WithRPC(primaryRPC, fallbackRPC),
	evmkit.WithRateLimit(10),
	evmkit.WithEndpointMiddleware(primaryRPC,
		middleware.Header("Authorization", authorizationHeader),
	),
)
if err != nil {
	return err
}
defer func() {
	_ = client.Close()
}()

return nil
```

Set `WithLogger` to supply a structured logger. Keep endpoint strings, middleware headers, and provider response data out of application logs. Avoid using a direct `Eth()` connection for requests that depend on evmkit’s routing or middleware. [Migration guide](migration.md)


## Customize the RPC pipeline

Use `Client.RPC().CallContext` for provider methods without an SDK helper.
It passes requests through the client’s routing and mode checks. Use
`WithTransport` when you need to control the exchange of encoded JSON-RPC
messages. The client closes its transport when shut down. Use `WithCache`
to supply an immutable-result cache.

`middleware.Log` records method names, latency, and failure status.
`middleware.RateLimit` can apply a distinct rate per endpoint when installed
separately on each endpoint. Use a chain-scoped cache with
`middleware.CacheImmutable`, which caches block-by-hash lookups. See the
[RPC interface](https://pkg.go.dev/github.com/bpradana/evmkit#RPC) and [Middleware API](https://pkg.go.dev/github.com/bpradana/evmkit/middleware).

## Resolve addresses supplied by users

Use `evmkit.Addr(input).Resolve(ctx, client)` to accept a hexadecimal address or an ENS name at an input boundary. The resolver validates hex checksums and uses the client’s ENS cache for names. For an L2 client, supply an Ethereum mainnet resolver using `WithENSResolver` or `WithENSRPC`. Pass the resolved `common.Address` to wallets, token readers, or generated bindings.

Resolve a payment recipient before recording its idempotency key and preserve the concrete address with the application record. ENS names can be updated between attempts, while the saved operation should keep the same destination.

**Next** · [Transactions](transactions.md)
