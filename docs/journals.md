# Legacy send journals

New applications should use [atomic transaction storage](storage.md). This guide describes compatibility configuration for existing journals.

A journal stores signed transaction bytes before broadcast. It lets the wallet recover the same hash and nonce when an RPC reply goes missing. A durable journal extends that recovery across process restarts. Use a stable application payment ID as the idempotency key.

## Choose a store

| Store | Setup | Persistence |
| --- | --- | --- |
| Memory | The default | Entries last for the lifetime of one process |
| SQL | `sqljournal.New(db, dialect, chainID)`, then `Migrate(ctx)` | PostgreSQL, SQLite, or MySQL through an application-provided driver |
| Redis | `redisjournal.New(client, prefix, chainID)` | Redis 7.2 or newer with AOF enabled and local fsync confirmation, no eviction, and a recovery plan for failover |

Use a dedicated chain scope per journal. The Redis prefix also provides application isolation. Legacy allocation is local to the client unless a separate `NonceManager` is configured. Use one active sender per account for legacy deployment. For replicas sharing a signer, use the atomic PostgreSQL store.

Treat the journal as sensitive operational data. A party with the signed bytes can broadcast a valid signed transaction. Restrict access to the store and its backups. Transaction hashes and entry states are usually sufficient for logs.

## Configure a SQL journal

Import `github.com/bpradana/evmkit/journal/sql` (package `sqljournal`). Open a `*sql.DB` using your chosen driver and run `Migrate` during setup. Use the same chain preset for your RPC client and journal. Run `Migrate` when upgrading an existing store so it adds the sender and nonce index.

<!-- go:check (ctx context.Context, db *sql.DB, rpcURL string) error -->
```go
store := sqljournal.New(db, sqljournal.PostgreSQL, chains.Base().ID)

if err := store.Migrate(ctx); err != nil {
	return err
}

client, err := evmkit.Dial(ctx, rpcURL,
	evmkit.WithChain(chains.Base()),
	evmkit.WithJournal(store),
)
if err != nil {
	return err
}
defer func() {
	_ = client.Close()
}()

return nil
```

The application owns the database handle. See the [SQLite integration test](../journal/sql/sql_test.go) for a working setup.

## Commit a signed payment with application state

When both records live in the same database, use one SQL transaction.

1. Begin the SQL transaction and write or lock the business payment record.
2. Call `wallet.Prepare(ctx, tx, evmkit.Key(paymentID), evmkit.InTx(dbTx))`. Save relevant metadata, such as the signed hash, with the payment record.
3. Commit the SQL transaction.
4. Call `wallet.SendRaw(ctx, signed)`, then wait for the receipt and record finality separately.

`Prepare` signs and reserves the nonce. Broadcast happens after commit. If commit fails, discard the prepared bytes from that attempt and reconcile with the journal before sending again. A prepared transaction left unsent may block later nonces from the same account.

## Configure a Redis journal

Import `github.com/bpradana/evmkit/journal/redis` (package `redisjournal`) for the Redis journal. For cross-process nonce allocation, import `github.com/bpradana/evmkit/nonce/redis` (package `redisnonce`) and pass `redisnonce.New(redisClient, prefix, client)` to `WithNonceManager` when opening the client, using a separate read client for the nonce source.

Start Redis with AOF enabled and configure it without key eviction. The adapter uses `WAITAOF` to confirm local persistence before a write succeeds. Ensure your deployment supports that command and the application has permission to use it. Upgrade all writers using the same prefix together. The first open-entry or nonce lookup for an existing sender builds that sender’s Redis indexes from the existing journal. This one-time operation scans the sender’s history.

<!-- go:check (ctx context.Context, redisClient *redis.Client, rpcURL string) error -->
```go
store := redisjournal.New(redisClient, "billing:production", chains.Base().ID)

client, err := evmkit.Dial(ctx, rpcURL,
	evmkit.WithChain(chains.Base()),
	evmkit.WithJournal(store),
)
if err != nil {
	return err
}
defer func() {
	_ = client.Close()
}()

return nil
```

Pass a constructed store with `WithJournal`. The `evmkit journal` CLI separately accepts a Redis URL through `--store` or `EVM_JOURNAL`. [CLI reference](cli.md#inspect-or-repair-a-transaction-store)

## Retain payment history

The stores keep finalized and superseded records available to resolve replacements and identify past payments by key. Open-entry lookups exclude settled entries. Deleting historical keys removes their retry protection, so tie any retention policy to the application’s maximum retry window and its durable payment records.

## Recover after an interruption

Reopen the same chain and journal with the same signing account. Use `wallet.Pending(ctx, paymentID)` to look up the stored payment and wait on its existing transaction. If a lookup is absent, reconcile it with the business record before deciding whether to submit.

`Wallet.Repair` compares the journal with the account’s pending nonce. It rebroadcasts stored attempts. Pass `evmkit.FillNonceGaps()` to explicitly authorize signed zero-value self-transfers. Run it with the intended chain, signer, and journal after reviewing those entries. [Recovery and replacements](transactions.md)

**Next** · [Operations](operations.md)
