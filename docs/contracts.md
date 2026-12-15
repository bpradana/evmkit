# Contracts and tokens

Use a built-in token wrapper for standard operations, the `contract` package for an ABI available at runtime, or generated bindings for an ABI you ship with your application.

## Read and transfer ERC-20 tokens

Create a reader with `tokens.NewERC20(client, tokenAddress)`. The reader exposes metadata, balances, allowances, and EIP-2612 permit metadata. Balances and allowances are integers in the token’s smallest unit.

<!-- go:check (ctx context.Context, client *evmkit.Client, tokenAddress, owner common.Address) error -->
```go
token := tokens.NewERC20(client, tokenAddress)

raw, err := token.BalanceOf(ctx, owner)
if err != nil {
	return err
}

displayAmount, err := token.Format(ctx, raw)
if err != nil {
	return err
}

fmt.Println(displayAmount)

return nil
```

`token.Parse(ctx, "25.50")` converts a decimal amount to raw units and rejects excess precision. `token.Format` performs the reverse conversion. Both use the contract’s `decimals()` value, which the reader caches after a successful lookup. Confirm the ABI and network if a token lacks metadata.

Call `token.WithWallet(wallet)` to obtain a writer. Approval and transfer are separate operations with distinct application keys. When simulation is enabled, ERC-20 writes reject explicit false or malformed return values and accept the empty return used by older tokens. A successful receipt records only EVM execution status, so inspect contract events or resulting state when token behavior matters.

<!-- go:check (ctx context.Context, token *tokens.ERC20Reader, wallet *evmkit.Wallet, recipient common.Address, paymentID string) error -->
```go
amount, err := token.ParseAmount(ctx, "25.50")
if err != nil {
	return err
}

pending, err := token.WithWallet(wallet).TransferAmount(ctx, recipient, amount, evmkit.Key(paymentID))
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

`EnsureAllowance` skips the send when the current allowance is sufficient. In that case `Wait` returns a synthetic receipt with `NoOp == true` and unset block and transaction fields. Budget the exact allowance your application needs. Integrations that explicitly require a maximum approval can use `tokens.Unlimited()`.

### Change a nonzero allowance on a zero-first token

Some tokens, including USDT on Ethereum, require the current allowance to be zero before setting a new nonzero value. For a token with that rule, check the current allowance, explicitly approve zero if a reset is needed, and wait for settlement before submitting the new approval. Use separate durable keys for both steps and serialize changes for the same owner, token, and spender.

<!-- go:check (ctx context.Context, token *tokens.ERC20Reader, wallet *evmkit.Wallet, spender common.Address, amount *big.Int, approvalID string) error -->
```go
writer := token.WithWallet(wallet)

current, err := token.Allowance(ctx, wallet.Address(), spender)
if err != nil {
	return err
}

if current.Cmp(amount) >= 0 {
	return nil
}

if current.Sign() != 0 {
	reset, err := writer.Approve(ctx, spender, new(big.Int), evmkit.Key(approvalID+"/reset"))
	if err != nil {
		return err
	}
	if _, err := reset.Wait(ctx, evmkit.UntilFinalized()); err != nil {
		return err
	}
}

approval, err := writer.EnsureAllowance(ctx, spender, amount, evmkit.Key(approvalID+"/set"))
if err != nil {
	return err
}
_, err = approval.Wait(ctx, evmkit.UntilFinalized())

