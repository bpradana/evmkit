# Runnable examples

Use Go 1.25 or newer. The read examples run directly from their published package paths and use `EVM_RPC` for read-only requests. The test examples use an in-process chain.

| Example | Files | Demonstrates |
| --- | --- | --- |
| Native balance | [balance](balance/main.go) | Validate an address, capture a block height, and print a native currency balance |
| ERC-20 balance | [erc20](erc20/main.go) | Read the raw balance, token precision, and symbol |
| Resolve an ENS name | [ens](ens/main.go) | Read an address through Ethereum mainnet ENS |
| Batch token balances | [multicall](multicall/main.go) | Send typed ABI reads through Multicall3 and decode results in order |
| ERC-20 transfer history | [events](events/main.go) | Filter by contract and scan an inclusive block range |
| Resumable transfer indexer | [indexer](indexer/indexer.go) | Backfill, verify checkpoints, and undo provisional transfers on a reorg |
| Preview a payment | [dryrun](dryrun/preview_test.go) | Sign and simulate on a test chain with no broadcast |
| Deploy a contract | [deployment](deployment/README.md) | Deploy bytecode, read the receipt address, and call the contract |
| Recover a payment | [payments](payments/README.md) | Retry after an accepted transaction loses its RPC reply and verify a single credit |

## Read Ethereum mainnet

Run these versioned package commands from any directory.

```sh
export EVM_RPC=https://ethereum-rpc.publicnode.com

go run github.com/bpradana/evmkit/docs/examples/balance@latest \
  0x000000000000000000000000000000000000dEaD

go run github.com/bpradana/evmkit/docs/examples/erc20@latest \
  0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48 \
  0x000000000000000000000000000000000000dEaD

EVM_RPC=https://eth.drpc.org go run github.com/bpradana/evmkit/docs/examples/events@latest \
  0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48 \
  22000000 22000000

go run github.com/bpradana/evmkit/docs/examples/multicall@latest \
  0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48 \
  0x000000000000000000000000000000000000dEaD \
  0x0000000000000000000000000000000000000001

go run github.com/bpradana/evmkit/docs/examples/ens@latest vitalik.eth
```

The token address is Ethereum mainnet USDC. The history command prints the block height, log index, transaction hash, participants, and raw amount. The history command uses a separate endpoint that serves the older example block. Choose a recent block or a provider with historical log support if an endpoint rejects the request. [Event guide](../events.md)

## Prepare a module for test examples

Run the test examples from a Go module that depends on evmkit. If you want to keep the tests separate from your application, create a scratch module first.

```sh
mkdir evmkit-example-tests
cd evmkit-example-tests
go mod init example.com/evmkit-example-tests
go get github.com/bpradana/evmkit@latest
```

The commands below use the version selected in that module. The `-mod=mod` flag lets Go add dependencies needed by the examples to the module’s `go.mod` and `go.sum`.

## Run the payment recovery test

```sh
go test -mod=mod github.com/bpradana/evmkit/docs/examples/payments -run '^TestRecoverPayment$' -v
```

The test sends two simulated ETH with a stable payment ID, injects a lost reply after acceptance, and checks that a retry reuses the original transaction hash. The test uses an in-memory journal. For recovery after process restarts, configure a [durable journal](../journals.md).

## Preview and deploy on the local test chain

```sh
go test -mod=mod github.com/bpradana/evmkit/docs/examples/dryrun -run '^TestPreviewLeavesStateUnchanged$' -v
go test -mod=mod github.com/bpradana/evmkit/docs/examples/deployment -run '^TestDeployThenReadAnswer$' -v
```

The dry run verifies both balances and nonce usage. The deployment runs initialization bytecode locally, mines a block, and calls the new contract at the address returned by its receipt.

## Run all example tests

```sh
go test -mod=mod github.com/bpradana/evmkit/docs/examples/...
```
