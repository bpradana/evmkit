# Operating an evmkit integration

This guide ties together the network settings, transaction journal, and application state for a write-capable integration.

## Provision the integration

1. Choose a chain preset and verify each endpoint with `evmkit doctor`. Use a provider capable of the historical queries and finalized tags your application requires.
2. Create a dedicated signer for the integration. Start with one active sender per signing account. Configure the application’s expected chain ID and record the signer address when starting.
3. Configure a [durable transaction store](storage.md) and set a fee ceiling appropriate to the chain and application. Decide how long callers may wait and what confirmation policy permits an external side effect.
4. Before moving value, exercise the full flow on a testnet and use the local test chain to reproduce lost RPC responses and reverts.

| Record | Examples |
| --- | --- |
| Business identity | Application payment or job ID, chain ID, sender |
| Submission identity | Idempotency key, nonce, signed transaction hash |
| Settlement | Receipt hash, block height and hash, status, confirmation policy |
| Diagnostic context | RPC method and code, provider label without credentials, error classification |

Store the business record durably alongside the journal reference. Transactions and their logs can contain application-specific information. Limit access to raw payloads.

## Handle an incident

| Symptom | Inspect first |
| --- | --- |
| Elevated `ErrRateLimited` | Provider quota, concurrent readers, log range size, and the per-endpoint limit |
| `ErrWrongChain` at startup | Configured chain ID and every endpoint’s reported chain ID |
| Signed transaction with no receipt | Journal entry, transaction hash, sender nonce, provider mempool, and the selected confirmation policy |
| Nonce backlog after a restart | Open prepared transactions and nonce gaps for the same chain and signer |
| Indexer stops with `ErrFinality` | Check whether the provider serves the configured tag. Use a compatible provider or plan a new projection for a policy change. |
| Indexer stops with `ErrCanonical` or `ErrRetention` | Compare the stored checkpoint and canonical history before resuming. Reconcile the projection or rebuild under a new name when the ancestor cannot be verified. |
| Events appear twice after a restart | Cursor persistence and whether effects and deduplication share the same transaction |
| ABI decoding starts failing | Network, contract address, proxy upgrades, and the deployed implementation ABI |

Use `Client.Config()` for effective client settings. Enable structured logging with `WithLogger`. The hooks in `Hooks` run synchronously and should return promptly. Prefer a short callback that records an event for your own worker. Avoid closing the client from within an active callback.

## Recover and reconcile

For an uncertain store commit, query the original store before submitting again. For an uncertain broadcast, recover the saved attempt by its original key and use its hash to inspect the chain. Use the same key and inputs when retrying that action. For a nonce backlog, inspect the journal before running `Wallet.Repair`. When a network transaction and a business record disagree, resolve the chain outcome before allocating another payment.

Use the [error reference](errors.md) to classify failures, [transaction recovery](recovery.md) for interrupted sends, and [event checkpoints](events.md#save-a-checkpoint) for consumers. For the tested release boundaries, see [implementation status](status.md).

**Next** · [Production checklist](production.md)
