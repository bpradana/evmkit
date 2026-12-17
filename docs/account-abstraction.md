# Account abstraction and signed permissions

- [EIP-7702 delegation](#delegate-an-account-with-eip-7702)
- [ERC-4337 operations](#submit-an-erc-4337-operation)
- [Permit2 allowances](#sign-a-permit2-allowance)

## Delegate an account with EIP-7702

Delegation lets an externally owned account run another contract’s code in its own execution context. Inspect the deployed delegate and the behavior of any initialization call before signing. Use `Delegate` for the self-sponsored case. The wallet reserves the outer nonce and signs the authorization at nonce plus one. A zero address revokes delegation.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, delegate common.Address, operationID string) error -->
```go
recipient := wallet.Address()

receipt, err := wallet.SendAndWait(ctx, evmkit.Tx{
	To: recipient,
}, evmkit.Delegate(delegate), evmkit.Key(operationID))
if err != nil {
	return err
}

block := evmkit.AtBlock(receipt.BlockNumber.Uint64())

code, err := wallet.Client().Code(ctx, recipient, block)
if err != nil {
	return err
}

if delegate == (common.Address{}) && len(code) == 0 {
	return nil
}

actual, ok := types.ParseDelegation(code)
if !ok || actual != delegate {
	return fmt.Errorf("delegation differs from intended address %s", delegate)
}
return nil
```

For a relayed send, sign with the authority wallet using `SignPendingSetCodeAuthorization(ctx, delegate, false)`. Pass that authorization in the paying wallet’s `Tx.AuthorizationList`. Keep the authority’s nonce available while the relayer submits it. When revoking, expect cleared delegation code. After a failed or uncertain execution, inspect the actual code and nonce before attempting another delegation.

A fee bump preserves the authorization list and transaction type. Cancellation submits a plain EIP-1559 self-transfer using the same outer nonce. If the original wins, its authorization can still take effect. Wait for settlement and inspect the delegation state.

## Submit an ERC-4337 operation

The bundler submits user operations to a versioned EntryPoint contract.
Use `userop.New` with an explicit EntryPoint or `userop.NewForChain` with
a chain preset and version. Call `bundler.SupportedEntryPoints` to check what
the bundler advertises before estimating or submitting. [User-operation API](https://pkg.go.dev/github.com/bpradana/evmkit/userop)

Obtain the account’s nonce and populate the account, call, gas, and paymaster
fields. Gas estimation may require a placeholder signature compatible with the
account’s validation rules. Sign again after the gas and fee fields are final.

<!-- go:check (ctx context.Context, bundler *userop.Bundler, owner *evmkit.Wallet, operation userop.Operation, domain userop.HashConfig) error -->
```go
estimate, err := bundler.EstimateGas(ctx, operation)
if err != nil {
	return err
}

operation.CallGasLimit = estimate.CallGasLimit
operation.VerificationGasLimit = estimate.VerificationGasLimit
operation.PreVerificationGas = estimate.PreVerificationGas

signed, err := userop.SignSimpleAccount(ctx, owner, operation, domain)
if err != nil {
	return err
}

hash, err := bundler.Send(ctx, signed)
if err != nil {
	return err
}

fmt.Println("user-operation hash", hash)
return nil
```

This signing helper applies to v0.7 SimpleAccount. For v0.8, compute the operation digest with `userop.Hash` and use the signing scheme expected by the smart account. With the EIP-7702 factory marker, supply the current delegation address or a matching new authorization. Include any authorization overhead in the gas fields supplied to the bundler.

Query `bundler.Receipt(ctx, hash)` until it returns a receipt or the operation’s deadline expires. The outer transaction may succeed while the individual operation fails. Use the user-operation receipt’s `Success` and `Reason` to record the result.

## Sign a Permit2 allowance

First approve the Permit2 contract on the ERC-20 token. Then sign a Permit2 allowance for the spender. Set the token, amount, expiration, and signature deadline explicitly. The owner is the signing wallet. Use the verified preset address or pass your deployment address for a custom chain.

<!-- go:check (ctx context.Context, owner, relayer *evmkit.Wallet, token, spender common.Address, amount *big.Int, expiration uint64, deadline *big.Int, operationID string) error -->
```go
issuer := tokens.NewPermit2(owner)

permit, signature, err := issuer.SignPermit(ctx, token, spender, amount, expiration, deadline)
if err != nil {
	return err
}

submitter := tokens.NewPermit2(relayer)
pending, err := submitter.Permit(ctx, owner.Address(), permit, signature, evmkit.Key(operationID))
if err != nil {
	return err
}

receipt, err := pending.Wait(ctx)
if err != nil {
	return err
}

fmt.Println(receipt.TxHash)
return nil
```

Use the same chain and Permit2 deployment for the owner and relayer. A signature can authorize spending before anyone pays gas. Give it a limited scope and deadline, and avoid logging signature bytes.

**Next** · [Signers](signers.md)
