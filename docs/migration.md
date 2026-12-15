# Migrate from ethclient and abigen

## Transaction API and store migration

Use Go 1.26 or newer for the redesigned SDK and CLI.

- Capture both results from wallet, contract and token writes. For early
  validation, simulation or signing failures, the handle is nil. If a handle
  accompanies an error, preserve it and recover the operation before starting
  another. [Submission outcomes](recovery.md)
- Token constructors use the `New` prefix, such as `tokens.NewERC20` and
  `tokens.NewERC721`. Token writes return a pending attempt and an error.
- The default memory store enforces managed nonce ownership. A nonce override
  must match the next managed nonce. Use explicit SpeedUp or Cancel for
  replacements and FillNonceGaps for gas-consuming gap repair.
- Generate native bindings again. They now expose one binding with typed calls,
  wallet parameters on writes, typed errors and event iterators. Constructor
  deployment returns the binding, pending attempt and error.
- For existing PostgreSQL or SQLite data, stop legacy writers, run the explicit
  migration and switch to WithStore. The adapter preserves historical keys and
  attempts. [Storage migration](storage.md)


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

## Coordinated module release

Build this checkout through `go.work` during development. An isolated module
build needs local replacements for the SDK and any changed adapters it imports.
Publish the SDK and SQL adapter versions before publishing a CLI that relies
on their redesigned APIs. Pin the matching SDK and adapter releases in the
CLI's module requirements and regenerate existing native bindings.
