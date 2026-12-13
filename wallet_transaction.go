package evmkit

import (
	"context"
	"errors"
	"math"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rlp"
)

func txCall(from common.Address, tx Tx, deploy bool) Call {
	call := Call{
		From:       from,
		Value:      tx.Value,
		Data:       tx.Data,
		Gas:        tx.Gas,
		GasPrice:   tx.GasPrice,
		GasFeeCap:  tx.MaxFee,
		GasTipCap:  tx.MaxPriorityFee,
		AccessList: tx.AccessList,
	}
	if !deploy {
		call.To = &tx.To
	}

	return call
}

func payloadID(tx Tx, deploy bool) (common.Hash, error) {
	value := tx.Value
	if value == nil {
		value = new(big.Int)
	}

	var to []byte
	if !deploy {
		to = tx.To[:]
	}

	raw, err := rlp.EncodeToBytes([]any{to, value, tx.Data, tx.AccessList})
	if err != nil {
		return common.Hash{}, err
	}

	return crypto.Keccak256Hash(raw), nil
}

func (w *Wallet) transaction(tx Tx, to *common.Address, gas uint64, fees Fees, nonce uint64) *types.Transaction {
	value := tx.Value
	if value == nil {
		value = new(big.Int)
	}

	chain := new(big.Int).SetUint64(w.c.ChainID())
	if fees.GasPrice == nil {
		return types.NewTx(&types.DynamicFeeTx{
			ChainID:    chain,
			Nonce:      nonce,
			To:         to,
			Value:      value,
			Data:       tx.Data,
			Gas:        gas,
			GasFeeCap:  fees.MaxFee,
			GasTipCap:  fees.MaxPriorityFee,
			AccessList: tx.AccessList,
		})
	}

	if tx.AccessList != nil {
		return types.NewTx(&types.AccessListTx{
			ChainID:    chain,
			Nonce:      nonce,
			To:         to,
			Value:      value,
			Data:       tx.Data,
			Gas:        gas,
			GasPrice:   fees.GasPrice,
			AccessList: tx.AccessList,
		})
	}

	return types.NewTx(&types.LegacyTx{
		Nonce:    nonce,
		To:       to,
		Value:    value,
		Data:     tx.Data,
		Gas:      gas,
		GasPrice: fees.GasPrice,
	})
}

func (w *Wallet) gasLimit(ctx context.Context, tx Tx, call Call, o txOptions) (uint64, error) {
	if tx.Gas != 0 {
		return tx.Gas, nil
	}

	if o.noEstimate {
		return 0, errors.New("evmkit: set Tx.Gas when using NoEstimate")
	}

	estimate, err := w.c.EstimateGas(ctx, call)
	if err != nil {
		return 0, err
	}

	margin := estimate / 5
	if estimate%5 != 0 {
		margin++
	}

	if margin > math.MaxUint64-estimate {
		return 0, errors.New("evmkit: gas estimate overflow")
	}

	return estimate + margin, nil
}

// Simulate executes the transaction in pending state and estimates gas.
func (w *Wallet) Simulate(ctx context.Context, tx Tx) (*SimResult, error) {
	if tx.To == (common.Address{}) {
		return nil, ErrMissingRecipient
	}

	call := txCall(w.Address(), tx, false)

	data, err := w.simulate(ctx, call)
	if err != nil {
		return nil, err
	}

	gas, err := w.c.EstimateGas(ctx, call)
	if err != nil {
		return nil, err
	}

	return &SimResult{
		data,
		gas,
	}, nil
}

func (w *Wallet) simulate(ctx context.Context, call Call) ([]byte, error) {
	data, err := w.c.Call(ctx, call, PendingBlock)
	if isPendingUnsupported(err) && !errors.Is(err, ErrReverted) {
		data, err = w.c.Call(ctx, call)
	}

	var rev *RevertError
	if errors.As(err, &rev) {
		rev.Simulated = true
	}

	return data, err
}

// EstimateCost estimates the transaction's maximum network fee, in wei.
func (w *Wallet) EstimateCost(ctx context.Context, tx Tx) (*Cost, error) {
	if tx.To == (common.Address{}) {
		return nil, ErrMissingRecipient
	}

	call := txCall(w.Address(), tx, false)

	gas, err := w.gasLimit(ctx, tx, call, txOptions{})
	if err != nil {
		return nil, err
	}

	fees, err := w.c.fees(ctx, tx, txOptions{})
	if err != nil {
		return nil, err
	}

	return w.cost(ctx, w.transaction(tx, call.To, gas, fees, 0))
}

func (w *Wallet) cost(ctx context.Context, tx *types.Transaction) (*Cost, error) {
	execution := new(big.Int).Mul(new(big.Int).SetUint64(tx.Gas()), tx.GasFeeCap())

	l1, err := w.l1Fee(ctx, tx)
	if err != nil {
		return nil, err
	}

	if w.c.chain.L1FeeModel == "arbitrum" && execution.Cmp(l1) >= 0 {
		execution.Sub(execution, l1) // ArbOS includes the L1 component in eth_estimateGas.
	}

	return &Cost{
		tx.Gas(),
		execution,
		l1,
		new(big.Int).Add(execution, l1),
	}, nil
}
