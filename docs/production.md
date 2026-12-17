# Production checklist

- Verify the RPC chain ID and configure independent endpoints. Test that fallback works within the application timeout.
- Use a [durable transaction store](storage.md) and keep a stable application operation ID. Test recovery after a provider accepts a write but loses the response.
- Coordinate multiple workers that share a sender through a shared PostgreSQL or MySQL store. Keep the wallet pool signer set stable across retries and reconcile old keys before removing a sender.
- Set gas and fee caps that account for the chain's L1 and blob fees where applicable. Keep enough native currency in each sender for the highest allowed fee.
- Store private keys in an approved signer or secret store. Apply least privilege to signing keys, particularly keys that can upgrade or pause a contract.
- Alert on uncertain broadcasts, nonce gaps, persistent rate limits, low sender balances, and transactions that remain pending outside your normal window.
- Choose confirmation and finality requirements per operation. Store receipt block hashes with any application state that must be reversible on a reorg.
- On shutdown, stop accepting new writes, allow active submissions to finish, preserve pending operation IDs, then close the client. Resume those IDs on startup.

## Before the first production send

Run the same payment flow against a simulated chain and a supported testnet. Exercise both successful sends and a lost response after node acceptance. Inspect your application database and journal after restarting the worker. Confirm that the same payment ID leads back to the same signed attempt.

Test with enough load to reach your provider quotas. Assign the RPC timeout, retry budget, and receipt timeout separately. A five-second request timeout can coexist with a payment that takes several minutes to settle. On L2 networks include the L1 data fee in treasury and fee-cap calculations.

## Before starting an indexer

- Verify that the provider serves the required finality tag and complete logs for the historical range. Pin the source addresses, start blocks, filters, projection version, and policy for the deployment.
- Run application migrations and `Indexer.Migrate` on the writable database. Make handler writes through the transaction provided by the indexer. Queue external effects through an outbox.
- Test restart from the persisted checkpoint, handler rollback, and a second replica taking over after lease expiration. In optimistic mode, exercise inverse handlers and a reorg deeper than the retention window.
- Alert on checkpoint lag, persistent failures, and stalled progress. Record the projection name and checkpoint number and hash for incident reconciliation. [Indexer guide](indexer.md#operations-and-performance)

## Observe and recover

| Signal | What to correlate | Operator action |
| --- | --- | --- |
| Broadcast outcome unknown | Payment ID, signed hash, sender, nonce | Look up the receipt and resume the journaled operation |
| Repeated underpriced errors | Fee caps, current base fee, pending age | Confirm the fee policy before authorizing a speed-up |
| Nonce too low | Pending and confirmed account nonce, open journal entries | Reconcile all writers for the sender |
| Provider rate limiting | Method, provider, queue delay and rate | Reduce concurrency or use an independent endpoint |
| A receipt disappears | Receipt block hash, canonical head and confirmation policy | Move the application operation back to tracking |

Configure alerts for journal persistence failures separately from provider errors. A journal outage blocks safe recovery even if the RPC is healthy. Restore access to the original journal, identify signed attempts, and resume by payment ID.

During shutdown, stop accepting new payments and give active submit calls time to persist or return their hash. Keep any unfinished payment IDs in application storage so the next worker can resume them. Close the client only after those calls finish.

**Next** · [Operations](operations.md)
