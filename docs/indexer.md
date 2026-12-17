# Embedded event indexer

The embedded indexer maintains SQL projections from EVM logs. A handler uses
the application's database transaction, so its writes commit with the block
checkpoint. Use the [event stream](events.md) for applications that manage
their own cursors and effects.

## Quickstart

Use matching SDK and CLI releases. Generate native bindings with typed
indexer subscriptions. [Install the CLI](cli.md#install)

```sh
evmkit gen --indexer --abi Registry.json --pkg registry --out ./registry
```

Create the tables your handlers use through your regular application
migrations. Pass your existing client and database or a typed adapter:

<!-- go:check (ctx context.Context, client *evmkit.Client, db *sql.DB, address common.Address, startBlock uint64) error -->
```go
idx, err := indexer.New(client, db, indexer.Config{
    Name: "registry",
})
if err != nil {
    return err
}
if err := idx.Register(registry.Index(address, startBlock, registry.OnHashRegistered(
    func(ctx context.Context, tx *sql.Tx, event contract.Event[registry.HashRegisteredEvent]) error {
        _, err := tx.ExecContext(ctx, "INSERT INTO registrations (hash, block_number) VALUES ($1,$2)",
            common.Hash(event.Value.Hash).Hex(), event.Raw.BlockNumber)
        return err
    },
))); err != nil {
    return err
}
if err := idx.Migrate(ctx); err != nil {
    return err
}
return idx.Run(ctx)
```

The [registry implementation](examples/indexregistry/example.go) has complete
registration and revocation handlers. The generated `contract.Event[T]`
exposes the decoded payload in `Value`, the provider log in `Raw`, and its
log cursor through `Cursor()`. Sources supply their own inclusive starting
blocks. Use `IndexMany` for multiple deployments sharing a subscription and
generated event filters such as `TransferFilter{To: recipients}` for indexed
fields. Empty alternatives mean wildcard. Indexed dynamic values arrive as
hashes and cannot be recovered from the topic. Anonymous subscriptions
require an unambiguous topic layout at the deployment. The RPC log itself
contains no signature that distinguishes anonymous events with identical
wire shapes.

## Databases and ORM transactions

| Adapter | Native transaction | PostgreSQL | MySQL 8.4 |
| --- | --- | --- | --- |
| `indexer.SQL(db)` or `indexer.New` | `*sql.Tx` | Yes | Yes |
| `orm.Bun(db)` | `bun.Tx` | Yes | Yes |
| `orm.GORM(db)` | `*gorm.DB` | Yes | Yes |
| `orm.PGX(pool)` | `pgx.Tx` | Yes | PostgreSQL protocol only |

Bun, GORM, and pgx live in the optional `github.com/bpradana/evmkit/indexer/orm`
module. Install it with `go get github.com/bpradana/evmkit/indexer/orm@latest`
from your application module. Use the workspace when building this checkout.
The default SQL adapter takes an application-provided database pool. For
MySQL, set `Config.Dialect` to `indexer.MySQL`, enable
`parseTime=true` in the database/sql driver, and use InnoDB for metadata and
application tables. Use the primary for all transactional operations and
enable durable commit settings. See [storage configuration](storage.md).

Use `NewWithAdapter` with your native adapter. For sqlc backed by
`database/sql`, call `queries.WithTx(tx)` from a handler that takes
`*sql.Tx`. For Bun use `tx.NewInsert()`; for GORM use
`tx.WithContext(ctx).Create(&model)`. For a custom `Adapter[T]`, invoke the
callback once, preserve errors, map empty row results to `sql.ErrNoRows`,
and execute the metadata queries on the same transaction passed to the
handler. A handler should return its error and leave commit and rollback to
the indexer. The caller retains ownership of its pool and client.

For a GORM pool configured with the MySQL driver, the event handler still
takes a native `*gorm.DB` and uses the application's table:

<!-- go:check (ctx context.Context, client *evmkit.Client, db *gorm.DB, address common.Address, startBlock uint64) error -->
```go
idx, err := indexer.NewWithAdapter(client, orm.GORM(db), indexer.Config{
    Name: "registry-mysql",
    Dialect: indexer.MySQL,
})
if err != nil {
    return err
}
if err := idx.Register(registry.Index(address, startBlock, registry.OnHashRegistered(
    func(ctx context.Context, tx *gorm.DB, event contract.Event[registry.HashRegisteredEvent]) error {
        return tx.WithContext(ctx).Table("registrations").Create(map[string]any{
            "hash": common.Hash(event.Value.Hash).Hex(),
            "block_number": event.Raw.BlockNumber,
        }).Error
    },
))); err != nil {
    return err
}
if err := idx.Migrate(ctx); err != nil {
    return err
}
return idx.Run(ctx)
```

## Runnable reference projections

The [reference executable](../indexer/orm/examples/project/main.go) uses
PostgreSQL and a deployed contract. Set `EVM_INDEXER_DSN` and `EVM_RPC`,
create the application table for the selected mode, and run from this checkout:

```sh
go run ./indexer/orm/examples/project --mode registry --name registry-v1 --address "$REGISTRY" --from "$DEPLOYMENT_BLOCK"
go run ./indexer/orm/examples/project --mode transfers --name transfers-v1 --address "$TOKEN_A" --second "$TOKEN_B" --recipient "$RECIPIENT" --from "$DEPLOYMENT_BLOCK"
go run ./indexer/orm/examples/project --mode factory --name factory-v1 --address "$FACTORY" --from "$DEPLOYMENT_BLOCK"
```

```sql
CREATE TABLE registrations (hash text PRIMARY KEY, block_number bigint NOT NULL);
CREATE TABLE transfers (
    token text, sender text, recipient text, amount numeric(78,0),
    block_hash text, log_index bigint, PRIMARY KEY (block_hash,log_index)
);
CREATE TABLE factory_registrations (
    contract text, hash text, block_hash text, log_index bigint,
    PRIMARY KEY (block_hash,log_index)
);
```

Use distinct application projections when running different examples over the
same history. The `bun`, `gorm`, and `pgx` modes demonstrate native typed
insertion of registry events and use the registrations schema. The factory
example uses a factory event whose last 20 indexed bytes encode the child
address. It enables optimistic rollback. The ERC-20 example projects transfer
history. Complete balance reconstruction also depends on token semantics,
including rebases and changes without matching transfer events.

## Processing and recovery guarantees

The indexer depends on the SDK and contract decoder. Generated native
bindings can opt in to depending on the indexer. The SDK core and contract
decoder have no dependency on the indexer, database drivers or an ORM.
Transaction adapters expose native transactions through a generic type.
They run the metadata commands and user handler in the same PostgreSQL or MySQL transaction.

A named checkpoint row pins chain ID, genesis hash, registered sources and
projection version. The lease and checkpoint share that row. Each block
commit locks it and verifies the lease and previous checkpoint before
calling any handlers. RPC fetching occurs outside that transaction. Failed
handlers roll back application and checkpoint writes together. If commit
acknowledgment is lost, the next attempt reconciles the authoritative row.

Finalized, safe and confirmation-based modes use the configured eligible
head. Optimistic mode uses the latest head and durable inverse handlers. The provider must supply a consistent canonical
view and complete logs for the requested block hashes. A committed noncanonical checkpoint halts reconciliation in modes without
rollback. A finality tag failure
requires configuring a supported policy.

```mermaid
flowchart LR
    H[Poll or new-head notification] --> F[Eligible head and canonical logs]
    F --> O[Bounded ordered block buffer]
    O --> T[SQL transaction]
    T --> L[Validate lease and prior checkpoint]
    L --> D[Dispatch typed handlers]
    D --> C[Commit projection and checkpoint]
```

The checkpoint covers complete blocks, including empty ones. Each block
uses a single application and metadata transaction. Events are ordered by
transaction index and log index. Matching handlers run in registration
order. Duplicate observations of one raw log are collapsed before dispatch.
The same event can still reach several registered handlers.

A handler may be called again after rollback. Committed database effects
follow checkpoint advancement within the shared transaction. Queue external
side effects through an application outbox. Sending emails, submitting
transactions or making third-party calls from a handler has a separate
failure boundary. Persist before-images when a rollback handler needs to
reverse updates or deletions.

One replica owns a database-clock lease for a named indexer. Each block or
rollback transaction locks and validates that lease and the expected
checkpoint before invoking handlers. Expired owners cannot commit after a
new owner acquires the lease. Keep the lease longer than normal RPC and
handler latency, use cancellable handlers, and allow context cancellation
to stop indexing. A clean shutdown releases the lease. After process loss,
the lease expires and a standby can resume from the database checkpoint.

`Sync` captures a target and returns when it has reached it. Use `SyncTo`
for an explicit inclusive target that already meets the finality policy. `Run` polls or
uses WebSocket head notifications as wake-up hints and reconciles the same
durable checkpoint. The indexer never uses notification delivery as progress.
`Run` retries transient RPC failures and uncertain apply commits with bounded
backoff and jitter. A deterministic decode error halts processing. Handler
failures default to halting and can opt into bounded retry with
`Config.RetryHandler`. `Status` reads database progress and chain lag.
`WaitForBlockHash` checks observed canonical history after waiting for coverage.

## Finality, reorgs, and replay

Finalized is the default. Safe uses the safe tag. Confirmation depth counts
descendant blocks. For example, depth two requires two blocks after the
indexed block. Wallet waits count the containing block as their first
confirmation. A missing tag is a configuration error. Finalized, safe,
and confirmation policies halt when a committed checkpoint becomes
noncanonical. Optimistic mode requires inverse handlers for every applied
event. It retains a bounded block history, discovers a common ancestor before
rewinding, and rolls handlers back in reverse order. Each rollback block
moves the checkpoint atomically with application state. If the ancestor
cannot be verified within retention, reconcile the projection explicitly.

Dynamic sources are registered through typed address extractors. The indexer
fetches newly discovered addresses in the same block before dispatching in
canonical order. It stores discovery in the same transaction as application
effects and removes orphaned discoveries during optimistic rollback.
Discovery uses one block at a time so workers cannot prefetch stale sources.
Factory discovery is one level deep.

`CacheLogs` retains canonical metadata and raw logs until the application
archives or removes that projection. Plan storage for the entire indexed
history. Use a new indexer name and application projection for a replay.
`ReplayFrom` reads complete cached coverage for identical static sources in
a one-time `Sync`, and verifies each archived block against the chain. Use
a new projection without `ReplayFrom` to rebuild from RPC with new sources.
Changing source filters, deployments, finality or projection version under
an existing name is rejected. The indexer owns no application schema reset.

## Operations and performance

Use provider endpoints that serve historical block headers and complete logs
for the same chain. Exact block hash queries are the default. Optional
`BlockRange` backfills group compatible requests in finalized or safe mode.
The log stream splits provider-limited ranges. The indexer adjusts the outer
window based on density. For a finalized range, it verifies every parent
link and rechecks the canonical tail after fetching logs, before committing
any block in the window. The tail hash commits to the ancestry of the
window. Safe mode rechecks each block before committing. Each database
transaction still commits one block. A provider can omit logs without
reporting an error. Numeric ranges require complete, consistent provider
history and reliable finality tags. A single block above provider capacity
halts with its block context.

The default indexer polls every two seconds, uses a 30-second lease, starts
four fetch workers, and retries transient failures up to its configured retry
budget of three. `Config.Workers` accepts up to 32 and `Config.RetryAttempts`
up to 10. `BlockRange` is disabled by default and accepts up to 512 blocks
for finalized or safe backfills with static sources. Application handlers run
sequentially and should keep transactions short. `Config.Observe` reports bounded operation
names, duration, count and failure status for application metrics. The
callback runs inline and may be concurrent. The failures command reads the
latest recorded failure category and event location. Existing evmkit RPC middleware
can record provider and request metrics. Avoid using hashes or address values
as metric labels.

Use `evmkit indexer status|doctor|verify|checkpoints|sources|failures` with
`--name`, `--rpc`, and `--store`. The store accepts a PostgreSQL or MySQL URL.
`EVM_RPC` and `EVM_INDEXER_STORE` supply the endpoint and store defaults.
[Indexer CLI reference](cli-reference.md#evmkit-indexer)
Supply `--finality safe` or `--finality confirmations --confirmations N` for
the head policy used to display lag on chains with different support. These
commands inspect live RPC and durable metadata without running handlers.

## Diagnose indexer errors

Use `errors.Is` to classify indexer errors. A `ProcessingError` also records
the stage and, when available, the affected block, transaction, and log.

| Error | What to check |
| --- | --- |
| `ErrBusy`, `ErrLeadership` | Check whether another replica holds the named lease or advanced the checkpoint. |
| `ErrIncompatible` | Confirm the chain identity, source configuration, and projection version match the stored checkpoint. Use a new projection identity for an intentional configuration change. |
| `ErrFinality` | Check the provider's configured tag and whether the requested `SyncTo` height is eligible. |
| `ErrCanonical`, `ErrRetention` | Verify the checkpoint and chain history. Reconcile or rebuild the projection if rollback cannot find a retained canonical ancestor. |
| `ErrDecode` | Compare the event subscription and ABI with the deployed contract at the affected block. |
| `ErrCommitUnknown` | Read the checkpoint from the writable primary. When the indexer can reconcile the checkpoint, it can resume from the committed position. |
| `ErrRangeDensity` | Narrow source filters if a single block still exceeds the log budget. |

## Verification and remaining limits

The integration suite uses a simulated EVM and real PostgreSQL 16.4 and
MySQL 8.4.8 databases. Each of the seven adapter and database combinations
exercises application-write rollback, a lost commit acknowledgment, restart
from the checkpoint and expired-leader fencing. Separate integration tests
cover continuous catch-up, replay, provider range-limit fallback, and
same-block discovery followed by an interrupted optimistic rollback.
The real subprocess crash test exercises database/sql on PostgreSQL.
The remaining adapter crash tests inject errors at transaction boundaries.

The fixtures establish behavior for a writable primary. Database primary
failover, live-chain provider behavior under sustained load, and dedicated
WebSocket-disconnect fault injection remain unverified. Numeric range
queries depend on the provider returning complete history. Replay from the
cache is limited to identical static sources. The CLI exposes read-only
inspection. Rebuilding application state requires a new projection or
application-managed migration.

### Historical indexing benchmark

Medians of three local runs on Linux amd64 with Go 1.26.12 and
`GOMAXPROCS=2`. Each operation indexed 16 blocks, with four active blocks,
one deployment, exact block hash queries and one SQL round trip per handler.
All cases made 3,125 RPC requests per 1,000 indexed blocks, including head
and identity reads. The measured commit interval includes the handler and
the full block transaction. Per-event allocations also include processing
of empty blocks.

| Primary | Events per active block | Blocks/s | Events/s | Block transaction | Handler time | Allocations/event |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| PostgreSQL | 1 | 373 | 93 | 1.41 ms | 161 µs | 7,321 |
| PostgreSQL | 8 | 330 | 659 | 1.34 ms | 79 µs | 1,186 |
| MySQL | 1 | 209 | 52 | 3.11 ms | 192 µs | 7,400 |
| MySQL | 8 | 108 | 216 | 5.76 ms | 97 µs | 1,193 |

These workloads use simulated RPC and local databases. Peak memory and cached replay throughput were outside this run. A separate
comparison uses [Ethereum mainnet logs](why-evmkit.md#ethereum-mainnet-indexer-benchmark).

Run the suite with `EVM_TEST_POSTGRES` and `EVM_TEST_MYSQL` set to disposable
test databases or primary servers. The fixtures create isolated PostgreSQL
schemas and MySQL databases. Skip external effects in handlers during tests
and use the existing evmtest accounts, mining and fork helpers.

```sh
go test -race ./indexer/... ./indexer/orm/...
go test ./indexer -run '^$' -fuzz '^FuzzDuplicateLogOrder$' -fuzztime=3s -parallel=2
GOMAXPROCS=2 go test ./indexer/orm -run '^$' -bench '^BenchmarkIndexHistoricalBlocks$' -benchtime=3x -count=3 -benchmem
```
