# Migrate from ethclient and abigen

Change the RPC constructor first. Addresses, hashes, and ABI types are shared with go-ethereum.

| ethclient | evmkit |
| --- | --- |
| `ethclient.DialContext(ctx, url)` | `evmkit.Dial(ctx, url)` |
| `rpc.BalanceAt(ctx, owner, nil)` | `client.Balance(ctx, owner)` |
| `rpc.BalanceAt(ctx, owner, blockNumber)` | `client.Balance(ctx, owner, evmkit.AtBlock(height))` |
| `rpc.TransactionReceipt(ctx, hash)` | `client.Receipt(ctx, hash)` |
| `rpc.Client().CallContext(ctx, &out, method, args...)` | `client.RPC().CallContext(ctx, &out, method, args...)` |

Pass `*evmkit.Client` where a binding accepts `bind.ContractBackend` or `bind.DeployBackend`.

```go
binding, err := vault.NewVault(vaultAddress, client)
if err != nil {
	return err
}

opts := evmkit.TransactOpts(wallet)
opts.Context = ctx

tx, err := binding.Deposit(opts, amount)
```

`TransactOpts` adapts the signer. For wallet-controlled nonce allocation and preflight checks, encode the call and send it through `Wallet.Send`. A direct `Eth()` connection in live mode bypasses evmkit middleware and routing.
