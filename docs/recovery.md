# Recover a transaction

Use a stable application key for a logical operation. Store the key with the
business record. The key applies to one sender on one chain. A second operation
that changes value, recipient, calldata, access lists, blob references or
authorizations requires its own key.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, paymentID string) (*evmkit.Receipt, error) -->
```go
pending, err := wallet.Pending(ctx, paymentID)
if err != nil {
	return nil, err
}

return pending.Wait(ctx)
```

`Pending` loads stored history. `pending.Inspect(ctx)` queries the providers
and returns the known attempts and observed receipts without mutating the
operation. One provider's missing transaction is inconclusive. `Wait` can
rebroadcast the same stored bytes and follows replacement links. Use
`UntilFinalized()` to request the provider's finalized head. A mined revert
can finalize, and a receipt observed at a finite confirmation depth can
still be reorganized.

| Submission result | Action |
| --- | --- |
| No handle and a validation, simulation, or signing error | Fix the reported error. No transaction was broadcast. |
| Store write failed before commit | Restore access and retry the same business key. No transaction was broadcast. |
| `ErrCommitUnknown` | Check the original key or call `PendingByHash` using the nonce and hash in `*CommitError`. The SDK did not send the signed bytes. |
| Provider rejection with a handle | Inspect the saved attempt and the rejection. Choose whether to rebroadcast or authorize a replacement. |
| `ErrBroadcastUnknown` | Keep the original handle and key. A provider may have accepted the bytes. |
| `ErrBroadcastAcknowledged` | The provider acknowledged the send. Updating its stored submission state failed. The signed attempt remains recoverable. |
| Wait deadline exceeded | Resume with the same key and a new context. |

Inspect gaps with `wallet.PlanRepair(ctx)`. It lists visible stored attempts
and missing nonces relative to a provider's pending state. `wallet.Repair(ctx)`
can rebroadcast persisted bytes. Passing `evmkit.FillNonceGaps()` explicitly
authorizes gas-consuming self-transfers. Run repairs after confirming the
signer, chain and provider view. Cancel and SpeedUp are explicit replacement
operations using the original nonce.

Idempotency in the store protects the SDK's transaction identity. The
application still owns cross-chain and cross-wallet deduplication and
business rules that require on-chain enforcement.

`SendAndWait` may return a `*evmkit.TransactionError` with the signed nonce and
hash. Its cause remains available through `errors.Is` and `errors.As`.