return err
```

During the reset the spender's allowance is zero. If the new approval fails, reconcile its receipt or journal entry before retrying with the same key.

## Work with NFTs

Use `tokens.ERC721` for unique token IDs and `tokens.ERC1155` for balances per ID. Their writers expose applicable safe transfer and operator approval methods. A receiving contract must support the relevant receiver interface for safe transfers.

## Read and transact with ERC-4626 vaults

Bind the vault contract with `tokens.NewERC4626(client, vaultAddress)`. `Asset` returns the underlying ERC-20 token address, and `TotalAssets` returns the assets managed by the vault. Inherited ERC-20 reads such as `BalanceOf`, `Decimals`, and `Parse` apply to **vault shares**. To parse an asset amount, use the ERC-20 reader for the address returned by `Asset`.

| Operation | Input limits | Estimate before sending |
| --- | --- | --- |
| `Deposit(assets, receiver)` | `MaxDeposit(receiver)`, in assets | `PreviewDeposit(assets)` returns shares |
| `Mint(shares, receiver)` | `MaxMint(receiver)`, in shares | `PreviewMint(shares)` returns assets required |
| `Withdraw(assets, receiver, owner)` | `MaxWithdraw(owner)`, in assets | `PreviewWithdraw(assets)` returns shares required |
| `Redeem(shares, receiver, owner)` | `MaxRedeem(owner)`, in shares | `PreviewRedeem(shares)` returns assets |

Each write takes a context first and accepts evmkit transaction options after the arguments. `ConvertToAssets` and `ConvertToShares` show fee-exclusive conversions. Vault previews include operation-specific fees, and their results can change before mining. The standard write methods have no transaction-level minimum output or maximum input. Use a suitable vault entry point or a router when a trade needs an enforced slippage bound.

Give the vault enough allowance on the underlying token before depositing or minting. For a withdrawal or redemption on someone else’s behalf, the signer typically needs an allowance on that owner’s vault shares. Use `vault.WithWallet(wallet).Shares()` to access the ERC-20 writer for share approvals and transfers.

<!-- go:check (ctx context.Context, client *evmkit.Client, wallet *evmkit.Wallet, vaultAddress, receiver common.Address, depositID string) error -->
```go
vault := tokens.NewERC4626(client, vaultAddress)

assetAddress, err := vault.Asset(ctx)
if err != nil {
	return err
}

asset := tokens.NewERC20(client, assetAddress)

amount, err := asset.Parse(ctx, "10")
if err != nil {
	return err
}

approval, err := asset.WithWallet(wallet).EnsureAllowance(ctx, vaultAddress, amount)
if err != nil {
	return err
}
if _, err := approval.Wait(ctx); err != nil {
	return err
}

pending, err := vault.WithWallet(wallet).Deposit(ctx, amount, receiver, evmkit.Key(depositID))
if err != nil {
	return err
}
_, err = pending.Wait(ctx)
return err
```

## Wrap and unwrap native currency

Use `tokens.NewWrappedNative(client, wrappedAddress)` with the WETH9-compatible contract for your network. Supply its address explicitly. Read balances with the usual ERC-20 methods. Call `Deposit` with the native amount to send that value to the wrapper. Call `Withdraw` with the wrapped token amount to unwrap the signer’s balance and return native currency to the signer.

<!-- go:check (ctx context.Context, client *evmkit.Client, wallet *evmkit.Wallet, wrappedAddress common.Address, wrapID string) error -->
```go
wrapped := tokens.NewWrappedNative(client, wrappedAddress).WithWallet(wallet)

pending, err := wrapped.Deposit(ctx, units.Ether("0.1"), evmkit.Key(wrapID))
if err != nil {
	return err
}
if _, err := pending.Wait(ctx); err != nil {
	return err
}

return nil
```

This example assumes ETH as the native currency. Use the network’s smallest native unit for `Deposit` and the wrapped contract’s units for `Withdraw`.

## Read and transfer ERC-6909 token IDs

ERC-6909 tracks balances and allowances by token ID. Use `tokens.NewERC6909(client, tokenAddress)` with the deployed multi-token contract address. Supply IDs and amounts as unsigned integers with `*big.Int`, including ID zero. `BalanceOf` and `Allowance` take an explicit ID. Per-ID approvals affect only one token ID, while `SetOperator` applies to all of the owner’s IDs.

<!-- go:check (ctx context.Context, client *evmkit.Client, wallet *evmkit.Wallet, tokenAddress, owner, recipient common.Address) error -->
```go
token := tokens.NewERC6909(client, tokenAddress)
id := big.NewInt(7)

balance, err := token.BalanceOf(ctx, owner, id)
if err != nil {
	return err
}

fmt.Println(balance)

