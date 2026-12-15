# Redesign verification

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

## Benchmarks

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

## Release constraints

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
