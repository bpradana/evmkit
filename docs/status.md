# Implementation status

Live clients use an in-memory atomic store by default. PostgreSQL, MySQL and
SQLite reuse existing SQL history and coordinate preparation through the same
wallet API. Use PostgreSQL or MySQL when multiple processes share a signer.

Native bindings provide typed reads, wallet-backed writes, event iterators,
and Solidity error types. Available transaction types include legacy,
access-list, EIP-1559, EIP-4844 blobs, and EIP-7702 authorizations. The
simulated backend supports testing without funding or a blockchain service.

The verification record covers the local suites, PostgreSQL multi-process
coordination, MySQL migration and lost commit acknowledgments. It also
records benchmark results and outstanding release work. Live-chain validation,
database failover testing, and expanded performance characterization remain open.

[Verification](verification.md) · [Migration](migration.md) · [Production](production.md)
