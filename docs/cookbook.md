# Cookbook

Each snippet takes its inputs from the surrounding application or test. The Go blocks compile in CI. Use a [durable journal](journals.md) for real payments and keep each payment ID stable across retries.

- [Payments and recovery](#send-usdc-with-a-payment-id)
- [Calls, batching, and events](#read-a-historical-balance)
- [Contracts and permissions](#deploy-and-verify)
- [Testing and observability](#preview-a-transaction)

## Send USDC with a payment ID

Bind `token` to the USDC deployment for your chain. Store `paymentID` with the original recipient and amount.

<!-- go:check (ctx context.Context, token *tokens.ERC20Reader, wallet *evmkit.Wallet, recipient common.Address, paymentID string) error -->
```go
amount, err := token.ParseAmount(ctx, "1.5")
if err != nil {
	return err
}

pending, err := token.WithWallet(wallet).TransferAmount(ctx, recipient, amount, evmkit.Key(paymentID))
if err != nil {
	return err
}

receipt, err := pending.Wait(ctx, evmkit.Confirmations(2))
if err != nil {
	return err
}

fmt.Println(receipt.TxHash, amount)
return nil
```

## Resume a payment after a lost response

Use the original sender and journal. Give the retry a fresh context with its own settlement deadline.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, paymentID string) error -->
```go
pending, err := wallet.Pending(ctx, paymentID)
if err != nil {
	return err
}

receipt, err := pending.Wait(ctx)
if errors.Is(err, evmkit.ErrBroadcastUnknown) {
	return fmt.Errorf("payment %s still needs reconciliation: %w", paymentID, err)
}

if err != nil {
	return err
}

fmt.Println(receipt.TxHash)
return nil
```

## Speed up a payment with a fee ceiling

The replacement uses the original nonce. Keep tracking the same payment handle so either signed attempt can win.

<!-- go:check (ctx context.Context, original *evmkit.Pending) error -->
```go
replacement, err := original.SpeedUp(ctx, evmkit.BumpMaxFee(units.Gwei(50)))
if errors.Is(err, evmkit.ErrAlreadyMined) {
	_, err = original.Wait(ctx)
	return err
}

if err != nil {
	return err
}

hash, err := replacement.Hash()
if err != nil {
	return err
}

fmt.Println("submitted fee bump", hash)
_, err = original.Wait(ctx)
return err
```

## Cancel and verify the winner

A submitted cancellation competes with the original attempt. Use `Resolve` before recording the payment as cancelled.

<!-- go:check (ctx context.Context, original *evmkit.Pending) error -->
```go
cancellation, err := original.Cancel(ctx)
if err != nil {
	return err
}

hash, err := cancellation.Hash()
if err != nil {
	return err
}

outcome, err := original.Resolve(ctx)
if err != nil {
	return err
}

fmt.Println(outcome, hash)
return nil
```

## Sweep a wallet with a fixed fee budget

This example is for an EIP-1559 native transfer from a plain account to an address with empty code on a chain without a separate L1 surcharge. The caller supplies both fee caps. The recipient receives the balance minus the maximum execution fee, so residue can remain if actual fees are lower. Settle earlier outgoing transactions before sweeping. On retry, load the journaled sweep by key before recalculating its amount.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, recipient common.Address, paymentID string, feeCap, tip *big.Int) error -->
```go
balance, err := wallet.Client().Balance(ctx, wallet.Address(), evmkit.PendingBlock)
if err != nil {
	return err
}

budget := new(big.Int).Mul(big.NewInt(21_000), feeCap)
value := new(big.Int).Sub(balance, budget)
if value.Sign() <= 0 {
	return evmkit.ErrInsufficientFunds
}

_, err = wallet.SendAndWait(ctx, evmkit.Tx{
	To:             recipient,
	Value:          value,
	Gas:            21_000,
	MaxFee:         feeCap,
	MaxPriorityFee: tip,
}, evmkit.Key(paymentID))
return err
```

## Read a historical balance

Use one block reference for all reads in a report. Choose an endpoint that serves the requested history.

<!-- go:check (ctx context.Context, client *evmkit.Client, owner common.Address, height uint64) error -->
```go
block := evmkit.AtBlock(height)

balance, err := client.Balance(ctx, owner, block)
if err != nil {
	return err
}

nonce, err := client.Nonce(ctx, owner, block)
if err != nil {
	return err
}

fmt.Println(height, units.FormatEther(balance), nonce)
return nil
```

## Batch 100 token balances

A Multicall3 preset runs these reads together. The typed handles keep each balance associated with the batch that produced it.

<!-- go:check (ctx context.Context, client *evmkit.Client, token *tokens.ERC20Reader, holders [100]common.Address) error -->
```go
batch := client.Multi(ctx)
balances := make([]evmkit.MultiValue[*big.Int], len(holders))

for i, holder := range holders {
	balances[i] = token.AddBalanceOf(batch, holder)
}

results, err := batch.Do()
if err != nil {
	return err
}

for i, balance := range balances {
	value, err := balance.Get(results)
	if err != nil {
		return fmt.Errorf("holder %s: %w", holders[i], err)
	}

	fmt.Println(holders[i], value)
}
return nil
```

## Compare two balances of the same token

The amount compares the contract, chain, and precision before doing arithmetic.

<!-- go:check (ctx context.Context, token *tokens.ERC20Reader, ownerA, ownerB common.Address) error -->
```go
first, err := token.BalanceOfAmount(ctx, ownerA)
if err != nil {
	return err
}

second, err := token.BalanceOfAmount(ctx, ownerB)
if err != nil {
	return err
}

difference, err := first.Sub(second)
if err != nil {
	return err
}

fmt.Println(difference)
return nil
```

## Listen for Transfer to my address

Save the cursor with any application state derived from the transfer. A restart can resume from that checkpoint.

<!-- go:check (ctx context.Context, token *tokens.ERC20Reader, recipient common.Address, cursor evmkit.Cursor, save func(tokens.TransferEvent) error) error -->
```go
stream := token.Transfers(ctx, tokens.TransferFilter{
	To: []common.Address{recipient},
})

for transfer, err := range stream.Resume(cursor).Watch() {
	if err != nil {
		return err
	}

	if err := save(transfer); err != nil {
		return err
	}
}

return ctx.Err()
```

## Resolve a recipient once

Resolve before saving the payment record. Reuse the resolved concrete address across later attempts.

<!-- go:check (ctx context.Context, client *evmkit.Client, input string, save func(common.Address) error) error -->
```go
address, err := evmkit.Addr(input).Resolve(ctx, client)
if err != nil {
	return err
}

if address == (common.Address{}) {
	return evmkit.ErrMissingRecipient
}

return save(address)
```

## Deploy and verify

Use the deployment receipt for the address. Check that the selected chain exposes code at the inclusion block.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, initCode []byte, operationID string) error -->
```go
pending, err := wallet.DeployCode(ctx, initCode, evmkit.Key(operationID))
if err != nil {
	return err
}

receipt, err := pending.Wait(ctx, evmkit.UntilFinalized())
if err != nil {
	return err
}

block := evmkit.AtBlock(receipt.BlockNumber.Uint64())

code, err := wallet.Client().Code(ctx, receipt.ContractAddress, block)
if err != nil {
	return err
}

if len(code) == 0 {
	return evmkit.ErrNotFound
}

fmt.Println(receipt.ContractAddress, len(code))
return nil
```

## Read an owner through a verified proxy

The ABI comes from the verified implementation. Calls go through the proxy address.

<!-- go:check (ctx context.Context, client *evmkit.Client, proxy common.Address) error -->
```go
registry, err := contract.FromAddress(ctx, client, proxy)
if err != nil {
	return err
}

owner, err := contract.CallAt[common.Address](ctx, registry, evmkit.Finalized, "owner")
if err != nil {
	return err
}

fmt.Println(owner)
return nil
```

## Sign a permit and hand it to a swap route

Pass a short-lived deadline and the exact allowance to a router method that consumes an EIP-2612 permit. A plain swap method typically requires an existing allowance.

<!-- go:check (ctx context.Context, token *tokens.ERC20Reader, owner *evmkit.Wallet, router common.Address, deadline *big.Int, swapWithPermit func(*big.Int, tokens.PermitSignature) *evmkit.Pending) error -->
```go
amount, err := token.Parse(ctx, "5")
if err != nil {
	return err
}

writer := token.WithWallet(owner)

permit, err := writer.SignPermit(ctx, router, amount, deadline)
if err != nil {
	return err
}

pending := swapWithPermit(amount, permit)

_, err = pending.Wait(ctx)
return err
```

## Delegate an account using its wallet nonce

The wallet signs the authorization with the allocated transaction nonce plus one. Verify the delegate code and the outer call before sending.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, delegate common.Address, operationID string) error -->
```go
pending, err := wallet.Send(ctx, evmkit.Tx{
	To: wallet.Address(),
}, evmkit.Delegate(delegate), evmkit.Key(operationID))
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

## Preview a transaction

Simulation returns the execution output and gas estimate without broadcasting.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, recipient common.Address) error -->
```go
tx := evmkit.Tx{
	To:    recipient,
	Value: units.Ether("0.25"),
}

