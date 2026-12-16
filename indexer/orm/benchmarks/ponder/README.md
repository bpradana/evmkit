# Mainnet indexing comparison

The workload uses Ethereum mainnet blocks **24,000,000–24,000,031**, inclusive.
Both applications collect USDC Transfer events and insert the canonical log
identity, block height, sender, recipient, and raw amount into PostgreSQL.
The runner compares every projected row with a separate mainnet log query.

Use Go 1.26, Node.js 22.12 or newer, a provider that can serve the fixed
window, and a disposable PostgreSQL server. The PostgreSQL connection must
allow the runner to create databases. Each trial creates its own database and
drops it after verification. Provider calls are read-only.

Run from the repository root:

```sh
bench_dir=$(mktemp -d)
cp -R indexer/orm/benchmarks/ponder/. "$bench_dir/"
go build -o "$bench_dir/evmkit-bench" ./indexer/orm/benchmarks/ponder
cd "$bench_dir"
npm install --no-fund
BENCH_UPSTREAM=https://eth.drpc.org BENCH_ADMIN_DSN="$POSTGRES_TEST_URL" node compare.mjs
```

Set `BENCH_TRIALS=1` for a smoke run. If your network requires an HTTP proxy,
configure Node to use it, for example with `NODE_USE_ENV_PROXY=1` on Node 24.
The benchmark proxy forwards live RPC calls without a local cache and counts
HTTP requests, JSON-RPC calls, and failures. One Ponder request can contain
multiple batched calls. Each timing starts before process launch and ends at
successful `SyncTo` exit for evmkit or the first successful `/ready` response
for Ponder. That includes application startup, schema setup, historical RPC
fetching, and durable projection writes. The runner polls readiness every
100 ms and validates committed rows outside the timed interval. Public
provider load and caching can vary across runs.

The Go workload reports the count and cumulative duration of canonical
rechecks and block commits. To include an instrumented earlier build, set
`BENCH_BASELINE_BINARY` to its executable path. It must run the same
projection and emit the same timing JSON. The runner rotates the order
of all three engines between trials and checks every projection.

In three trials on dRPC and PostgreSQL 16.4, the finalized-range build
took 2.67 s median, the instrumented v0.6.0 baseline took 6.40 s, and
Ponder 0.18.10 took 5.27 s. They issued 42, 72, and 44 JSON-RPC calls per
trial, respectively, with zero RPC failures. Every trial matched all
1,566 reference rows. The Go build used 1.26.12 and Ponder used Node.js
24.22.3.
