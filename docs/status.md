# Implementation status

evmkit v0.4.0 is a pre-1.0 release. Live clients use an in-memory atomic store
by default. The PostgreSQL and SQLite adapters reuse existing transaction
journal data and coordinate preparation through the same wallet API. Use
PostgreSQL when processes share a signer. Redis and MySQL retain their legacy
journal and nonce behavior.

Native bindings provide typed reads, wallet-backed writes, event iterators,
and Solidity error types. Available transaction types include legacy,
access-list, EIP-1559, EIP-4844 blobs, and EIP-7702 authorizations. The
simulated backend supports testing without funding or a blockchain service.

The verification record covers the local suites, PostgreSQL multi-process
coordination, lost commit acknowledgments, Redis AOF, and Foundry. It also
records benchmark results and outstanding release work. Live-chain validation,
database failover testing, and expanded performance characterization remain open.

[Verification](verification.md) · [Migration](migration.md) · [Production](production.md)
