# Error reference

Use `errors.Is` to classify failures and `errors.As` to inspect typed errors. `ErrorCode.Guidance()` supplies hints, retry advice, and a link for user-facing diagnostics. `IsRetryable` identifies transient RPC failures, so the caller must also check whether the operation can be repeated.

- [Submission and recovery](#errbroadcastunknown)
- [Nonce coordination](#errnoncetoolow)
- [Execution reverts](#errreverted)
- [Provider failures](#errratelimited)

```go
if errors.Is(err, evmkit.ErrBroadcastUnknown) {
	guidance, _ := evmkit.ErrBroadcastUnknown.Guidance()

	logger.Warn("payment outcome uncertain",
	    "payment_id", paymentID,
	    "hint", guidance.Hint,
	    "docs", guidance.DocsURL,
	)
}
```

`*RPCError` exposes the provider code, method, raw data, and redacted endpoint. Its formatted error omits provider data. `*ConfigError` lists invalid settings, and `*DecodeError` identifies an ABI type mismatch. For a revert, inspect `*RevertError` for the selector, decoded reason, and whether it came from simulation.

## ErrAlreadyMined

Read the existing receipt.

**Retry.** Continue waiting for the existing transaction if more confirmations are needed.

## ErrBroadcastUnknown

Keep the operation ID and signed hash. Resume or rebroadcast the same signed transaction.

**Retry.** Retry the same journaled operation.

## ErrClosed

Create a new open client. Use the original journal for recovery.

**Retry.** After opening the replacement client.

## ErrCustomNonceManager

Reconcile the external allocator with the pending chain nonce and journal.

**Retry.** After repairing the allocator.

## ErrGasOverflow

Inspect the provider gas estimate and choose a valid gas limit.

**Retry.** After reconciling the estimate.

## ErrInsufficientFunds

Fund the sender for value, gas, and any L1 or blob fee.

**Retry.** After funding, using the original operation ID.

## ErrInvalidAddress

Check the hex address or configure a working ENS resolver.

**Retry.** After fixing the address.

## ErrInvalidAuthorization

Check the authorization chain, signature, and authority nonce.

**Retry.** After regenerating the authorization.

## ErrInvalidBlobSidecar

Check the blobs, commitments, proofs, and versioned hashes.

**Retry.** After fixing the sidecar.

## ErrInvalidBlock

Use a standard block tag, AtBlock, or AtHash.

**Retry.** After fixing the input.

## ErrInvalidConstructorArgs

Use contract.Deploy or ABI-encode arguments before calling Wallet.DeployCode.

**Retry.** After fixing the input.

## ErrInvalidFees

Use one fee model and keep the EIP-1559 cap at or above the tip.

**Retry.** After fixing the fees.

## ErrInvalidJournalTransaction

Use Prepare with a transactional journal and local nonce allocation. Commit before broadcasting.

**Retry.** After correcting the transaction boundary.

## ErrInvalidPrivateKey

Check that the signer key is configured as 32 hexadecimal bytes. Keep key material out of logs.

**Retry.** After fixing configuration.

## ErrInvalidRPCResponse

Try another provider and compare results. Check the signed hash before retrying a write.

**Retry.** Reads can be retried. Reconcile writes first.

## ErrInvalidSimulation

Provide at least one block and verify that the node supports the requested simulation.

**Retry.** After fixing the request.

## ErrInvalidTypedTx

Check the transaction type, chain, recipient, and typed fee fields.

**Retry.** After fixing the transaction.

## ErrInvalidValue

Use a non-negative value that fits uint256.

**Retry.** After fixing the input.

## ErrInvalidWaitOptions

Check the wait interval and confirmation options.

**Retry.** Repeat Wait with corrected options.

## ErrJournal

Restore journal access and reconcile the signed transaction before continuing.

**Retry.** After restoring the journal, with the same operation ID.

## ErrKeyReused

Recover the original payload for this ID. Use a new ID only for a distinct operation.

**Retry.** Retry only with the original payload.

## ErrMaxFeeExceeded

Check the configured cap and wait for lower fees or intentionally raise the cap.

**Retry.** After fees or policy change.

## ErrMissingAuthorizations

Provide at least one signed EIP-7702 authorization.

**Retry.** After signing the authorization.

## ErrMissingBatchResult

Pass the results from the same Multi that queued the typed call.

**Retry.** After correcting the batch.

## ErrMissingBytecode

Provide the contract creation bytecode and append ABI-encoded constructor arguments.

**Retry.** After fixing the input.

## ErrMissingGasLimit

Supply Tx.Gas or enable gas estimation.

**Retry.** After fixing the input.

## ErrMissingKey

Supply the existing operation ID. Create a new ID only for an independent operation.

**Retry.** After fixing the input.

## ErrMissingRecipient

Set a nonzero recipient or use a contract deployment method.

**Retry.** After fixing the input.

## ErrMissingTransaction

Provide a signed transaction or inspect the initial submission error.

**Retry.** After recovering the signed bytes.

## ErrNoSigner

Bind a signer with Client.WithSigner before requesting a signature or send.

**Retry.** After configuring the wallet.

## ErrNonceExhausted

Inspect the sender and journal. Use another funded account when the account nonce is exhausted.

**Retry.** Stop using the exhausted nonce range.

## ErrNonceMismatch

Refresh the pending nonce and regenerate any authorization tied to it. Serialize submissions from the sender.

**Retry.** Reconcile the original operation before signing again.

## ErrNonceTooLow

Reconcile the signed hash and pending nonce. Coordinate shared senders with nonce/redis. Give WalletPool a stable signer set.

**Retry.** Look up the original outcome before signing again.

## ErrNotFound

Check the network and hash. A newly submitted transaction may still be pending.

**Retry.** Repeat the lookup after a delay.

## ErrRateLimited

Use backoff, lower request volume, or add another endpoint.

**Retry.** Reads can be retried. Preserve the operation ID for writes.

## ErrReadOnly

Check the client mode before submitting a write.

**Retry.** After intentionally selecting live mode.

## ErrReplaced

Inspect the replacement receipt or check the finalized sender nonce if the winning hash is unknown.

**Retry.** Reconcile the original operation before starting another.

## ErrReverted

Inspect the decoded error, transaction inputs, and current contract state.

**Retry.** After addressing the revert cause.

## ErrSignerChangedTransaction

Stop using this signer and review its transaction serialization.

**Retry.** After fixing the signer.

## ErrSignerMismatch

Use the signer associated with the account that produced the signed transaction.

**Retry.** After correcting the signer.

## ErrUnavailable

Check endpoint connectivity and try a healthy provider with backoff.

**Retry.** Reads can be retried. Reconcile the signed hash for writes.

## ErrUnderpriced

Check current base fees and the node’s replacement policy.

**Retry.** Resume the same operation with a sufficient fee.

## ErrUnsupportedReplacement

Check the receipt or wait for the existing transaction.

**Retry.** Continue tracking the original hash.

## ErrWrongChain

Compare the RPC chain ID and configured preset.

**Retry.** After confirming the destination chain.

**Next** · [Troubleshooting](troubleshooting.md)
