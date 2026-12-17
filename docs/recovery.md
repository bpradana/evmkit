# Recover a transaction

Use a stable application key for a logical operation. Before the first send,
persist the key, chain ID, sender, and immutable payment inputs with the
business record. As soon as a signed attempt is available, record its hash and
nonce. The key applies to one sender on one chain. Use a new key for a new
operation with different value, recipient, calldata, access lists, blob
references, or authorizations.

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
| `ErrCommitUnknown` | Check the key on the original store or call `PendingByHash` with the nonce and hash in `*CommitError`. If the key is absent after recovery reads succeed, retry the same key and payload. The wallet stopped before broadcast. |
| Provider rejection with a handle | Inspect the saved attempt and the rejection. Choose whether to rebroadcast or authorize a replacement. |
| `ErrBroadcastUnknown` | Keep the original handle and key. A provider may have accepted the bytes. |
| `ErrBroadcastAcknowledged` | The provider acknowledged the send. Updating its stored submission state failed. The signed attempt remains recoverable. |
| Wait deadline exceeded | Resume with the same key and a new context. |

Inspect gaps with `wallet.PlanRepair(ctx)`. It lists visible stored attempts
and missing nonces relative to a provider's pending state. `wallet.Repair(ctx)`
can rebroadcast persisted bytes. Passing `evmkit.FillNonceGaps()` explicitly
authorizes gas-consuming self-transfers. Run repairs after confirming the
signer, chain and provider view. Cancel and SpeedUp are explicit replacement
operations using the original nonce. The payment can still win while a
cancellation is pending. Call `Resolve` on the original handle to check
which attempt won at finality. Retain the payment record until the outcome
is known.

Idempotency in the store protects the SDK's transaction identity. The
application still owns cross-chain and cross-wallet deduplication and
business rules that require on-chain enforcement.

`SendAndWait` may return a `*evmkit.TransactionError` with the signed nonce and
hash. Its cause remains available through `errors.Is` and `errors.As`.

## Recovery gas

Cancellation and authorized nonce-gap fills estimate the gas for the
zero-value self-transfer and use 21,000 as a minimum. Rollups may include L1 posting costs in the estimate.
A self-transfer from an EIP-7702-delegated sender can execute its delegated
code. An estimation failure returns before the recovery attempt is signed or
saved.
