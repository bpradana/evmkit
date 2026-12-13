# Contracts and tokens

Use a built-in token wrapper for standard operations, the `contract` package for an ABI available at runtime, or generated bindings for an ABI you ship with your application.

## Read and transfer ERC-20 tokens

Create a reader with `tokens.ERC20(client, tokenAddress)`. The reader exposes metadata, balances, allowances, and EIP-2612 permit metadata. Balances and allowances are integers in the token’s smallest unit.

```go
token := tokens.ERC20(client, tokenAddress)

raw, err := token.BalanceOf(ctx, owner)
if err != nil {
	return err
}

displayAmount, err := token.Format(ctx, raw)
if err != nil {
	return err
}

fmt.Println(displayAmount)
```

`token.Parse(ctx, "25.50")` converts a decimal amount to raw units and rejects excess precision. `token.Format` performs the reverse conversion. Both use the contract’s `decimals()` value, which the reader caches after a successful lookup. Confirm the ABI and network if a token lacks metadata.

Call `token.WithWallet(wallet)` to obtain a writer. Approval and transfer are separate operations with distinct application keys.

```go
amount, err := token.Parse(ctx, "25.50")
if err != nil {
	return err
}

pending := token.WithWallet(wallet).Transfer(ctx, recipient, amount, evmkit.Key(paymentID))
receipt, err := pending.Wait(ctx)
if err != nil {
	return err
}

fmt.Println(receipt.TxHash)
```

`EnsureAllowance` returns a completed no-op when the current allowance is sufficient. In that case `Wait` returns a nil receipt and a nil error. Budget the exact allowance needed for your application. `tokens.Unlimited()` is available for integrations that explicitly use a maximum approval. Review the token’s approval behavior when changing a nonzero allowance.

Use `tokens.ERC721` for unique token IDs and `tokens.ERC1155` for balances per ID. Their writers expose applicable safe transfer and operator approval methods. A receiving contract must support the relevant receiver interface for safe transfers.

## Read a custom ABI

Use `contract.FromABI` to load ABI JSON, a contract artifact containing an `abi` field, or supported human-readable signatures. Use `MustFromABI` for embedded ABI text when a parse failure should stop startup. Prefer JSON for tuples and complex events.

```go
registry, err := contract.FromABI(client, contractAddress,
	"[\"function owner() view returns (address)\"]",
)
if err != nil {
	return err
}

owner, err := contract.CallAt[common.Address](ctx, registry, evmkit.Finalized, "owner")
if err != nil {
	return err
}

fmt.Println(owner.Hex())
```

`Call` defaults to latest state. `CallAt` accepts an explicit block reference. For multiple return values, use a Go struct whose exported fields match the ABI return names. The decoder also handles positional values. A mismatched type can produce a `*evmkit.DecodeError`.

`contract.Write` encodes a method call and returns a `*Pending`. Use `contract.WriteValue` for a payable call with native currency. `contract.Deploy` combines constructor inputs with hex bytecode, then submits the deployment through the wallet. The receipt exposes `ContractAddress` after inclusion. [Deployment example](examples/deployment/deployment_test.go)

## Batch reads with Multicall3

Use `Contract.Pack` to build calldata, append calls with `client.Multi(ctx).Add(address, calldata)`, and submit the group with `Do`. Results follow insertion order. Check the error returned by `Do`, then each result’s `Err` before using `contract.Decode[T]`.

Chain presets can supply a Multicall3 address. A chain without one uses parallel RPC reads. Multicall3 invokes targets as the Multicall3 contract, so consider how the target uses the caller address. Parallel requests use latest state independently and can span multiple blocks. For a consistent historical view, use explicit `CallAt` requests. [Runnable batch example](examples/multicall/main.go)

## Generate bindings

Generate once per ABI for typed method names, argument types, and contract-specific errors. Keep the ABI artifact alongside the Go package and use `gen -check` in CI. [Generator commands](cli.md#generate-bindings)
