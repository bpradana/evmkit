# Migrate from ethclient and abigen

## Upgrade from v0.7.0

For the v1.0.0 release, use Go 1.26 or newer. The SDK and five optional
modules retain their existing import paths. Upgrade the modules you use
to the same release, use the matching CLI to regenerate native bindings
and run `gen --check`. Run your application tests with the upgraded
dependencies before deploying. Keep the original transaction keys,
journal history, and indexer checkpoints with the deployment.

The migration steps below apply when adopting evmkit from go-ethereum or
upgrading an integration that still uses the older transaction APIs.

## Transaction API and store migration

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
- For existing PostgreSQL, MySQL or SQLite data, stop legacy writers, run the explicit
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

The CLI, vet analyzer, signer helpers, SQL adapter, and indexer ORM adapters
publish as separate Go modules. Install matching release tags. The SQL adapter remains at
`github.com/bpradana/evmkit/journal/sql`. Use `sqljournal.NewPostgreSQL`,
`sqljournal.NewMySQL` or `sqljournal.New(db, sqljournal.SQLite, chainID)`.

## Removed compatibility APIs

| Removed | Migration |
| --- | --- |
| `WithNonceManager`, `WithJournal`, `NonceManager`, `Journal`, `JournalHistory`, standalone `nonce` package | Use the default store or pass a shared `Store` with `WithStore`. |
| `NewMemoryJournal` | Use `NewMemoryStore(chainID)`. |
| `InTx`, `TransactionalJournal`, `PutInTx`, `ByKeyInTx`, `OpenInTx` | Use the store-owned preparation transaction and record business intent through an [application outbox](storage.md#application-outbox). |
| `Wallet.Deploy`, `Pending.Err` | Use `Wallet.DeployCode` or `contract.Deploy` and handle the error returned by the write method. |
| Redis adapters and CLI `--prefix` | Move to PostgreSQL or MySQL. The CLI reads a SQL URL from `EVM_JOURNAL` or `--store`. |

Pass persistence explicitly through `WithStore`. Remove the old SDK `journal`
configuration field. The CLI still reads `EVM_JOURNAL`.

Before moving from Redis, stop the writers and resolve pending or unknown
attempts against the original Redis state and the chain. Preserve the operation
keys and signed history needed to recover payments. This release does not
provide an automatic Redis importer. Keep old retries disabled until their
operations are accounted for on the new system.

`Client.Nonce` and `Client.Code` now accept `...BlockRef`. Calls without a selector still read pending nonce and latest code. Update any interfaces that declare either method to include the variadic argument.

Use `Wallet.DeployCode` when you already have initialization code. Use `c.Method(...).Send(...)` or the existing `contract.Write` when submitting an ABI-backed method.

Regenerate existing native bindings to get `common.Address` for ABI addresses, including `[]common.Address` for address arrays. Update handwritten interfaces that used the former array types.


## Typed sends and batches

Use `Wallet.Send` with the typed fields in `Tx` to allocate and simulate EIP-7702 and EIP-4844 transactions automatically. Prepared transactions passed to `SendTyped` must match the next allocated wallet nonce.

`contract.AddCall` and token `Add*` methods return a typed handle. Take batch execution errors from `Multi.Do` and call errors from `handle.Get(results)`. Pass results from the batch that created the handle.

The wallet supplies the owner for both `SignPermit` methods. Remove the owner argument from calls to `SignPermit`. The on-chain submission methods still take an owner so relayers can submit another account's permit.

**Next** · [CLI](cli.md)

## Coordinated module release

Use the workspace for development. Check released modules from a separate Go
module with `GOWORK=off`. [Release procedure](../CONTRIBUTING.md#publish-a-release)
