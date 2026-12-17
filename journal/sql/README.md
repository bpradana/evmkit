# journal/sql

Keep signed transaction attempts in a durable SQL journal and coordinate
nonce allocation across workers that share a sender. The wallet commits a
signed attempt before it broadcasts. If a node accepts a send and loses its
response, the next worker can recover the original hash using the same store,
chain, sender, and business operation ID.

[Storage guide](../../docs/storage.md) · [Go API](https://pkg.go.dev/github.com/bpradana/evmkit/journal/sql)

## Install and choose a database

Use Go 1.26 or newer. Install the module and open a `database/sql` pool with
the driver your application uses.

```sh
go get github.com/bpradana/evmkit/journal/sql@latest
```

| Database | Constructor | Deployment considerations |
| --- | --- | --- |
| PostgreSQL | `sqljournal.NewPostgreSQL(db, chainID)` | Use the writable primary for preparations and recovery reads. |
| MySQL 8.4 | `sqljournal.NewMySQL(db, chainID)` | Use InnoDB and a writable primary. Configure durability for the server and its replication. |
| SQLite | `sqljournal.New(db, sqljournal.SQLite, chainID)` | Use a persistent file and configure a driver busy timeout. SQLite serializes database writers. Use PostgreSQL or MySQL when senders span hosts. |

Run the schema migration before allowing workers to send. The application
owns the pool and closes it after its workers and clients have stopped.

## Set up a Sepolia sender with PostgreSQL

Supply a pool for a writable PostgreSQL database and an RPC URL for Sepolia.
Use the same chain ID in the client, store, and application records.

<!-- go:check (ctx context.Context, db *sql.DB, rpcURL string) (*evmkit.Client, error) -->
```go
network := chains.Sepolia()
store := sqljournal.NewPostgreSQL(db, network.ID)
if err := store.Migrate(ctx); err != nil {
    return nil, err
}
return evmkit.Dial(ctx, rpcURL, evmkit.WithChain(network), evmkit.WithStore(store))
```

Attach a funded testnet signer to the client. Before the first send, persist
the payment ID, chain, sender, and immutable transaction inputs in the
application. The key is scoped to the chain and sender. Reuse it only for
retries of the same operation.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, paymentID string, tx evmkit.Tx) (*evmkit.Pending, error) -->
```go
return wallet.Send(ctx, tx, evmkit.Key(paymentID))
```

Retain the returned handle when available, including on an uncertain
broadcast. Record its signed hash and nonce with the payment.

## Resume after a worker restart

Reconnect with the same store, chain, and sender. Look up the original
payment key and wait with a deadline appropriate to the application.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, paymentID string) (*evmkit.Receipt, error) -->
```go
pending, err := wallet.Pending(ctx, paymentID)
if err != nil {
    return nil, err
}
return pending.Wait(ctx, evmkit.Confirmations(2))
```

| Situation | What to do |
| --- | --- |
| `ErrBroadcastUnknown` | Reuse the key and inspect the saved attempt. The node may already have accepted it. |
| `ErrCommitUnknown` | Reconcile on the authoritative database. Recover by key or use the nonce and hash from `*evmkit.CommitError` with `Wallet.PendingByHash`. |
| `ErrKeyReused` | Compare the new request with the inputs recorded for that business ID. |
| Receipt wait expires | Resume tracking the original attempt with a fresh context. |

[Recovery guide](../../docs/recovery.md) · [CLI journal inspection](../../docs/cli.md#inspect-or-repair-a-transaction-store)

## Migrate and operate the journal

1. For an existing store, pause writers and take a backup. Run `Migrate`
   against the existing database and resume with `WithStore` after checking
   that historical keys and unresolved attempts are available.
2. If multiple workers share a sender, give them the same authoritative
   database and schema. Preparation is serialized per sender while signing
   and persistence finish. Measure lock contention when using a remote signer.
3. After a database failover, fence the previous primary and reconcile
   transaction history before resuming workers. Replication settings
   determine which acknowledged commits are available on the new primary.

Persist business intent in an application outbox when order creation and
enqueueing must commit together. Keep the journal’s key and nonce history
available for retries. Backups contain signed transactions and should be
access-controlled. [Application outbox](../../docs/storage.md#application-outbox) · [Migration procedure](../../docs/storage.md#migrate-sql-stores)
