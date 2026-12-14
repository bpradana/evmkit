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

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, binding *bind.BoundContract, amount *big.Int) error -->
```go
opts := evmkit.TransactOpts(wallet)
opts.Context = ctx

tx, err := binding.Transact(opts, "deposit", amount)
if err != nil {
 return err
}

fmt.Println(tx.Hash())

return nil
```

`TransactOpts` adapts the signer. For wallet-controlled nonce allocation and preflight checks, encode the call and send it through `Wallet.Send`. A direct `Eth()` connection in live mode bypasses evmkit middleware and routing.

## Optional modules

The CLI, signer helpers, and persistence adapters publish independently of the core module. Install the desired module at a compatible release tag. The CLI and signer keep their import paths. Redis and SQL constructors use the following packages.

| Previous API | Package | Constructor |
| --- | --- | --- |
| `journal.Redis` | `github.com/bpradana/evmkit/journal/redis` | `redisjournal.New` |
| `nonce.Redis` | `github.com/bpradana/evmkit/nonce/redis` | `redisnonce.New` |
| `journal.SQL` | `github.com/bpradana/evmkit/journal/sql` | `sqljournal.New` |

Existing stores retain the same data format.

`Client.Nonce` and `Client.Code` now accept `...BlockRef`. Calls without a selector still read pending nonce and latest code. Update any interfaces that declare either method to include the variadic argument.

Use `Wallet.DeployCode` when you already have initialization code. `Wallet.Deploy` remains available for existing callers. Use `c.Method(...).Send(...)` or the existing `contract.Write` when submitting an ABI-backed method.

Regenerate existing native bindings to get `common.Address` for ABI addresses, including `[]common.Address` for address arrays. Update handwritten interfaces that used the former array types.


## Typed sends and batches

Use `Wallet.Send` with the typed fields in `Tx` to allocate and simulate EIP-7702 and EIP-4844 transactions automatically. Prepared transactions passed to `SendTyped` must match the next allocated wallet nonce.

`contract.AddCall` and token `Add*` methods return a typed handle. Take batch execution errors from `Multi.Do` and call errors from `handle.Get(results)`. Pass results from the batch that created the handle.

The wallet supplies the owner for both `SignPermit` methods. Remove the owner argument from calls to `SignPermit`. The on-chain submission methods still take an owner so relayers can submit another account's permit.

**Next** · [CLI](cli.md)
