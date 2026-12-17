# indexer/orm

Use application-owned Bun, GORM, or pgx transactions in an evmkit event
indexer. The adapter passes the native database transaction to each handler.
Projection writes and the checkpoint for that block commit together, so a
restart can resume from the last committed block.

[Indexer guide](../../docs/indexer.md) · [Go API](https://pkg.go.dev/github.com/bpradana/evmkit/indexer/orm)

## Install and choose an adapter

Use Go 1.26 or newer. Install the module in your application and configure
your ORM or driver with a pool connected to a writable primary.

```sh
go get github.com/bpradana/evmkit/indexer/orm@latest
```

| Adapter | Handler receives | Database |
| --- | --- | --- |
| `orm.Bun(db)` | `bun.Tx` | PostgreSQL or MySQL 8.4 |
| `orm.GORM(db)` | `*gorm.DB` | PostgreSQL or MySQL 8.4 |
| `orm.PGX(pool)` | `pgx.Tx` | PostgreSQL |
| `indexer.New(client, db, cfg)` | `*sql.Tx` | PostgreSQL or MySQL 8.4, directly through the SDK |

Set `Config.Dialect` to `indexer.MySQL` for MySQL pools. Use InnoDB for both
checkpoint and projection tables and enable `parseTime=true` in the DSN when
using the database/sql MySQL driver. The application owns its pool and its
schema. Close the pool after stopping the indexer.

## Project a typed event with GORM

Generate native bindings with indexer support. Use the package built from
your contract ABI and create your projection table through your application’s
migration process.

```sh
go install github.com/bpradana/evmkit/cmd/evmkit@latest
evmkit gen --indexer --abi Registry.json --pkg registry --out ./registry
```

This PostgreSQL example uses a `registrations` table with `hash` and
`block_number` columns. Supply an existing GORM pool, the generated package
for the Registry ABI, a client on the deployment’s chain, and the inclusive
start block. Keep the projection name stable across restarts.

<!-- go:check (ctx context.Context, client *evmkit.Client, db *gorm.DB, address common.Address, startBlock uint64) error -->
```go
idx, err := indexer.NewWithAdapter(client, orm.GORM(db), indexer.Config{
    Name: "registry-v1",
})
if err != nil {
    return err
}
source := registry.Index(address, startBlock, registry.OnHashRegistered(
    func(ctx context.Context, tx *gorm.DB, event contract.Event[registry.HashRegisteredEvent]) error {
        return tx.WithContext(ctx).Table("registrations").Create(map[string]any{
            "hash":         common.Hash(event.Value.Hash).Hex(),
            "block_number": event.Raw.BlockNumber,
        }).Error
    },
))
if err := idx.Register(source); err != nil {
    return err
}
if err := idx.Migrate(ctx); err != nil {
    return err
}
return idx.Sync(ctx)
```

`Migrate` creates the indexer’s metadata. `Sync` catches up and returns.
Use `Run` to continue following the chain, or `SyncTo` for an explicit
inclusive target that satisfies the selected finality policy.

## Run the reference app with Bun, GORM, or pgx

From the repository root, set `EVM_INDEXER_DSN` to a PostgreSQL pool and
`EVM_RPC` to a provider that serves the deployed Registry contract and the
finalized block tag. Set `REGISTRY` and `DEPLOYMENT_BLOCK` to that contract’s
address and deployment height. Create the application table in the selected
database.

```sql
CREATE TABLE registrations (hash text PRIMARY KEY, block_number bigint NOT NULL);
```

```sh
go run ./indexer/orm/examples/project -mode gorm -name registry-gorm \
  -address "$REGISTRY" -from "$DEPLOYMENT_BLOCK" -once
```

Use `-mode bun` or `-mode pgx` to try another adapter against a fresh
projection table and identity. [Runnable source](examples/project/main.go)

## Operate and recover

- Write through the transaction passed to the handler. Returning an error
  rolls back its writes with the block checkpoint. A handler can run again
  after rollback, so queue external side effects in an outbox.
- Start with finalized blocks. Optimistic mode requires inverse handlers so
  the indexer can rewind when a reorganization replaces earlier blocks.
- When changing a source or projection version, use a new identity and plan
  how to rebuild the projection. Use `Status` or the CLI to inspect the
  checkpoint and lag before resuming after an incident.

[Finality, reorgs, and replay](../../docs/indexer.md#finality-reorgs-and-replay) · [Indexer diagnostics](../../docs/cli-reference.md#evmkit-indexer)
