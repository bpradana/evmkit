# Runnable examples

Run these commands from the repository root with Go 1.26 or newer. The read examples use `EVM_RPC` and make read-only requests. The payment test uses an in-process chain.

| Example | Files | Demonstrates |
| --- | --- | --- |
| Native balance | [balance](balance/main.go) | Validate an address, capture a block height, and print a native currency balance |
| ERC-20 balance | [erc20](erc20/main.go) | Read the raw balance, token precision, and symbol |
| Resolve an ENS name | [ens](ens/main.go) | Read an address through Ethereum mainnet ENS |
| Batch token balances | [multicall](multicall/main.go) | Send typed ABI reads through Multicall3 and decode results in order |
| ERC-20 transfer history | [events](events/main.go) | Filter by contract and scan an inclusive block range |
| Preview a payment | [dryrun](dryrun/preview_test.go) | Sign and simulate on a test chain with no broadcast |
| Deploy a contract | [deployment](deployment/README.md) | Deploy bytecode, read the receipt address, and call the contract |
| Recover a payment | [payments](payments/README.md) | Retry after an accepted transaction loses its RPC reply and verify a single credit |

## Read Ethereum mainnet

```sh
export EVM_RPC=https://ethereum-rpc.publicnode.com

go run ./docs/examples/balance \
  0x000000000000000000000000000000000000dEaD

go run ./docs/examples/erc20 \
  0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48 \
  0x000000000000000000000000000000000000dEaD

EVM_RPC=https://eth.drpc.org go run ./docs/examples/events \
  0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48 \
  22000000 22000000

go run ./docs/examples/multicall \
  0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48 \
  0x000000000000000000000000000000000000dEaD \
  0x0000000000000000000000000000000000000001

go run ./docs/examples/ens vitalik.eth
```

The token address is Ethereum mainnet USDC. The history command prints the block height, log index, transaction hash, participants, and raw amount. The history command uses a separate endpoint that serves the older example block. Choose a recent block or a provider with historical log support if an endpoint rejects the request. [Event guide](../events.md)

## Run the payment recovery test

```sh
go test ./docs/examples/payments -run '^TestRecoverPayment$' -v
```

The test sends two simulated ETH with a stable payment ID, injects a lost reply after acceptance, and checks that a retry reuses the original transaction hash. The test uses an in-memory journal. For recovery after process restarts, configure a [durable journal](../journals.md).

## Preview and deploy on the local test chain

```sh
go test ./docs/examples/dryrun -run '^TestPreviewLeavesStateUnchanged$' -v
go test ./docs/examples/deployment -run '^TestDeployThenReadAnswer$' -v
```

The dry run verifies both balances and nonce usage. The deployment runs initialization bytecode locally, mines a block, and calls the new contract at the address returned by its receipt.

## Run all example tests

```sh
go test ./docs/examples/...
```
