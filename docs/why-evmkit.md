# Sending the same ERC-20 payment three ways

The examples send the same raw token amount to the same recipient using go-ethereum address and transaction types. The examples take an initialized client and signer. Use a deadline that allows for confirmation, and verify the chain, token contract, and recipient before submitting.

| Step | ethclient | abigen | evmkit |
| --- | --- | --- | --- |
| Encode | Pack arguments using the ERC-20 ABI. | Call the generated `Transfer` method. | Use the ERC-20 writer or generated evmkit binding. |
| Prepare | Read the nonce, estimate gas, select fees, and sign. | Supply `bind.TransactOpts` and let the generated binding build and submit the transaction. | The wallet simulates the call, estimates fees and gas, and coordinates nonce allocation. |
| Recover | Persist signed bytes with the business operation ID before sending. | Persist signed bytes through an application-owned submission path or backend. | Supply `evmkit.Key(paymentID)` and configure a durable journal. |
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

Configure a durable journal on the wallet’s client and save `paymentID` with the intended token, recipient, and amount in the application. Reuse that key for the same logical payment. This example waits for two confirmations. Choose the depth or finalized policy required by your application.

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
