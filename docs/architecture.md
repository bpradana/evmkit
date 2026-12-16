# Architecture and migration inventory

The migration baseline is commit `42ec690`. The baseline contained seven Go
modules. The SDK, contract and token helpers, chain configuration, middleware,
events, gas, units, ERC-4337 and evmtest share the root module. The CLI, custom vet
tool, SQL journal, Redis journal, Redis nonce allocator and optional signers
have separate modules.

| Area | Existing implementation to preserve | Migration work |
| --- | --- | --- |
| Client and RPC | Dial and explicit configuration, chain presets, HTTP and WebSocket, failover and quorum, batching and go-ethereum adapters | Verify providers before routing. Initialize transaction infrastructure only for live wallets. |
| Wallet and fees | Simulation and estimation, explicit ceilings, raw and typed submission, legacy, access-list, dynamic, blob and set-code transactions, deploy, replacement and cancellation | Return submission errors directly. Retain attempt identity after signing and distinguish rejected, unknown and acknowledged submissions. |
| Nonces and journal | Client-local allocator, local and node adapters, Redis allocator, in-memory journal and SQL/Redis journals | Coordinate key lookup, nonce selection, signing and persistence atomically. Route all managed preparation through the transaction store. Require authorization for gap-filling transfers. |
| Recovery | Key lookup, persisted bytes, replacement links, canonical receipt polling and reorg tracking | Preserve history and distinguish database commit uncertainty from RPC broadcast uncertainty. Keep inspection separate from repair. |
| Contracts | Dynamic ABI, verified ABI, native and go-ethereum generation, tuples, typed errors, artifact deployments and typed indexed filters | Route generated writes through the wallet's result/error API. Keep ABI-only deployment disabled. |
| Tokens and values | ERC-20, ERC-721, ERC-1155, ERC-4626, ERC-6909, wrapped native, Permit and Permit2. Strict address parsing and decimal arithmetic | Align writes and constructor naming. Document ERC-20 compatibility and amount parsing boundaries. |
| Events | Historical and live iterators, pagination, cursor resume, reorg handling, typed decoding | Preserve cursor and removed-log behavior. Document application checkpoint transaction boundaries. |
| Signers | Local key, mnemonic and keystore, context-aware remote digest signer, signature and payload validation | Preserve the narrow signer API and document lock time for remote signing. |
| Tooling and observability | evmtest simulated chain, Anvil, fault injection and replay, CLI scaffold and diagnostics, hooks, slog and OpenTelemetry | Add tests at the store boundary and distributed coordination tests. Retain scoped metrics and check generated outputs and examples. |

The baseline SQL journal commits entries independently of nonce allocation.
A client-local lock cannot coordinate distinct processes. The legacy
caller-owned SQL transaction can also expose signed bytes before the caller
commits. Redis uses separate allocator and journal operations. A crash
between them can leave an unrecoverable reservation. The unified store replaces these preparation paths.

The existing tests cover transfers, contract deployment, typed transactions,
lost RPC responses, reorgs and legacy SQLite commit and rollback. The missing
baseline cases include independent processes sharing one atomic store,
uncertain database commits, reusable unsigned nonces after store rollback,
and concurrent retries resolving the same durable key. The baseline contains
no Go benchmarks.

## Transaction preparation and recovery

A live client either owns a memory store or uses the application's store.
Wallets perform input checks, simulation and fee estimation before asking the
store to prepare an attempt. The store reads the sender's key and nonce history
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

An attempt becomes available to the wallet only after the store commits. If
commit outcome is uncertain, a subsequent keyed update acquires the same
database lock before it can sign. Its lookup can reuse the committed attempt.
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
