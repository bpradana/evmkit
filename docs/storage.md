# Transaction storage

The default client uses a chain-scoped in-memory store. Wallets on the same
client share nonce allocation. To coordinate multiple clients in one process,
pass the same `evmkit.NewMemoryStore(chainID)` to each client. Memory keeps
prepared and settled history until the store is discarded. Restarting the
process loses that history. Long-running or high-volume senders should use a
durable store and monitor the size of their transaction history.

## PostgreSQL

Install the SQL adapter in your module with
`go get github.com/bpradana/evmkit/journal/sql@latest`. The application provides a `database/sql` connection pool and runs the migration.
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
return signed bytes and must never broadcast or reenter the store.

If the connection drops during commit, recover by the original key or by the
nonce and hash in `*evmkit.CommitError`. A keyed retry uses the same payload and
checks for the prior commit under the sender lock before signing. Preserve the
key in the business record. A random key discarded by the caller cannot
deduplicate later independent business requests.

The store enables synchronous commit for each PostgreSQL preparation. Configure PostgreSQL replication to meet the application’s recovery point requirements. A failover to an asynchronous replica can lose an
acknowledged commit. Fence the old primary and verify the new primary's
transaction history before restarting senders after failover. Client.Close
leaves the application-owned pool open.

## MySQL

Use MySQL 8.4 with InnoDB and supply an application-owned `*sql.DB` connected
to the writable primary. Use `innodb_flush_log_at_trx_commit=1` for durable
commit acknowledgments. If binary logging is enabled, use `sync_binlog=1`.
Validate replication durability and fence a former primary before resuming
senders after failover.

<!-- go:check (ctx context.Context, db *sql.DB, rpcURL string) (*evmkit.Client, error) -->
```go
chain := chains.Ethereum()
store := sqljournal.NewMySQL(db, chain.ID)
if err := store.Migrate(ctx); err != nil {
	return nil, err
}

return evmkit.Dial(ctx, rpcURL, evmkit.WithChain(chain), evmkit.WithStore(store))
```

MySQL serializes preparation for each chain and sender using an InnoDB row
lock. All processes that share the signer must use the same database. Recover
uncertain commits on the primary by the original key, or by the nonce and
hash from `*evmkit.CommitError`. MariaDB and MySQL versions older than 8.4
are outside the tested support scope.

## Require transaction keys

Use `evmkit.WithRequireKeys()` for payment workers. Managed live writes,
including preparation and deployments, require a nonblank `evmkit.Key`.
Raw submission can rebroadcast bytes from an existing keyed attempt.
Recovery and replacement keep the original attempt's identity.

The first signer attached to a live client using the built-in memory store
triggers a warning. Use durable storage to preserve signed attempts and
idempotency across process restarts.

## Sender contention

For a new `Send` or `Prepare`, evmkit reads the pending balance and pending
nonce before acquiring the PostgreSQL or MySQL row lock. It ordinarily runs
simulation and estimates gas and execution fees before the lock as well.
During locked preparation it compares the balance snapshot with the transfer
value plus the estimated maximum network fee, including any L1 data fee. It
then signs and persists the attempt. The balance snapshot is advisory. Funds
can change between the lookup and broadcast, and the node may reject the
transaction.

Raw submission and nonce-gap repair fetch the pending nonce before entering
the store transaction. If preparation encounters a prior self-sponsored
EIP-7702 authorization, it releases the store lock, reads the confirmed nonce,
and rechecks local attempts after reacquiring the lock.

New self-sponsored EIP-7702 delegation depends on the allocated nonce, so its
simulation and fee estimation run under the lock. Signing stays inside the
atomic allocation and persistence window. RPC and remote signing latency
during that window increase the time other
replicas wait to prepare transactions for the same chain and sender. Within
one client, a separate sender lock also covers normal preflight and broadcast.
Set deadlines and measure contention under the expected workload when sizing
throughput for a shared signer. [Measured sender contention](verification.md#sender-lock-contention-under-rpc-latency)

## SQLite

Use `sqljournal.New(db, sqljournal.SQLite, chainID)`, run the same explicit
migration, and pass the resulting store to `WithStore`. SQLite serializes
database writers, including writers for other senders. Configure a busy
timeout and full synchronous writes in the driver and use a persistent file on a local filesystem.
For a private `:memory:` database, use one database connection or configure
the driver's shared-memory URI. Keep all replicas that share a signer on the
same database. Use PostgreSQL or MySQL for multi-host coordination.

## Migrate SQL stores

For existing PostgreSQL, MySQL or SQLite journals, pause every writer, take a
backup, run `Migrate`, and change the wallet configuration to `WithStore`.
The store reuses `evmkit_entries`, including signed bytes, keys and replacement
links. MySQL requires both tables to use InnoDB. If a legacy table uses
another engine, convert it while writers are paused before restarting.
Resolve historical nonce collisions or gaps before enabling new writers.

## Application outbox

Commit your business state, immutable payment inputs and operation key to an
outbox in the same application database transaction. After that transaction
commits, have a worker call `wallet.Send` with the stored key and payload.
On a retry, reuse that key and reconcile the original attempt. Treat business
settlement as a separate application state change.

The stores retain finalized keys by default. Deleting key history removes
retry protection. Deleting nonce history can remove the local allocation
high-water mark. Preserve those invariants before implementing pruning,
archival or migration procedures. Backups contain broadcastable signed
transactions and need access controls.
