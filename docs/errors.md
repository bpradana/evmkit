# Error reference

Use `errors.Is` to classify failures and `errors.As` to inspect typed errors. `ErrorCode.Guidance()` supplies hints, retry advice, and a link for user-facing diagnostics. `IsRetryable` identifies transient RPC failures, so the caller must also check whether the operation can be repeated.

- [Submission and recovery](#errbroadcastunknown)
- [Nonce coordination](#errnoncetoolow)
- [Execution reverts](#errreverted)
- [Provider failures](#errratelimited)

<!-- go:check (err error, logger *slog.Logger, paymentID string) -->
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

**Typical cause.** A receipt was found before the wallet could replace the signed attempt.

Read the existing receipt.

**Retry.** Continue waiting for the existing transaction if more confirmations are needed.

**Related.** [ErrReplaced](#errreplaced), [ErrNotFound](#errnotfound)

<!-- go:check (ctx context.Context, pending *evmkit.Pending) error -->
```go
_, err := pending.SpeedUp(ctx)
if errors.Is(err, evmkit.ErrAlreadyMined) {
	_, err = pending.Wait(ctx)
}

return err
```

## ErrBroadcastUnknown

**Typical cause.** A request was interrupted after signing or a node accepted the bytes and the acknowledgment was lost.

Keep the operation ID and signed hash. Resume or rebroadcast the same signed transaction.

**Retry.** Retry the same journaled operation.

**Related.** [ErrUnavailable](#errunavailable), [ErrJournal](#errjournal)

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, paymentID string, err error) error -->
```go
if !errors.Is(err, evmkit.ErrBroadcastUnknown) {
	return err
}

pending, err := wallet.Pending(ctx, paymentID)
if err != nil {
	return err
}

_, err = pending.Wait(ctx)
return err
```

## ErrClosed

**Typical cause.** An operation started after client shutdown began.

Create a new open client. Use the original journal for recovery.

**Retry.** After opening the replacement client.

**Related.** [ErrUnavailable](#errunavailable), [ErrBroadcastUnknown](#errbroadcastunknown)

## ErrCustomNonceManager

**Typical cause.** Wallet.Repair was called on a wallet whose nonce reservations are managed externally.

Reconcile the external allocator with the pending chain nonce and journal.

**Retry.** After repairing the allocator.

**Related.** [ErrNonceTooLow](#errnoncetoolow), [ErrNonceExhausted](#errnonceexhausted)

## ErrGasOverflow

**Typical cause.** The estimate plus the wallet’s safety margin cannot fit in a uint64 gas limit.

Inspect the provider gas estimate and choose a valid gas limit.

**Retry.** After reconciling the estimate.

**Related.** [ErrMissingGasLimit](#errmissinggaslimit), [ErrInvalidRPCResponse](#errinvalidrpcresponse)

## ErrInsufficientFunds

**Typical cause.** Pending native balance is below the value plus maximum execution, L1, and blob fees where applicable.

Fund the sender for value, gas, and any L1 or blob fee.

**Retry.** After funding, using the original operation ID.

**Related.** [ErrMaxFeeExceeded](#errmaxfeeexceeded), [ErrUnderpriced](#errunderpriced)

## ErrInvalidAddress

**Typical cause.** A hexadecimal address is malformed, its checksum is wrong, or name resolution did not return an address.

Check the hex address or configure a working ENS resolver.

**Retry.** After fixing the address.

**Related.** [ErrMissingRecipient](#errmissingrecipient), [ErrWrongChain](#errwrongchain)

## ErrInvalidAuthorization

**Typical cause.** An authorization contains invalid signature values, binds another chain, or recovers a different authority.

Check the authorization chain, signature, and authority nonce.

**Retry.** After regenerating the authorization.

**Related.** [ErrNonceMismatch](#errnoncemismatch), [ErrMissingAuthorizations](#errmissingauthorizations)

## ErrInvalidBlobSidecar

**Typical cause.** A blob transaction is missing blobs or proofs, or the commitment hashes differ from its signed fields.

Check the blobs, commitments, proofs, and versioned hashes.

**Retry.** After fixing the sidecar.

**Related.** [ErrInvalidTypedTx](#errinvalidtypedtx), [ErrInvalidFees](#errinvalidfees)

## ErrInvalidBlock

**Typical cause.** A request supplied multiple block selectors, a malformed hash, or an unsupported tag.

Use a standard block tag, AtBlock, or AtHash.

**Retry.** After fixing the input.

**Related.** [ErrNotFound](#errnotfound), [ErrInvalidRPCResponse](#errinvalidrpcresponse)

## ErrInvalidConstructorArgs

**Typical cause.** Deployment arguments were passed to Wallet.Deploy without ABI encoding.

Use contract.Deploy or ABI-encode arguments before calling Wallet.DeployCode.

**Retry.** After fixing the input.

**Related.** [ErrMissingBytecode](#errmissingbytecode), [ErrReverted](#errreverted)

## ErrInvalidFees

**Typical cause.** The request mixes legacy and EIP-1559 fees, sets the tip above the fee cap, or supplies a negative fee.

Use one fee model and keep the EIP-1559 cap at or above the tip.

**Retry.** After fixing the fees.

**Related.** [ErrMaxFeeExceeded](#errmaxfeeexceeded), [ErrUnderpriced](#errunderpriced)

## ErrInvalidJournalTransaction

**Typical cause.** InTx was used with Send or with a journal or nonce manager that cannot share the SQL transaction.

Use Prepare with a transactional journal and local nonce allocation. Commit before broadcasting.

**Retry.** After correcting the transaction boundary.

**Related.** [ErrJournal](#errjournal), [ErrCustomNonceManager](#errcustomnoncemanager)

## ErrInvalidPrivateKey

**Typical cause.** An environment variable is unset or its value is not a valid 32-byte hexadecimal secp256k1 key.

Check that the signer key is configured as 32 hexadecimal bytes. Keep key material out of logs.

**Retry.** After fixing configuration.

**Related.** [ErrNoSigner](#errnosigner), [ErrSignerMismatch](#errsignermismatch)

## ErrInvalidRPCResponse

**Typical cause.** A provider or middleware returned missing, malformed, or inconsistent JSON-RPC data.

Try another provider and compare results. Check the signed hash before retrying a write.

**Retry.** Reads can be retried. Reconcile writes first.

**Related.** [ErrUnavailable](#errunavailable), [ErrNotFound](#errnotfound)

## ErrInvalidSimulation

**Typical cause.** A simulation request has no blocks or asks the endpoint for an invalid simulation shape.

Provide at least one block and verify that the node supports the requested simulation.

**Retry.** After fixing the request.

**Related.** [ErrInvalidRPCResponse](#errinvalidrpcresponse), [ErrReverted](#errreverted)

## ErrInvalidTypedTx

**Typical cause.** A transaction combines authorization and blob fields, uses legacy fees with a typed payload, or supplies the wrong allowlisted type to SendTyped.

Check the transaction type, chain, recipient, and typed fee fields.

**Retry.** After fixing the transaction.

**Related.** [ErrMissingAuthorizations](#errmissingauthorizations), [ErrInvalidBlobSidecar](#errinvalidblobsidecar)

## ErrInvalidValue

**Typical cause.** The native value is negative or exceeds uint256.

Use a non-negative value that fits uint256.

**Retry.** After fixing the input.

**Related.** [ErrInsufficientFunds](#errinsufficientfunds), [ErrMissingRecipient](#errmissingrecipient)

## ErrInvalidWaitOptions

**Typical cause.** A wait has no valid confirmation count, or automatic replacement is configured with an invalid interval or fee ceiling.

Check the wait interval and confirmation options.

**Retry.** Repeat Wait with corrected options.

**Related.** [ErrMaxFeeExceeded](#errmaxfeeexceeded), [ErrAlreadyMined](#erralreadymined)

## ErrJournal

**Typical cause.** The journal is unavailable, an entry cannot be persisted, or a stored identity conflicts with the signed bytes.

Restore journal access and reconcile the signed transaction before continuing.

**Retry.** After restoring the journal, with the same operation ID.

**Related.** [ErrBroadcastUnknown](#errbroadcastunknown), [ErrKeyReused](#errkeyreused)

## ErrKeyReused

**Typical cause.** A previously used application key now points to different value, calldata, destination, or delegation.

Recover the original payload for this ID. Use a new ID only for a distinct operation.

**Retry.** Retry only with the original payload.

**Related.** [ErrMissingKey](#errmissingkey), [ErrReplaced](#errreplaced)

<!-- go:check (err error, paymentID string) error -->
```go
if errors.Is(err, evmkit.ErrKeyReused) {
	return fmt.Errorf("payment %s differs from the journaled intent: %w", paymentID, err)
}

return err
```

## ErrMaxFeeExceeded

**Typical cause.** Estimated fees or the required replacement increment cross a wallet or per-replacement ceiling.

Check the configured cap and wait for lower fees or intentionally raise the cap.

**Retry.** After fees or policy change.

**Related.** [ErrUnderpriced](#errunderpriced), [ErrInvalidFees](#errinvalidfees)

<!-- go:check (ctx context.Context, pending *evmkit.Pending, logger *slog.Logger) error -->
```go
_, err := pending.SpeedUp(ctx, evmkit.BumpMaxFee(units.Gwei(40)))
if errors.Is(err, evmkit.ErrMaxFeeExceeded) {
	logger.Warn("fee bump deferred", "nonce", pending.Nonce())
}

return err
```

## ErrMissingAuthorizations

**Typical cause.** A set-code transaction contains an empty authorization list.

Provide at least one signed EIP-7702 authorization.

**Retry.** After signing the authorization.

**Related.** [ErrInvalidAuthorization](#errinvalidauthorization), [ErrInvalidTypedTx](#errinvalidtypedtx)

## ErrMissingBatchResult

**Typical cause.** A typed result came from a different batch or was read before a matching batch result existed.

Pass the results from the same Multi that queued the typed call.

**Retry.** After correcting the batch.

**Related.** [ErrInvalidRPCResponse](#errinvalidrpcresponse), [ErrReverted](#errreverted)

## ErrMissingBytecode

**Typical cause.** A contract deployment received an empty bytecode field.

Provide the contract creation bytecode and append ABI-encoded constructor arguments.

**Retry.** After fixing the input.

**Related.** [ErrInvalidConstructorArgs](#errinvalidconstructorargs), [ErrReverted](#errreverted)

## ErrMissingGasLimit

**Typical cause.** Estimation was disabled with NoEstimate and no explicit gas limit was supplied.

Supply Tx.Gas or enable gas estimation.

**Retry.** After fixing the input.

**Related.** [ErrGasOverflow](#errgasoverflow), [ErrInvalidFees](#errinvalidfees)

## ErrMissingKey

**Typical cause.** Journal lookup was attempted with an empty operation ID.

Supply the existing operation ID. Create a new ID only for an independent operation.

**Retry.** After fixing the input.

**Related.** [ErrJournal](#errjournal), [ErrKeyReused](#errkeyreused)

## ErrMissingRecipient

**Typical cause.** A regular wallet send used an unset recipient address.

Set a nonzero recipient or use a contract deployment method.

**Retry.** After fixing the input.

**Related.** [ErrInvalidAddress](#errinvalidaddress), [ErrMissingBytecode](#errmissingbytecode)

## ErrMissingTransaction

**Typical cause.** A replacement was requested for a failed or completed handle without signed bytes.

Provide a signed transaction or inspect the initial submission error.

**Retry.** After recovering the signed bytes.

**Related.** [ErrAlreadyMined](#erralreadymined), [ErrBroadcastUnknown](#errbroadcastunknown)

## ErrNoSigner

**Typical cause.** The client was wrapped with a wallet without a signer, or a wallet pool has no usable signers.

Bind a signer with Client.WithSigner before requesting a signature or send.

**Retry.** After configuring the wallet.

**Related.** [ErrInvalidPrivateKey](#errinvalidprivatekey), [ErrReadOnly](#errreadonly)

## ErrNonceExhausted

**Typical cause.** The pending nonce or local journal nonce reached the supported integer limit.

Inspect the sender and journal. Use another funded account when the account nonce is exhausted.

**Retry.** Stop using the exhausted nonce range.

**Related.** [ErrNonceTooLow](#errnoncetoolow), [ErrCustomNonceManager](#errcustomnoncemanager)

## ErrNonceMismatch

**Typical cause.** A prebuilt transaction or its self-authorization refers to a stale nonce.

Refresh the pending nonce and regenerate any authorization tied to it. Serialize submissions from the sender.

**Retry.** Reconcile the original operation before signing again.

**Related.** [ErrInvalidAuthorization](#errinvalidauthorization), [ErrNonceTooLow](#errnoncetoolow)

<!-- go:check (err error, logger *slog.Logger, paymentID string) -->
```go
if errors.Is(err, evmkit.ErrNonceMismatch) {
	logger.Warn("nonce changed before signing", "payment_id", paymentID)
	// Use Delegate for self-sponsored sends so the wallet signs after reservation.
}
```

## ErrNonceTooLow

**Typical cause.** A different attempt or a concurrent sender already consumed the nonce.

Reconcile the signed hash and pending nonce. Coordinate shared senders with nonce/redis. Give WalletPool a stable signer set.

**Retry.** Look up the original outcome before signing again.

**Related.** [ErrReplaced](#errreplaced), [ErrNonceMismatch](#errnoncemismatch)

<!-- go:check (ctx context.Context, client *evmkit.Client, pending *evmkit.Pending, sender common.Address) error -->
```go
hash, err := pending.Hash()
if !errors.Is(err, evmkit.ErrNonceTooLow) {
	return err
}

nonce, err := client.Nonce(ctx, sender, evmkit.PendingBlock)
if err != nil {
	return err
}

fmt.Println("reconcile", hash, "against pending nonce", nonce)
return nil
```

## ErrNotFound

**Typical cause.** The selected chain, block, or transaction is unavailable at the RPC endpoint. A pending send may not have a receipt yet.

Check the network and hash. A newly submitted transaction may still be pending.

**Retry.** Repeat the lookup after a delay.

**Related.** [ErrUnavailable](#errunavailable), [ErrAlreadyMined](#erralreadymined)

## ErrRateLimited

**Typical cause.** A provider quota, rate limiter, or request size policy blocked the RPC call.

Use backoff, lower request volume, or add another endpoint.

**Retry.** Reads can be retried. Preserve the operation ID for writes.

**Related.** [ErrUnavailable](#errunavailable), [ErrBroadcastUnknown](#errbroadcastunknown)

<!-- go:check (err error, logger *slog.Logger) -->
```go
if errors.Is(err, evmkit.ErrRateLimited) {
	hint, _ := evmkit.ErrRateLimited.Guidance()
	logger.Warn("provider rate limited", "hint", hint.Hint)
	// Let the polling scheduler back off before the next read.
}
```

## ErrReadOnly

**Typical cause.** A write or signing call reached a read-only client, or a replacement was requested outside live mode.

Check the client mode before submitting a write.

**Retry.** After intentionally selecting live mode.

**Related.** [ErrNoSigner](#errnosigner), [ErrInvalidTypedTx](#errinvalidtypedtx)

## ErrReplaced

**Typical cause.** An external transaction or journaled cancellation consumed the original attempt’s nonce.

Inspect the replacement receipt or check the finalized sender nonce if the winning hash is unknown.

**Retry.** Reconcile the original operation before starting another.

**Related.** [ErrNonceTooLow](#errnoncetoolow), [ErrAlreadyMined](#erralreadymined)

<!-- go:check (ctx context.Context, pending *evmkit.Pending) error -->
```go
receipt, err := pending.Wait(ctx)
if errors.Is(err, evmkit.ErrReplaced) && receipt != nil {
	fmt.Println("winning attempt", receipt.TxHash)
}

return err
```

## ErrReverted

**Typical cause.** Preflight simulation or mined execution triggered a contract revert. In the mined case gas was consumed.

Inspect the decoded error, transaction inputs, and current contract state.

**Retry.** After addressing the revert cause.

**Related.** [ErrInvalidValue](#errinvalidvalue), [ErrInvalidAuthorization](#errinvalidauthorization)

<!-- go:check (err error, logger *slog.Logger) -->
```go
var revert *evmkit.RevertError
if errors.As(err, &revert) {
	logger.Warn("transaction reverted",
		"reason", revert.Reason,
		"simulated", revert.Simulated,
	)
}
```

## ErrSignerChangedTransaction

**Typical cause.** A signer returned a transaction whose signed fields differ from the requested transaction.

Stop using this signer and review its transaction serialization.

**Retry.** After fixing the signer.

**Related.** [ErrSignerMismatch](#errsignermismatch), [ErrWrongChain](#errwrongchain)

## ErrSignerMismatch

**Typical cause.** Signature recovery returned an account other than the sender expected by the wallet.

Use the signer associated with the account that produced the signed transaction.

**Retry.** After correcting the signer.

**Related.** [ErrSignerChangedTransaction](#errsignerchangedtransaction), [ErrInvalidPrivateKey](#errinvalidprivatekey)

## ErrUnavailable

**Typical cause.** An RPC endpoint was unreachable, timed out, or produced a transient transport failure.

Check endpoint connectivity and try a healthy provider with backoff.

**Retry.** Reads can be retried. Reconcile the signed hash for writes.

**Related.** [ErrRateLimited](#errratelimited), [ErrBroadcastUnknown](#errbroadcastunknown)

## ErrUnderpriced

**Typical cause.** The node’s minimum price or replacement fee policy rejected the offered fees.

Check current base fees and the node’s replacement policy.

**Retry.** Resume the same operation with a sufficient fee.

**Related.** [ErrMaxFeeExceeded](#errmaxfeeexceeded), [ErrNonceTooLow](#errnoncetoolow)

## ErrUnsupportedReplacement

**Typical cause.** The signed transaction’s type has no supported wallet replacement path.

Check the receipt or wait for the existing transaction.

**Retry.** Continue tracking the original hash.

**Related.** [ErrInvalidTypedTx](#errinvalidtypedtx), [ErrAlreadyMined](#erralreadymined)

## ErrWrongChain

**Typical cause.** The RPC reported a different chain ID from the configured preset or from a prepared transaction.

Compare the RPC chain ID and configured preset.

**Retry.** After confirming the destination chain.

**Related.** [ErrInvalidTypedTx](#errinvalidtypedtx), [ErrSignerMismatch](#errsignermismatch)

**Next** · [Troubleshooting](troubleshooting.md)


## ErrNonceConflict

The requested nonce conflicts with managed state. Inspect the operation and
its attempts. Use SpeedUp or Cancel to replace an existing attempt. Use
PlanRepair before resolving a gap.

## ErrCommitUnknown

The store could not tell whether it committed a signed attempt. Recover by
the original key or use the nonce and hash from `*evmkit.CommitError` with
`wallet.PendingByHash`. A keyed retry coordinates with the database before
it can sign. [Recovery walkthrough](recovery.md)

## ErrBroadcastAcknowledged

The provider acknowledged the broadcast while the store failed to update its
submission state. Wait on the original attempt and restore store connectivity
before depending on tracking updates.
