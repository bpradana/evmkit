# evmkit

[![Go Reference](https://pkg.go.dev/badge/github.com/bpradana/evmkit.svg)](https://pkg.go.dev/github.com/bpradana/evmkit)
[![CI](https://github.com/bpradana/evmkit/actions/workflows/ci.yml/badge.svg)](https://github.com/bpradana/evmkit/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**An EVM client and wallet for Go.** Read chain state, call contracts, and follow events using go-ethereum types. For writes, evmkit simulates the call, estimates gas and fees, allocates a nonce, and journals the signed transaction before broadcast.

[Quick start](#quick-start) · [Runnable examples](docs/examples/README.md) · [Documentation](docs/README.md) · [API reference](https://pkg.go.dev/github.com/bpradana/evmkit)

## Quick start

Requires Go 1.26 or newer. Run these commands from your Go project. If you are starting in an empty project directory, initialize it with `go mod init example.com/myapp` first.

```sh
go get github.com/bpradana/evmkit@latest
export EVM_RPC=https://ethereum-rpc.publicnode.com
```

Save this program as `main.go`, then run `go run .` to read a native balance on Ethereum mainnet. The chain preset checks the endpoint’s chain ID, and read-only mode restricts RPC calls to reads.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/chains"
	"github.com/bpradana/evmkit/units"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := evmkit.Dial(ctx, os.Getenv("EVM_RPC"),
		evmkit.WithChain(chains.Ethereum()),
		evmkit.WithReadOnly(),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		_ = client.Close()
	}()

	address := evmkit.MustAddress("0x000000000000000000000000000000000000dEaD")

	balance, err := client.Balance(ctx, address)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("%s ETH\n", units.FormatEther(balance))
}
```

## Configure a project

Use `evmkit.yaml` to generate bindings offline, resolve contract addresses by
network and alias, and explain transactions from calldata and receipt evidence.
The CLI and project files are optional. [Project toolkit quickstart](docs/project.md)

## Send a payment locally

Save this test in your Go module and run `go test`. The simulated chain supplies funded test accounts and mines blocks on demand.

```go
package payments

import (
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
)

func TestSendPayment(t *testing.T) {
	chain := evmtest.New(t)
	alice := chain.Client().WithSigner(chain.Account("alice"))
	bob := chain.Account("bob").Address()

	payment, err := alice.Send(t.Context(), evmkit.Tx{
		To:    bob,
		Value: units.Ether("1"),
	})
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	if _, err := payment.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	evmtest.AssertBalance(t, chain, bob, units.Ether("10001"))
}
```

The [payments example](docs/examples/payments/payment_test.go) also tests recovery after a provider accepts the payment but loses the response. [Compare the same write in ethclient, abigen, and evmkit](docs/why-evmkit.md).

## Embed a contract event indexer

Generate typed subscriptions with `evmkit gen --indexer`, register your
deployments, and call `Run` or `Sync`. Handlers receive your native database
transaction, so application writes and block checkpoints commit together.
The indexer supports PostgreSQL and MySQL, with optional Bun, GORM and pgx
adapters. [Indexer quickstart and examples](docs/indexer.md#quickstart) ·
[Mainnet comparison with Ponder](docs/why-evmkit.md#ethereum-mainnet-indexer-benchmark)

## Use a durable store

For a production sender, run the SQL adapter migration and pass the resulting
PostgreSQL or MySQL store to `evmkit.WithStore`. The application can keep the same
wallet code as in the local example. Persist a stable business key and pass it
as `evmkit.Key(id)` so a restart or lost RPC response can recover the same
transaction. [Storage setup](docs/storage.md) · [Transaction recovery](docs/recovery.md)

## Examples

- [Recover a payment after a lost RPC response](docs/examples/payments/payment_test.go)
- [Deploy a contract and read its receipt](docs/examples/deployment/deployment_test.go)
- [Browse all runnable examples](docs/examples/README.md)

## Install the CLI

```sh
go install github.com/bpradana/evmkit/cmd/evmkit@latest
```

With your Go binary directory on `PATH`, run the generator from your contract project. The input and output paths are relative to that directory.

```sh
evmkit gen --abi ./out/Vault.sol/Vault.json --pkg vault --out ./bindings/vault
```

The generated package binds a contract address with `vault.New(client, address)`. Reads take a context. Writes also take the wallet and optional transaction settings such as an idempotency key. [Typed contracts and errors](docs/contracts.md) · [CLI generation](docs/cli.md)

## Try a payment without an RPC or private key

From a Go module with evmkit added, run the published payment recovery test. It drops the RPC response after the node accepts the transaction, retries with the same payment ID, and checks that the recipient was credited once. Use a [scratch Go module](docs/examples/README.md#prepare-a-module-for-test-examples) if you want to keep example test dependencies out of your application.

```sh
go test -mod=mod github.com/bpradana/evmkit/docs/examples/payments -run '^TestRecoverPayment$' -v
```

For a real payment, use a funded testnet signer first. Persist the payment ID and configure a durable store before relying on retries across restarts. [Send and recover transactions](docs/transactions.md) · [Storage setup](docs/storage.md)

## Build with evmkit

| I want to… | Start here |
| --- | --- |
| Read balances, blocks, receipts, or ENS names | [Getting started](docs/getting-started.md) |
| Route RPC calls across multiple providers | [Configuration and routing](docs/configuration.md) |
| Read and transfer tokens, wrap native currency, or use tokenized vaults | [Contracts and tokens](docs/contracts.md) |
| Decode a custom contract or generate bindings | [Contracts and tokens](docs/contracts.md) · [CLI](docs/cli.md) |
| Backfill logs and resume an event consumer | [Event streams and checkpoints](docs/events.md) |
| Handle uncertain broadcasts and cancellation | [Transactions and recovery](docs/transactions.md) |
| Configure a signer or durable production workflow | [Signers](docs/signers.md) · [Operations](docs/operations.md) |
| Test without Docker or an external RPC | [Testing with evmtest](docs/testing.md) |
| Reuse existing ethclient or abigen code | [Migration guide](docs/migration.md) |

## Project status

evmkit is a pre-1.0 project. Download CLI binaries and verification files from [GitHub releases](https://github.com/bpradana/evmkit/releases). The [implementation status](docs/status.md) tracks current limitations and remaining milestones.

Contributions are welcome. [Contribution guide](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [MIT license](LICENSE)
