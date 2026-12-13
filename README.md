# evmkit

[![Go Reference](https://pkg.go.dev/badge/github.com/bpradana/evmkit.svg)](https://pkg.go.dev/github.com/bpradana/evmkit)
[![CI](https://github.com/bpradana/evmkit/actions/workflows/ci.yml/badge.svg)](https://github.com/bpradana/evmkit/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**An EVM client and wallet for Go.** Read chain state, call contracts, and follow events using go-ethereum types. For writes, evmkit simulates the call, estimates gas and fees, allocates a nonce, and journals the signed transaction before broadcast.

[Quick start](#quick-start) · [Runnable examples](docs/examples/README.md) · [Documentation](docs/README.md) · [API reference](https://pkg.go.dev/github.com/bpradana/evmkit)

## Quick start

Requires Go 1.26 or newer. From an existing Go module, install evmkit and set an Ethereum RPC endpoint.

```sh
go get github.com/bpradana/evmkit
export EVM_RPC=https://ethereum-rpc.publicnode.com
```

This program reads a native balance on Ethereum mainnet. The chain preset checks the endpoint’s chain ID, and read-only mode restricts RPC calls to reads.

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

### Try a payment without an RPC or private key

From a checkout, run the simulated payment. It drops the RPC response after the node accepts the transaction, retries with the same payment ID, and checks that the recipient was credited once.

```sh
go test ./docs/examples/payments -run '^TestRecoverPayment$' -v
```

For a real payment, use a funded testnet signer first. Persist the payment ID and configure a durable journal before relying on retries across restarts. [Send and recover transactions](docs/transactions.md) · [Journal setup](docs/journals.md)

## Build with evmkit

| I want to… | Start here |
| --- | --- |
| Read balances, blocks, receipts, or ENS names | [Getting started](docs/getting-started.md) |
| Route RPC calls across multiple providers | [Configuration and routing](docs/configuration.md) |
| Read ERC-20 balances or send token transfers | [Contracts and tokens](docs/contracts.md) |
| Decode a custom contract or generate bindings | [Contracts and tokens](docs/contracts.md) · [CLI](docs/cli.md) |
| Backfill logs and resume an event consumer | [Event streams and checkpoints](docs/events.md) |
| Handle uncertain broadcasts and cancellation | [Transactions and recovery](docs/transactions.md) |
| Configure a signer or durable production workflow | [Signers](docs/signers.md) · [Operations](docs/operations.md) |
| Test without Docker or an external RPC | [Testing with evmtest](docs/testing.md) |
| Reuse existing ethclient or abigen code | [Migration guide](docs/migration.md) |

## Project status

evmkit is in pre-release development. The [implementation status](docs/status.md) lists current limitations and the remaining release gates.

Contributions are welcome. Run `go test ./...` and `golangci-lint run` before submitting changes. [Contribution guide](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [MIT license](LICENSE)