pending, err := token.WithWallet(wallet).Transfer(ctx, recipient, id, big.NewInt(2))
if err != nil {
	return err
}
_, err = pending.Wait(ctx)
return err
```

Amounts are raw units for that specific ID. Use `TransferFrom` when acting on behalf of a different owner with a per-ID allowance or operator permission.

## Read a custom ABI

Use `contract.FromABI` to load ABI JSON, a contract artifact containing an `abi` field, or supported human-readable signatures. Use `MustFromABI` for embedded ABI text when a parse failure should stop startup. Prefer JSON for tuples and complex events.

<!-- go:check (ctx context.Context, client *evmkit.Client, contractAddress common.Address) error -->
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

return nil
```

`Call` defaults to latest state. `CallAt` accepts an explicit block reference. For multiple return values, use a Go struct whose exported fields match the ABI return names. The decoder also handles positional values. A mismatched type can produce a `*evmkit.DecodeError`.

`contract.Write` encodes a method call and returns `(*evmkit.Pending, error)`. Use `contract.WriteValue` for a payable call with native currency. `contract.Deploy` combines constructor inputs with hex bytecode, then submits the deployment through the wallet. The receipt exposes `ContractAddress` after inclusion. [Deployment example](examples/deployment/deployment_test.go)

## Batch reads with Multicall3

Use `Contract.Pack` to build calldata, append calls with `client.Multi(ctx).Add(address, calldata)`, and submit the group with `Do`. Results follow insertion order. Check the error returned by `Do`, then each result’s `Err` before using `contract.Decode[T]`.

Chain presets can supply a Multicall3 address. A chain without one uses parallel RPC reads. Multicall3 invokes targets as the Multicall3 contract, so consider how the target uses the caller address. Parallel requests use latest state independently and can span multiple blocks. For a consistent historical view, use explicit `CallAt` requests. [Runnable batch example](examples/multicall/main.go)

## Generate bindings

Generate once per ABI for typed method names, argument types, and contract-specific errors. Bind with `registry.New(client, address)`, read with `binding.Exists(ctx, hash)`, and pass a wallet to a write such as `binding.Register(ctx, wallet, hash, evmkit.Key(documentID))`. The generated error types work with `errors.As`. A decoded selector can also originate from a nested call. Keep the ABI artifact alongside the Go package and use `gen -check` in CI. [Generator commands](cli.md#generate-bindings)


A generated method such as `binding.WatchRegistered(ctx, fromBlock)` yields typed events and their raw cursors. Use `RegisteredEvents` for historical ranges or filters. [Generated fixture](../cmd/evmkit/testdata/registry/bindings.go)

## Build calls and sign permits

For an ABI-backed write, use `c.Method("transfer", recipient, amount).Send(ctx, wallet, evmkit.Key(paymentID))`. Use `SendValue(ctx, wallet, value, opts...)` for payable methods. For contract creation from pre-encoded initialization code, use `wallet.DeployCode(ctx, initCode, opts...)`. The ABI-aware `contract.Deploy` encodes constructor arguments.

To batch a typed token read, queue `balance := token.AddBalanceOf(batch, owner)`, run `results, err := batch.Do()`, and decode with `balance.Get(results)`. Use `contract.AddCall[T]` for another ABI read.

Use `token.WithWallet(ownerWallet).SignPermit(ctx, spender, amount, deadline)` for EIP-2612. It reads the token's nonce and domain separator and returns Solidity-compatible `V`, `R`, and `S`. For Permit2 AllowanceTransfer, bind with `tokens.NewPermit2(ownerWallet, permit2Address)` and call `SignPermit` with the token, spender, amount, expiration, and deadline. Pass the signed payload to a relayer or submit it with `Permit`. The token's allowance to the Permit2 contract is a separate ERC-20 approval.

## Read a deployed contract’s verified ABI

Use `contract.FromAddress(ctx, client, address)` when the ABI is not available locally. It follows EIP-1967 and standard EIP-1167 proxies and keeps the original address for contract calls. By default it checks Sourcify. Pass `contract.VerifiedABIOptions{EtherscanKey: key}` to enable an Etherscan V2 fallback. The [proxy test](../contract/verified_test.go) demonstrates the binding without contacting a provider.

**Next** · [Events](events.md)
