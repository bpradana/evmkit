# Production checklist

- Verify the RPC chain ID and configure independent endpoints. Test that fallback works within the application timeout.
- Use a durable journal and keep a stable application operation ID. Test recovery after a provider accepts a write but loses the response.
- Coordinate multiple workers that share a sender through a shared nonce manager. Keep the wallet pool signer set stable across retries and reconcile old keys before removing a sender.
- Set gas and fee caps that account for the chain's L1 and blob fees where applicable. Keep enough native currency in each sender for the highest allowed fee.
- Store private keys in an approved signer or secret store. Apply least privilege to signing keys, particularly keys that can upgrade or pause a contract.
- Alert on uncertain broadcasts, nonce gaps, persistent rate limits, low sender balances, and transactions that remain pending outside your normal window.
- Choose confirmation and finality requirements per operation. Store receipt block hashes with any application state that must be reversible on a reorg.
- On shutdown, stop accepting new writes, allow active submissions to finish, preserve pending operation IDs, then close the client. Resume those IDs on startup.

**Next** · [Operations](operations.md)