result, err := wallet.Simulate(ctx, tx)
if err != nil {
	return err
}

fmt.Printf("gas=%d output=%x\n", result.GasUsed, result.Data)
return nil
```

## Read truncated revert data in a log

Inspect the selector and whether the revert came from preflight. Only include raw data if application logging policy permits it.

<!-- go:check (err error, logger *slog.Logger) -->
```go
var revert *evmkit.RevertError
if !errors.As(err, &revert) {
	return
}

logger.Warn("EVM call reverted",
	"selector", fmt.Sprintf("%x", revert.Selector),
	"reason", revert.Reason,
	"simulated", revert.Simulated,
)
```

## Verify that a replacement retains the nonce

Use the simulated chain to control exactly when the replacement can be included.

<!-- go:check (t *testing.T, chain *evmtest.Chain, original *evmkit.Pending) -->
```go
faster, err := original.SpeedUp(t.Context())
if err != nil {
	t.Fatal(err)
}

if faster.Nonce() != original.Nonce() {
	t.Fatal("replacement changed nonce")
}

chain.Mine(1)

if _, err := original.Wait(t.Context()); err != nil {
	t.Fatal(err)
}
```

## Show an ERC-20 balance

Use the selected token’s own decimal precision when showing a raw balance.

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

## Update an allowance on zero-reset tokens

Some tokens require the current nonzero allowance to be reset before setting another nonzero allowance. Use distinct operation IDs for both transactions.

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

## Deposit into an ERC-4626 vault

Read the underlying asset and wait for approval before submitting the deposit.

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

## Wrap native currency

Use the deployed wrapped-native contract for the chain.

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

## Read and transfer an ERC-6909 token

An ERC-6909 balance belongs to an owner and a token ID.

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

## Create a client with endpoint failover

Supply independently hosted endpoints. This example adds authorization to the primary endpoint only.

<!-- go:check (ctx context.Context, primaryRPC, fallbackRPC, authorizationHeader string) error -->
```go
client, err := evmkit.New(ctx,
	evmkit.WithChain(chains.Base()),
	evmkit.WithRPC(primaryRPC, fallbackRPC),
	evmkit.WithRateLimit(10),
	evmkit.WithEndpointMiddleware(primaryRPC,
		middleware.Header("Authorization", authorizationHeader),
	),
)
if err != nil {
	return err
}
defer func() {
	_ = client.Close()
}()

return nil
```

## Start a pinned Anvil fork

Set the upstream fork RPC in the test environment. A pinned height makes it possible to cache and replay the required upstream state.

<!-- go:check (t *testing.T) -->
```go
forkBlock := uint64(22_000_000)
node := evmtest.NewAnvil(t, evmtest.AnvilConfig{
	ForkURL:   os.Getenv("EVM_FORK_RPC"),
	ForkBlock: &forkBlock,
})

client := node.Client()
t.Log(client.ChainID())
```

## Send an offline test payment

Use deterministic accounts and mine a block before waiting for the receipt.

<!-- go:check (t *testing.T) -->
```go
chain := evmtest.New(t)
wallet := chain.Client().WithSigner(chain.Account("alice"))
recipient := chain.Account("bob").Address()

pending, err := wallet.Send(t.Context(), evmkit.Tx{
	To:    recipient,
	Value: units.Ether("1"),
}, evmkit.Key("local-payment"))

if err != nil {
	t.Fatal(err)
}

chain.Mine(1)

if _, err := pending.Wait(t.Context()); err != nil {
	t.Fatal(err)
}

evmtest.AssertBalance(t, chain, recipient, units.Ether("10001"))
```

**Next** · [Runnable examples](examples/README.md)
