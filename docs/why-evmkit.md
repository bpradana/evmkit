# Why evmkit?

Use evmkit when a Go service needs to read EVM state, recover signed writes,
or project contract events into its own SQL tables. It uses go-ethereum
addresses, hashes, receipts, and ABI types, so you can adopt one workflow
at a time in an existing Go application.

## Read a balance or token

Set an Ethereum mainnet RPC URL and run these published examples with
Go 1.26 or newer. Both commands use a read-only client with an expected
chain ID. They print a native balance and a USDC balance, respectively.

```sh
export EVM_RPC=https://ethereum-rpc.publicnode.com

go run github.com/bpradana/evmkit/docs/examples/balance@latest \
  0x000000000000000000000000000000000000dEaD

go run github.com/bpradana/evmkit/docs/examples/erc20@latest \
  0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48 \
  0x000000000000000000000000000000000000dEaD
```

For several reads at the same block, capture the block number and pass
`evmkit.AtBlock(height)` where the methods accept a block reference.
[Getting started](getting-started.md) · [Batch and ENS examples](examples/README.md)

## Read several balances together

When a dashboard loads balances for several owners, individual
`ethclient.CallContract` calls give you control over dispatch. To get one
Multicall3 result with that approach, assemble the subcalls, pack the
aggregate call, and decode each returned value. Evmkit provides the batch and
typed result handles.

<!-- go:check (ctx context.Context, client *evmkit.Client, token *tokens.ERC20Reader, firstOwner, secondOwner common.Address) error -->
```go
batch := client.Multi(ctx)
first := token.AddBalanceOf(batch, firstOwner)
second := token.AddBalanceOf(batch, secondOwner)
results, err := batch.Do()
if err != nil {
    return err
}
a, err := first.Get(results)
if err != nil {
    return err
}
b, err := second.Get(results)
if err != nil {
    return err
}
fmt.Println(a, b)
return nil
```

Use a client on a chain with a Multicall3 preset. The handles return
`*big.Int` values in raw token units and surface individual call errors.
[Run the multicall example](examples/README.md#read-ethereum-mainnet)

## Add a fallback RPC without changing callers

An integration using one `ethclient` connection can switch providers in its
application code. Configure two endpoints on the evmkit client and eligible
reads use its built-in failover policy. The same wallet, token, and contract
callers keep using the shared client.

<!-- go:check (ctx context.Context, primary, fallback string) (*evmkit.Client, error) -->
```go
return evmkit.New(ctx,
    evmkit.WithChain(chains.Ethereum()),
    evmkit.WithRPC(primary, fallback),
    evmkit.WithReadOnly(),
    evmkit.WithTimeout(5*time.Second),
)
```

Both endpoints must serve the intended network. Close the client at
shutdown and give requests an overall deadline that covers multiple
attempts. [RPC routing and deadlines](configuration.md#timeouts-retries-and-lifecycle)

## Recover or preview a payment

From a [scratch Go module with evmkit installed](examples/README.md#prepare-a-module-for-test-examples),
run the recovery and preview tests. Both run on an in-process chain and
require no RPC endpoint or private key.

```sh
go test -mod=mod github.com/bpradana/evmkit/docs/examples/payments -run '^TestRecoverPayment$' -v
go test -mod=mod github.com/bpradana/evmkit/docs/examples/dryrun -run '^TestPreviewLeavesStateUnchanged$' -v
```

The recovery test loses the RPC reply after the node accepts a transaction.
Retrying with the original payment key produces the same signed hash and
credits the recipient once. The preview test checks that a simulated send
leaves balances and nonce usage unchanged. In production, save the operation
ID alongside the business record and configure a durable store so retries
can recover after a process restart. [Recovery](recovery.md) · [SQL store setup](storage.md)

## Generate bindings offline

Install the CLI with `go install github.com/bpradana/evmkit/cmd/evmkit@latest`.
From a checkout, use the included project with its checked-in ERC-20 ABI.

```sh
cd docs/examples/project-external
evmkit config validate
evmkit gen erc20
evmkit gen --check
```

The configuration validates and the generator writes Go bindings without
contacting a node or running a Solidity compiler. The final command checks
that the generated files match the ABI. [Project toolkit](project.md)

## Index events in the same Go application

Run the checkpoint example from a [Go module with evmkit installed](examples/README.md#prepare-a-module-for-test-examples).
It uses a simulated chain and verifies that the consumer removes
provisional transfers when their block is reorganized.

```sh
go test -mod=mod github.com/bpradana/evmkit/docs/examples/indexer -run '^TestIndexerDropsReorganizedTransfers$' -v
```

For a durable projection, generate typed subscriptions with `evmkit gen --indexer`.
The embedded indexer hands your handler a database transaction and commits its
writes with the block checkpoint. Use PostgreSQL or MySQL and provide the
application schema. The default policy uses the provider’s finalized head.
With a raw log consumer, your application owns the ordering, cursor
persistence, and restart logic. Ponder lets you write the projection in
TypeScript in an indexing project. The embedded Go indexer fits
when handlers need the same database transaction and repositories as an
existing Go service.
[Index a contract into SQL](indexer.md#quickstart)

## Choose the tool that fits your stack

| Tool | A good fit when you need |
| --- | --- |
| go-ethereum `ethclient` | Low-level RPC and control over transaction preparation and submission. |
| go-ethereum `abigen` | Generated contract methods that fit an existing signer and submission pipeline. |
| Ponder | A dedicated TypeScript indexer with typed handlers and an API layer. |
| evmkit | Managed writes and typed projections inside a Go service that owns its SQL schema. |

The [ERC-20 payment comparison](compare-transaction-submission.md) works
through the same transfer in ethclient, abigen, and evmkit. It shows where
each integration allocates nonces, stores signed transactions, and checks
settlement after a lost RPC reply. [Migration guide](migration.md)

## Ethereum mainnet indexer benchmark

The benchmark indexed USDC `Transfer` events on Ethereum mainnet across
blocks **24,000,000–24,000,031**. Both indexers read through dRPC and wrote
the same projection to PostgreSQL 16.4. Each timed run used a fresh database. Three trials rotated
engine order, and every trial produced the same 1,566 rows as the reference
query, including block number, log identity, sender, recipient, and amount.

| Indexer | Median cold backfill | Median JSON-RPC calls | Median canonical recheck time |
| --- | ---: | ---: | ---: |
| evmkit v0.6.1, finalized range verification, Go 1.26.12 | 2.67 s | 42 | 0.28 s |
| evmkit v0.6.0, per-block verification with timing added | 6.40 s | 72 | 3.89 s |
| Ponder 0.18.10, Node.js 24.22.3 | 5.27 s | 44 | — |

On this workload, evmkit cut cold-backfill time by 58% from its v0.6.0
baseline and took 49% less time than Ponder. The backfill verified all parent
links and rechecked the canonical tail of each finalized range. Two tail
checks covered the same 32 blocks with the same per-block application and
checkpoint commits.

The timings include process startup, schema setup, fetching, and commits.
They end at successful `SyncTo` exit for evmkit and historical readiness for
Ponder, with 100 ms polling resolution for the latter. This window does not
measure sustained indexing throughput, warm-cache replay, MySQL, reorg
handling, or provider failover. [Reproduce the benchmark](../indexer/orm/benchmarks/ponder/README.md)
