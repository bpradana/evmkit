# Support and verification

The v1 policy applies starting with v1.0.0. [Latest release](https://github.com/bpradana/evmkit/releases/latest)

## v1 compatibility

EVMKit follows semantic versioning across the SDK and optional modules. The 1.x series preserves source compatibility for documented public Go APIs and preserves documented CLI commands, flags, and their behavior. Use matching SDK and CLI versions when generating bindings and run `gen --check` in CI.

The project configuration and deployment manifest each define a version 1 schema. The explainer identifies its JSON result as version 1. Consumers should check the applicable schema or result version before interpreting data. Use the [storage migration procedure](storage.md#migrate-sql-stores) for existing SQL journals and the [indexer replay procedure](indexer.md#finality-reorgs-and-replay) when changing projections. [Project schemas and evidence](project.md)

## Verified deployment scope

| Area | Verification and operating limits |
| --- | --- |
| Managed sends | Local tests cover simulation, signed-attempt persistence, uncertain broadcasts, replacement, and receipt tracking. Live clients use an in-memory store by default. Use a durable store for recovery after a restart. |
| SQL transaction storage | Integration tests cover PostgreSQL and MySQL on writable primaries, including lost commit acknowledgments. SQLite is available for local durable storage. Use PostgreSQL or MySQL when processes on different hosts share a signer. |
| Embedded indexing | Integration tests cover PostgreSQL and MySQL adapters, atomic projection updates, restart, and bounded rollback. Historical throughput figures describe the recorded workload and environment. |
| Live networks | Scheduled read-only smoke checks target Ethereum Sepolia, Base Sepolia, and Arbitrum Sepolia. Verify the RPC methods, chain history, tags, and quotas your own deployment requires. |

Database primary failover and sustained live-provider load remain unverified. Test those conditions with your own provider and database configuration before relying on them. [Verification records](verification.md) · [Production checklist](production.md)
