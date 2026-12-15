# Transaction storage

The default client uses a chain-scoped in-memory store. Wallets on the same
client share nonce allocation. To coordinate multiple clients in one process,
pass the same `evmkit.NewMemoryStore(chainID)` to each client. Memory keeps
prepared and settled history until the store is discarded. Restarting the
process loses that history. Long-running or high-volume senders should use a
durable store and monitor the size of their transaction history.

## PostgreSQL

Use the optional module at `github.com/bpradana/evmkit/journal/sql`. The
application provides a `database/sql` connection pool and runs the migration.
Use a writable primary for both writes and recovery reads.

<!-- go:check (ctx context.Context, db *sql.DB, rpcURL string) (*evmkit.Client, error) -->
```go
chain := chains.Ethereum()
store := sqljournal.NewPostgreSQL(db, chain.ID)
if err := store.Migrate(ctx); err != nil {
	return nil, err
}

return evmkit.Dial(ctx, rpcURL, evmkit.WithChain(chain), evmkit.WithStore(store))
```

The same wallet calls work with either store. With PostgreSQL, replicas using
the same chain, signer, database, and schema share a sender row lock. Inside
that lock, the store checks the operation key, chooses a nonce, signs and
commits the attempt. It releases the lock before RPC broadcast. A signer must
return signed bytes and must never broadcast or reenter the store. Slow signers
hold the account lock longer, and timeouts should be sized accordingly.

If the connection drops during commit, recover by the original key or by the
nonce and hash in `*evmkit.CommitError`. A keyed retry uses the same payload and
checks for the prior commit under the sender lock before signing. Preserve the
key in the business record. A random key discarded by the caller cannot
deduplicate later independent business requests.

The store enables synchronous commit for each PostgreSQL preparation. Configure PostgreSQL replication to meet the application’s recovery point requirements. A failover to an asynchronous replica can lose an
acknowledged commit. Fence the old primary and verify the new primary's
transaction history before restarting senders after failover. Client.Close
leaves the application-owned pool open.

## SQLite and existing adapters

Use `sqljournal.New(db, sqljournal.SQLite, chainID)`, run the same explicit
migration, and pass the resulting store to `WithStore`. SQLite serializes
database writers, including writers for other senders. Configure a busy
timeout and full synchronous writes in the driver and use a persistent file on a local filesystem.
For a private `:memory:` database, use one database connection or configure
the driver's shared-memory URI. Keep all replicas that share a signer on the
same database. Use PostgreSQL for multi-host coordination.

For existing PostgreSQL or SQLite journals, pause every writer, take a backup,
run `Migrate`, and change the wallet configuration to `WithStore`. The store
reuses `evmkit_entries`, including signed bytes, keys and replacement links.
Resolve historical nonce collisions or gaps before enabling new writers.
Coordinating and legacy writers must never share a signer simultaneously.

Redis and MySQL remain available through the legacy APIs. The Redis nonce and
journal adapters have separate durability boundaries. Run a single active
sender per account on legacy storage and reconcile after failure. For
multi-replica sending, migrate to the atomic PostgreSQL store. [Legacy adapter configuration](journals.md)

The stores retain finalized keys by default. Deleting key history removes
retry protection. Deleting nonce history can remove the local allocation
high-water mark. Preserve those invariants before implementing pruning,
archival or migration procedures. Backups contain broadcastable signed
transactions and need access controls.
