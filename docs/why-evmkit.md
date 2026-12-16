# Why evmkit?

Use evmkit when an existing Go service needs to **send recoverable EVM
transactions or turn contract events into tables it can query**. The SDK
uses go-ethereum addresses, hashes, receipts, and ABI types. Your handlers
and repositories stay in Go, and you keep ownership of your database schema.

The difference shows up in failure cases. An RPC can accept a payment and
lose its response. An indexer can die after a handler writes a row. In both
cases, evmkit persists enough information to resume the original work. The
application supplies its business identity or typed handler, while the SDK
coordinates the transaction and recovery boundary.

| If your application needs to… | Start with… |
| --- | --- |
| Read balances, receipts, or contracts | `evmkit.Dial` with a single RPC URL or a verified provider configuration |
| Pay an invoice or submit a contract write safely | `Wallet.Send`, a stable `evmkit.Key(invoiceID)`, and a durable transaction store |
| Query contract history in the application's own database | `evmkit gen --indexer`, typed event handlers, and `indexer.Run` or `Sync` |
| Keep an existing go-ethereum integration | Reuse the address and ABI types and start by adopting evmkit for one workflow |

## See the benefit in one payment

Save the invoice or payment ID with the business record before submitting.
Use the same ID when retrying that payment. A durable PostgreSQL or MySQL
transaction store keeps the signed bytes and their nonce together before
broadcast. A retry can find the original attempt after an RPC timeout or
process restart. You still decide when the payment is final and what your
business does with that result. [Transaction recovery](recovery.md) ·
[SQL store setup](storage.md)

Local development can start with the default in-memory store and the
simulated chain in `evmtest`. The same payment code can then use a durable
store in production. The local test exercises the important outcome:
when a node accepts a transaction and loses its reply, retrying the
payment still refers to the same signed hash. [Runnable payment test](examples/payments/payment_test.go)

## Index events in the same Go application

The embedded indexer is available in this checkout. Generate typed
subscriptions from the contract ABI with the matching CLI. Register the
deployment and write the database code you would already use in your
application. A handler sees its decoded event and your native transaction,
such as `*sql.Tx`, `bun.Tx`, `*gorm.DB`, or `pgx.Tx`. Its database changes
commit with the checkpoint for that block. If a handler fails, a retry
starts from the last committed block.

```sh
evmkit gen --indexer --abi Registry.json --pkg registry --out ./registry
```

<!-- go:check (ctx context.Context, client *evmkit.Client, db *sql.DB, address common.Address, firstBlock uint64) error -->
```go
idx, err := indexer.New(client, db, indexer.Config{Name: "registry"})
if err != nil {
    return err
}

err = idx.Register(registry.Index(address, firstBlock, registry.OnHashRegistered(
    func(ctx context.Context, tx *sql.Tx, event contract.Event[registry.HashRegisteredEvent]) error {
        _, err := tx.ExecContext(ctx,
            "INSERT INTO registrations (hash, block_number) VALUES ($1, $2)",
            common.Hash(event.Value.Hash).Hex(), event.Raw.BlockNumber,
        )
        return err
    },
)))
if err != nil {
    return err
}

if err := idx.Migrate(ctx); err != nil {
    return err
}
return idx.Run(ctx)
```

PostgreSQL and MySQL both support database/sql, Bun, and GORM. pgx is
available for PostgreSQL. Historical and live processing share one
checkpoint, and the database coordinates a single active processor for a
projection. Finalized indexing is the default. Low-latency indexing can
use optimistic mode when the application supplies explicit inverse
handlers. A handler may run more than once. Put external effects in an
outbox if they need to follow a committed update. [Indexer guide](indexer.md)

## Choose the tool that fits your stack

| Tool | A good fit when… |
| --- | --- |
| go-ethereum `ethclient` | You want a low-level Ethereum client and already own the application-specific transaction or indexing machinery. |
| go-ethereum `abigen` | You mainly want generated contract methods around an existing submission, signing, or event pipeline. |
| Ponder | You prefer a TypeScript indexing project with typed handlers, managed indexing tables, and an API server. |
| evmkit | A Go service needs contract interactions, recoverable writes, and event projections in an existing SQL schema. |

