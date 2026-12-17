# evmkit

[![Go Reference](https://pkg.go.dev/badge/github.com/bpradana/evmkit.svg)](https://pkg.go.dev/github.com/bpradana/evmkit)
[![CI](https://github.com/bpradana/evmkit/actions/workflows/ci.yml/badge.svg)](https://github.com/bpradana/evmkit/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

EVMKit is a Go SDK and CLI for EVM applications. Use go-ethereum types to read chain state, call contracts, and decode events. For managed writes, the wallet simulates and estimates by default, allocates a nonce, and saves the signed transaction before broadcast. The embedded indexer commits event projections and checkpoints in the same database transaction.

[Documentation](docs/README.md) · [Why evmkit?](docs/why-evmkit.md) · [Go API reference](https://pkg.go.dev/github.com/bpradana/evmkit) · [CLI reference](docs/cli-reference.md) · [Releases](https://github.com/bpradana/evmkit/releases)

## Quick start

For a database-backed worker, follow the [15-minute payments service tutorial](docs/payments-15-minutes.md).

Use Go 1.26 or newer. Run the following commands from your Go module. In an empty project, run `go mod init example.com/myapp` first.

```sh
go get github.com/bpradana/evmkit@latest
export EVM_RPC=https://ethereum-rpc.publicnode.com
```

Save the program as `main.go` and run `go run .`. It reads an Ethereum mainnet balance. The client checks the endpoint’s chain ID and uses read-only mode.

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

## Send a payment locally

Save this as `payment_test.go` in a separate directory inside your Go module and run `go test -mod=mod` there. The simulated chain supplies funded accounts and mines on demand.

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

The [payment recovery example](docs/examples/payments/README.md) injects a lost RPC reply after the node accepts a send and verifies that retrying credits the recipient once. In production, persist the same application operation ID across retries, pass it as `evmkit.Key(id)`, and use a [durable transaction store](docs/storage.md).

## Install the CLI

```sh
go install github.com/bpradana/evmkit/cmd/evmkit@latest
evmkit help
```

With your Go binary directory on `PATH`, run the generator from your contract project.

```sh
evmkit gen --abi ./out/Vault.sol/Vault.json --pkg vault --out ./bindings/vault
```

The CLI also diagnoses RPC endpoints, verifies deployment records, and explains transactions. Release archives include both `evmkit` and `evmkit-vet`. [CLI guide](docs/cli.md) · [Release downloads](https://github.com/bpradana/evmkit/releases)

## Build with evmkit

| Task | Guide |
| --- | --- |
| Read balances, blocks, receipts, or ENS names | [Getting started](docs/getting-started.md) |
| Configure provider routing and deadlines | [Client configuration](docs/configuration.md) |
| Generate bindings or work with tokens | [Contracts and tokens](docs/contracts.md) |
| Resolve contract aliases or explain a transaction | [Project toolkit](docs/project.md) |
| Backfill logs or maintain a SQL projection | [Event streams](docs/events.md) · [Embedded indexer](docs/indexer.md#quickstart) |
| Send, settle, and recover payments | [Transactions](docs/transactions.md) · [Recovery](docs/recovery.md) |
| Prepare a production deployment | [Production checklist](docs/production.md) · [Operations](docs/operations.md) |
| Run examples or upgrade an existing integration | [Runnable examples](docs/examples/README.md) · [Migration](docs/migration.md) |

[Browse the optional modules](docs/README.md#optional-modules).

## Project status

See the [latest release](https://github.com/bpradana/evmkit/releases/latest) and the [support and verification record](docs/status.md) for the tested deployment scope and v1 compatibility policy.

[Contribution guide](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [MIT license](LICENSE)
