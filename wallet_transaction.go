package evmkit

import (
	"context"
	"errors"
	"math"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/holiman/uint256"
)

func validateTx(tx Tx, deploy bool) error {
	if !deploy && tx.To == (common.Address{}) {
		return ErrMissingRecipient
	}

	if tx.Value != nil && (tx.Value.Sign() < 0 || tx.Value.BitLen() > 256) {
		return ErrInvalidValue
	}

	return nil
}

func txCall(from common.Address, tx Tx, deploy bool) Call {
	call := Call{
		From:              from,
		Value:             tx.Value,
		Data:              tx.Data,
		Gas:               tx.Gas,
		GasPrice:          tx.GasPrice,
		GasFeeCap:         tx.MaxFee,
		GasTipCap:         tx.MaxPriorityFee,
		AccessList:        tx.AccessList,
		AuthorizationList: tx.AuthorizationList,
		BlobGasFeeCap:     tx.MaxFeePerBlobGas,
	}
	if tx.BlobSidecar != nil {
		call.BlobHashes = tx.BlobSidecar.BlobHashes()
	}

	if !deploy {
		call.To = &tx.To
	}

	return call
}

func payloadID(tx Tx, deploy bool, delegate *common.Address) (common.Hash, error) {
	value := tx.Value
	if value == nil {
		value = new(big.Int)
	}

	var to []byte
	if !deploy {
		to = tx.To[:]
	}

	fields := []any{to, value, tx.Data, tx.AccessList}
	if delegate != nil {
		fields = append(fields, "self-sponsored delegation", *delegate)
	}

	if tx.AuthorizationList != nil {
		fields = append(fields, uint8(types.SetCodeTxType), tx.AuthorizationList)
	}

	if tx.BlobSidecar != nil {
		fields = append(fields, uint8(types.BlobTxType), tx.BlobSidecar.BlobHashes())
	}

	raw, err := rlp.EncodeToBytes(fields)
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

	switch {
	case tx.AuthorizationList != nil:
		return types.NewTx(&types.SetCodeTx{
			ChainID:    uint256.MustFromBig(chain),
			Nonce:      nonce,
			To:         *to,
			Value:      uint256.MustFromBig(value),
			Data:       tx.Data,
			Gas:        gas,
			GasFeeCap:  uint256.MustFromBig(fees.MaxFee),
			GasTipCap:  uint256.MustFromBig(fees.MaxPriorityFee),
			AccessList: tx.AccessList,
			AuthList:   tx.AuthorizationList,
		})
	case tx.BlobSidecar != nil:
		return types.NewTx(&types.BlobTx{
			ChainID:    uint256.MustFromBig(chain),
			Nonce:      nonce,
			To:         *to,
			Value:      uint256.MustFromBig(value),
			Data:       tx.Data,
			Gas:        gas,
			GasFeeCap:  uint256.MustFromBig(fees.MaxFee),
			GasTipCap:  uint256.MustFromBig(fees.MaxPriorityFee),
			AccessList: tx.AccessList,
			BlobFeeCap: uint256.MustFromBig(tx.MaxFeePerBlobGas),
			BlobHashes: tx.BlobSidecar.BlobHashes(),
			Sidecar:    tx.BlobSidecar,
		})
	}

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

func (tx Tx) isTyped() bool {
	return tx.AuthorizationList != nil || tx.BlobSidecar != nil
}

func (w *Wallet) typedFields(ctx context.Context, tx Tx, opts txOptions) (Tx, error) {
	if tx.AuthorizationList != nil {
		if len(tx.AuthorizationList) == 0 {
			return Tx{}, ErrMissingAuthorizations
		}

		if tx.BlobSidecar != nil {
			return Tx{}, ErrInvalidTypedTx
		}
	}

	if tx.isTyped() {
		if opts.legacy || tx.GasPrice != nil || tx.To == (common.Address{}) || tx.Value != nil && (tx.Value.Sign() < 0 || tx.Value.BitLen() > 256) {
			return Tx{}, ErrInvalidTypedTx
		}
	}

	if tx.BlobSidecar == nil {
		if tx.MaxFeePerBlobGas != nil {
			return Tx{}, ErrInvalidBlobSidecar
		}

		return tx, nil
	}

	if err := validateBlobSidecar(tx.BlobSidecar); err != nil {
		return Tx{}, err
	}

	if tx.MaxFeePerBlobGas == nil {
		var fee hexutil.Big
		if err := w.c.RPC().CallContext(ctx, &fee, "eth_blobBaseFee"); err != nil {
			return Tx{}, err
		}

		tx.MaxFeePerBlobGas = new(big.Int).Lsh((*big.Int)(&fee), 1)
	}

	if tx.MaxFeePerBlobGas.Sign() < 0 || tx.MaxFeePerBlobGas.BitLen() > 256 {
		return Tx{}, ErrInvalidTypedTx
	}

	return tx, w.c.checkFeeCap(tx.MaxFeePerBlobGas)
}

func (w *Wallet) gasLimit(ctx context.Context, tx Tx, call Call, o txOptions) (uint64, error) {
	if tx.Gas != 0 {
		return tx.Gas, nil
	}

	if o.noEstimate {
		return 0, ErrMissingGasLimit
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
		return 0, ErrGasOverflow
	}

	return estimate + margin, nil
}

// Recovery self-transfers can execute code or incur additional rollup gas.
func (w *Wallet) recoveryGasLimit(ctx context.Context, tx Tx) (uint64, error) {
	gas, err := w.c.EstimateGas(ctx, txCall(tx.To, tx, false))
	if err != nil {
		return 0, err
	}

	return max(21_000, gas), nil
}

// Simulate executes the transaction in pending state and estimates gas.
func (w *Wallet) Simulate(ctx context.Context, tx Tx) (*SimResult, error) {
	if err := validateTx(tx, false); err != nil {
		return nil, err
	}

	tx, err := w.typedFields(ctx, tx, txOptions{})
	if err != nil {
		return nil, err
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
	if err := validateTx(tx, false); err != nil {
		return nil, err
	}

	tx, err := w.typedFields(ctx, tx, txOptions{})
	if err != nil {
		return nil, err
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

	if tx.isTyped() && fees.GasPrice != nil {
		return nil, ErrInvalidTypedTx
	}

	return w.cost(ctx, w.transaction(tx, call.To, gas, fees, 0))
}

func (w *Wallet) cost(ctx context.Context, tx *types.Transaction) (*Cost, error) {
	execution := new(big.Int).Mul(new(big.Int).SetUint64(tx.Gas()), tx.GasFeeCap())

	blob := new(big.Int)
	if tx.Type() == types.BlobTxType {
		blob.Mul(new(big.Int).SetUint64(tx.BlobGas()), tx.BlobGasFeeCap())
	}

	l1, err := w.l1Fee(ctx, tx)
	if err != nil {
		return nil, err
	}

	if w.c.chain.L1FeeModel == "arbitrum" && execution.Cmp(l1) >= 0 {
		execution.Sub(execution, l1) // ArbOS includes the L1 component in eth_estimateGas.
	}

	total := new(big.Int).Add(execution, l1)

	return &Cost{
		Gas:       tx.Gas(),
		Execution: execution,
		Blob:      blob,
		L1:        l1,
		Total:     total.Add(total, blob),
	}, nil
}