Ponder and evmkit both offer typed indexing. The decision is often where you
want the application code and database transaction to live. A Go team
using sqlc, Bun, GORM, pgx, or database/sql can run evmkit in its service
and reuse its repositories. A team that wants a dedicated TypeScript indexer
and an API layer can use Ponder directly.

## Ethereum mainnet indexer benchmark

The comparison uses a fixed range of USDC `Transfer` events and verifies
every output row against an independent mainnet log query. Both indexers
use the same public RPC endpoint and local PostgreSQL server.

The fixed range was Ethereum mainnet blocks **24,000,000–24,000,031**.
Both indexers read through dRPC and wrote the same projection to
PostgreSQL 16.4. Each timed run used a fresh database. Three trials rotated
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
checkpoint commits. This is a useful path for Go services that want a fast
backfill and direct writes through their existing Go repositories.

The timings include process startup, schema setup, fetching, and commits.
They end at successful `SyncTo` exit for evmkit and historical readiness for
Ponder, with 100 ms polling resolution for the latter. This window does not
measure sustained indexing throughput, warm-cache replay, MySQL, reorg
handling, or provider failover. [Reproduce the benchmark](../indexer/orm/benchmarks/ponder/README.md)


## Try the smallest useful integration

Use the [balance example](getting-started.md) to connect an existing service,
then pick the workflow you need. The [payment test](examples/payments/payment_test.go)
runs without funding or a deployed node. For an application that already
has a repository and schema, start with the [indexer quickstart](indexer.md#quickstart)
and register one contract. You can add deployments and a durable projection
without replacing the rest of your backend.

## Sending the same ERC-20 payment three ways

The examples send the same raw token amount to the same recipient using go-ethereum address and transaction types. The examples take an initialized client and signer. Use a deadline that allows for confirmation, and verify the chain, token contract, and recipient before submitting.

| Step | ethclient | abigen | evmkit |
| --- | --- | --- | --- |
| Encode | Pack arguments using the ERC-20 ABI. | Call the generated `Transfer` method. | Use the ERC-20 writer or generated evmkit binding. |
| Prepare | Read the nonce, estimate gas, select fees, and sign. | Supply `bind.TransactOpts` and let the generated binding build and submit the transaction. | The wallet simulates the call, estimates fees and gas, and coordinates nonce allocation. |
| Recover | Persist signed bytes with the business operation ID before sending. | Persist signed bytes through an application-owned submission path or backend. | Supply `evmkit.Key(paymentID)` and configure a durable transaction store. |
| Confirm | Poll the receipt, check execution status, and apply the application’s confirmation policy. | Use `bind.WaitMined`, check execution status, and apply the application’s confirmation policy. | Use `Pending.Wait` with a confirmation depth or finalized settlement. |

## ethclient with transaction fields under application control

This example assembles the calldata and an EIP-1559 transaction. The caller supplies execution fee caps and owns nonce coordination. The returned signed transaction gives the caller a hash and bytes to reconcile if submission fails. For crash-safe recovery, persist that signed transaction and its payment ID before `SendTransaction`.

```go
package payments

import (
	"context"
	"crypto/ecdsa"
	"math/big"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

func sendWithEthclient(
	ctx context.Context, client *ethclient.Client, spec abi.ABI,
	key *ecdsa.PrivateKey, token, recipient common.Address,
	amount, feeCap, tipCap *big.Int,
) (*types.Transaction, error) {
	data, err := spec.Pack("transfer", recipient, amount)
	if err != nil {
		return nil, err
	}

	from := crypto.PubkeyToAddress(key.PublicKey)

	chainID, err := client.ChainID(ctx)
	if err != nil {
		return nil, err
	}

	nonce, err := client.PendingNonceAt(ctx, from)
	if err != nil {
		return nil, err
	}

	gas, err := client.EstimateGas(ctx, ethereum.CallMsg{
		From:      from,
		To:        &token,
		Data:      data,
		GasFeeCap: feeCap,
		GasTipCap: tipCap,
	})
	if err != nil {
		return nil, err
	}

	unsigned := types.NewTx(&types.DynamicFeeTx{
		ChainID:   chainID,
		Nonce:     nonce,
		To:        &token,
		Data:      data,
		Gas:       gas,
		GasFeeCap: feeCap,
		GasTipCap: tipCap,
	})

	signed, err := types.SignTx(unsigned, types.LatestSignerForChainID(chainID), key)
	if err != nil {
		return nil, err
	}

	return signed, client.SendTransaction(ctx, signed)
}
```

## abigen with a generated transfer method

Generate the binding from the ERC-20 ABI. The small interface below matches the generated method from the CLI’s `--geth` mode, so the example can accept the generated binding from your application.

```sh
evmkit gen --geth --abi ./erc20.json --pkg erc20 --type ERC20 --out ./bindings/erc20
```

Provide signing options configured for the intended chain. This function copies the options before applying its context and waiting for the first mined receipt.

```go
package payments

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type transferBinding interface {
	Transfer(*bind.TransactOpts, common.Address, *big.Int) (*types.Transaction, error)
}

func sendWithBinding(
	ctx context.Context, backend bind.DeployBackend, token transferBinding,
	opts *bind.TransactOpts, recipient common.Address, amount *big.Int,
) (*types.Receipt, error) {
	sendOpts := *opts
	sendOpts.Context = ctx

	tx, err := token.Transfer(&sendOpts, recipient, amount)
	if err != nil {
		return nil, err
	}

	receipt, err := bind.WaitMined(ctx, backend, tx)
	if err != nil {
		return nil, fmt.Errorf("wait for %s: %w", tx.Hash(), err)
	}

	if receipt.Status != types.ReceiptStatusSuccessful {
		return receipt, fmt.Errorf("transfer %s reverted", tx.Hash())
	}

	return receipt, nil
}
```

An existing binding can take an evmkit client as its RPC backend. To run a binding’s write through the wallet’s full preparation and idempotency pipeline, use the evmkit binding generator or pack the call and submit it through the wallet. [Migration guide](migration.md)

## evmkit with a journaled payment ID

Configure a durable store on the wallet’s client and save `paymentID` with the intended token, recipient, and amount in the application. Reuse that key for the same logical payment. This example waits for two confirmations. Choose the depth or finalized policy required by your application.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, tokenAddress, recipient common.Address, amount *big.Int, paymentID string) error -->
```go
token := tokens.NewERC20(wallet.Client(), tokenAddress).WithWallet(wallet)
payment, err := token.Transfer(ctx, recipient, amount, evmkit.Key(paymentID))
if err != nil {
	return err
}

receipt, err := payment.Wait(ctx, evmkit.Confirmations(2))
if err != nil {
	return err
}

fmt.Println(receipt.TxHash)
return nil
```

## What changes when the node loses its response?

The RPC can accept the signed transaction and disconnect before the sender receives a reply. The hash still identifies the original signed bytes, and a missing receipt only means inclusion is unconfirmed.

- With **ethclient**, reload the signed attempt by the application’s payment ID. Look up its receipt or broadcast the same bytes again. A second transaction built from a fresh nonce represents a second transfer.
- With **abigen**, a successful submission returns a transaction that can be watched by hash. To recover when submission errors before the generated method returns a transaction, capture the signed bytes in the application-owned submission path or backend before forwarding them.
- With **evmkit**, reload the saved payment using `Wallet.Pending(ctx, paymentID)` after an interruption. `Wait` tracks the journaled attempt and its known replacements. An uncertain outcome remains in reconciliation until the application can establish what happened.

The [runnable payment example](examples/payments/payment_test.go) reproduces a lost broadcast response and checks that the receiver is credited once. For tokens or business flows that require proof of a specific transfer, validate the receipt logs against the expected token, recipient, and amount as part of settlement.

**Next** · [Migrate an existing Go project](migration.md)
