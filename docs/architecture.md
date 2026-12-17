# Transaction and client architecture

The root module owns the EVM client, wallet, contract and token helpers,
event streams, indexer, and local testing tools. The CLI, vet analyzer,
SQL store, signer helpers, and ORM adapters publish as separate modules.

The client verifies provider chain IDs and routes RPC calls. Wallets use the
client for preflight and broadcast, a signer for transaction authorization,
and a chain-scoped store for signed attempts and nonce allocation. The store
commits before the wallet broadcasts. Receipt tracking then observes inclusion,
replacement, and the requested confirmation level.

## Transaction preparation and recovery

A live client either owns a memory store or uses the application's store.
Wallets validate inputs and ordinarily simulate and estimate fees before
asking the store to prepare an attempt. Self-sponsored EIP-7702 delegation
needs the allocated nonce, so its simulation and fee estimation run under
the sender lock. The store reads the sender's key and nonce history
and controls which caller may sign the next attempt. PostgreSQL and MySQL lock
the chain and sender row. SQLite uses its writer lock. Memory uses a separate
lock for each sender in a shared store instance.

The existing journal entry is both an attempt record and, for the first
attempt, the identity record for a keyed operation. Replacement entries link
back to the signed attempt they replace. The store keeps the first key mapping
and reconstructs the active attempt from the replacement ancestry, even when
replica clocks disagree. The key fingerprint excludes fee fields and includes
recipient, value, init code or calldata, access lists, blob versioned hashes
and authorization data. Sender and chain scope are enforced by storage.

The wallet starts broadcast after the store acknowledges the commit. If the
commit outcome is uncertain, the wallet reports the signed identity for
recovery. A subsequent keyed update acquires the same database lock before
signing and can reuse the committed attempt.
Broadcast sends the persisted bytes. A provider timeout can leave those
bytes in the mempool, so recovery continues from their hash. Submission
acknowledgment, actual receipt status, and finality are observed independently.

The SDK does not coordinate other clients that sign or broadcast for the same
account outside the configured store. Provider chain ID checks do not establish
that equal-ID endpoints agree about pending state or the canonical head.
The configured providers must represent the same intended chain. When provider
views differ, applications should give recovery and finality time to reconcile
before deciding to create a new business operation.

## Boundaries for existing integrations

The store owns the preparation commit boundary. Applications that must commit
a business record and the intent to transact together can use an application
outbox and submit the recorded payload and operation key after commit.

The native binding generator emits one concrete binding. It uses the existing
ABI engine for packing, decoding and registered revert selectors. Event
iterators preserve the raw log and cursor. Token readers retain wallet-bound
writers for applications that repeatedly use the same signing account.

[Transaction storage](storage.md) · [Recovery](recovery.md) · [Migration](migration.md)
