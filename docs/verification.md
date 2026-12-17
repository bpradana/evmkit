# Redesign verification

## Atomic SQL stores and legacy API removal

Go 1.26.12 passed regular tests, the race suite, vet, lint and binding checks
across the five workspace modules. The four optional modules also passed
race tests with workspace mode disabled and local replacements. The README
examples and 60 guide snippets compiled or ran. Foundry 1.10.1 passed local
deployment and fork tests with Solidity 0.8.24. Govulncheck reported no
vulnerabilities in the tested dependency graph.

The MySQL 8.4.8 and PostgreSQL 16.4 integration tests use local writable
primaries. For each backend, three worker processes share one signer and
database. The test checks that one shared key and six distinct keys produce
seven signed attempts with contiguous nonces. A fresh client rebroadcasts
each saved attempt and the recipient receives all seven transfers.

The MySQL suite also upgrades a legacy InnoDB journal twice, preserves a
finalized entry and its nonce history, injects a signed-write failure, and
verifies recovery from a lost acknowledgment after a real commit. The
PostgreSQL suite exercises the same write and commit failures. The SQLite
suite verifies prepared-attempt recovery and nonce reuse after an aborted
insert. The journal CLI lists stored attempts on both SQL servers.

Database failover, hosted CI and live funded network transactions remain
outside this verification. See the [storage guide](storage.md) for durability settings
and migration requirements.

### Local SQL preparation benchmarks

Both backends use the same wallet workload with a local signer, a simulated
chain, and a database on the same host. These are medians of three runs on
Linux amd64 with Go 1.26.12, `GOMAXPROCS=2`, and `-benchtime=300ms`. Each
measurement includes signing, the database round trips, and commit. Broadcast
and blockchain confirmation are outside this workload.

| Store | Time per attempt | Bytes per attempt | Allocations per attempt |
| --- | ---: | ---: | ---: |
| PostgreSQL 16.4 | 4.99 ms | 74,324 | 1,062 |
| MySQL 8.4.8 | 8.95 ms | 65,912 | 981 |

### Sender lock contention under RPC latency

Two independent evmkit clients and database pools shared one funded sender.
Each worker prepared native transfers in a loop using fixed gas and execution
fees and a simulated RPC transport with an injected delay on one method.
Every run checked for 100 contiguous, unique nonces and one delayed RPC call
per attempt in the delay scenarios. Figures are medians of three runs on
Linux amd64 with Go 1.26.12 and `GOMAXPROCS=2`.

The acquisition interval includes transaction setup and waiting for the row
lock. The hold interval starts as the SQL store enters its preparation
callback and ends when the store returns after commit. These intervals
approximate row-lock wait and hold times. Preparation throughput excludes
broadcast and confirmation. The workload uses a local signer and does not
measure L1 fee lookups, remote signing, or funded-chain traffic.

Before moving the pending-balance lookup outside the store lock, the benchmark measured the following.

| Store | Added RPC delay | Acquire p50 / p95 | Hold p50 / p95 | Prepared attempts/s |
| --- | --- | ---: | ---: | ---: |
| PostgreSQL | None | 3.6 / 7.1 ms | 3.7 / 5.9 ms | 216.9 |
| PostgreSQL | 50 ms pending nonce | 1.1 / 6.7 ms | 3.4 / 7.7 ms | 34.3 |
| PostgreSQL | 10 ms pending balance | 14.0 / 17.5 ms | 14.1 / 17.0 ms | 69.0 |
| PostgreSQL | 50 ms pending balance | 54.1 / 58.1 ms | 54.1 / 58.1 ms | 18.1 |
| MySQL | None | 5.9 / 9.9 ms | 4.7 / 8.0 ms | 160.8 |
| MySQL | 50 ms pending nonce | 1.1 / 4.2 ms | 4.7 / 7.3 ms | 34.5 |
| MySQL | 10 ms pending balance | 16.5 / 20.8 ms | 15.4 / 18.3 ms | 59.7 |
| MySQL | 50 ms pending balance | 57.1 / 79.4 ms | 55.9 / 76.9 ms | 16.2 |

```sh
GOMAXPROCS=2 go test ./journal/sql -run '^$' \
  -bench '^BenchmarkSQLSenderContention$' -benchtime=100x -count=3
```

Set `EVM_TEST_POSTGRES` and `EVM_TEST_MYSQL` to run both cases against local
writable primaries. The benchmark creates and cleans up a PostgreSQL schema
and a MySQL database.

#### Before and after moving the balance lookup

The same benchmark was rerun after moving the pending-balance lookup before
the SQL store update. The transaction still uses the balance snapshot to
check the transfer value and estimated maximum fee before signing. All runs
verified contiguous, unique nonces.

| Store | Added balance delay | Median acquisition | Median hold | Prepared attempts/s |
| --- | ---: | ---: | ---: | ---: |
| PostgreSQL | 10 ms | 14.0 → 1.1 ms | 14.1 → 3.1 ms | 69.0 → 117.4 |
| PostgreSQL | 50 ms | 54.1 → 1.1 ms | 54.1 → 3.2 ms | 18.1 → 33.0 |
| MySQL | 10 ms | 16.5 → 1.2 ms | 15.4 → 4.5 ms | 59.7 → 106.5 |
| MySQL | 50 ms | 57.1 → 1.4 ms | 55.9 → 4.5 ms | 16.2 → 32.7 |

## v0.4.0 baseline

The migration baseline is `42ec690`. The baseline Go tests, vet and binding
generation checks passed in all seven workspace modules on Go 1.27.4.
The redesigned workspace passes the Go test suite and race detector with integration services enabled. The six optional Go modules also build individually with workspace mode disabled and local SDK replacements.

The PostgreSQL integration tests use an isolated schema on PostgreSQL 16.4.
Three separate test processes prepare from the same sender. The parent verifies
that they recovered one shared key, allocated contiguous nonces for six
independent operations, and broadcast and mined the seven existing attempts.
Other tests simulate a lost acknowledgment after a real commit, reject a
signed write at the database, and verify reuse of the rolled-back nonce.
SQLite tests cover reopening a prepared attempt. Redis 7.4.7 tests cover the
legacy journal and allocator with AOF configured to fsync each write. Foundry
1.10.1 tests cover local Anvil startup, fork caching and CLI deployment. The CLI integration test also lists prepared entries against the migrated PostgreSQL schema.

### Benchmarks

The same wallet-level benchmarks ran on the baseline and redesign using Go
1.27.4, Linux amd64 and `GOMAXPROCS=2`. Values are medians of three samples,
using `-benchmem -benchtime=300ms`, before the Go 1.26 dependency refresh. These runs share a development host and
elapsed times vary. Memory cases use evmtest's in-process RPC transport.
The PostgreSQL case includes the local database, transaction lock and fsync.
The examples use a local signer. Neither benchmark measures blockchain
confirmation time or production RPC latency.

| Workflow | Baseline median | Redesign median | Baseline / redesign bytes and allocations per operation |
| --- | ---: | ---: | ---: |
| Dial and close | 0.524 ms | 0.404 ms | 27,895 B and 293 / 23,339 B and 191 |
| Prepare a transaction | 0.913 ms | 1.483 ms | 37,792 B and 561 / 46,269 B and 718 |
| Recover a keyed attempt | 0.224 ms | 0.281 ms | 2,032 B and 42 / 2,144 B and 44 |
| Prepare with PostgreSQL | unavailable | 14.916 ms | unavailable / 74,887 B and 1,034 |

The redesigned Dial verifies the chain in one RPC round trip per healthy
endpoint. Preparation rechecks the network nonce and coordinates each signed
attempt with the shared store. It took longer in this workload. These
measurements do not distinguish local signing time, simulated execution
overhead or the database round trips and fsync latency inside SQL preparation.
The CPU profile of memory preparation had `runtime.cgocall` as its largest flat sample at 15.45%, with the remaining samples spread across runtime and application work. Dedicated ABI, event, large-history, HSM, and contention benchmarks remain open.

### v0.4.0 release constraints

- The PostgreSQL tests use one primary. Failover and replica fencing require
  independent validation. Redis and MySQL remain legacy storage paths.
- The recovery CLI supports PostgreSQL and legacy Redis. Application-owned SQL outbox transactions are
  supported only through the legacy journal path.
- This verification uses local chains. Live funded testnet writes, provider
  failover under load and production operator workflows still need validation.
- The baseline and initial redesign flagged the same 15 package-level
  advisories under Go 1.27.4. The SDK now requires Go 1.26 or newer, and the
  dependency graph selects patched versions of the Go networking package,
  OpenTelemetry, Pion DTLS and klauspost/compress. Use the latest patch of a
  supported Go release for applications and CLI builds.

The final v0.4.0 graph reported no package-level or reachable vulnerabilities
in govulncheck with Go 1.27.5. The Go 1.26 CI and release configuration uses
the latest available patch of that toolchain.

## v0.7.0 project tooling

The v0.6.1 baseline passed workspace package tests before implementation.
An existing wallet preparation benchmark sampled 669 µs/op, 50,535 B/op,
and 757 allocations/op on Linux amd64 with Go 1.26.12. That measures a
different path from the new project tools and provides no direct speed
comparison.

| Local benchmark | Observed time over three runs | Allocations per operation |
| --- | ---: | ---: |
| Load and validate a small YAML project | 73.7–80.2 µs/op | 415 |
| Decode and normalize one ERC-20 call | 1.37–8.25 µs/op | 20 |

These measurements exclude RPC requests. Run
`go test ./config ./explain -run '^$' -bench . -benchmem` to repeat.
A five-second revert-data fuzz run completed 3,540 executions without a failure.
The Go vulnerability scan reported no known vulnerabilities in the workspace.

End-to-end verification built a Foundry registry, deployed it on Anvil,
imported the broadcast manifest, and checked canonical creation and code
evidence. The CLI decoded a successful registration, its event, and a
duplicate registration's Solidity custom error from a call trace. The Bun
reference application resolved the deployment alias and starting block,
then verified one PostgreSQL projection row across initial sync and
restart. The external ABI example generated bindings offline.
