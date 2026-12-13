package evmkit

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestWalletGasMarginAndTransactionTypes(t *testing.T) {
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		if r.Method != "eth_estimateGas" {
			t.Errorf("unexpected RPC %q", r.Method)
		}

		return "0x5209", nil
	})
	w := c.WithSigner(nil)
	address := common.HexToAddress("0x123")
	tx := Tx{
		To: address,
	}

	limit, err := w.gasLimit(t.Context(), tx, txCall(common.Address{}, tx, false), txOptions{})
	if err != nil || limit != 25202 {
		t.Fatalf("gas limit = %d, %v", limit, err)
	}

	if _, err = w.gasLimit(t.Context(), tx, Call{}, txOptions{
		noEstimate: true,
	}); err == nil {
		t.Fatal("NoEstimate accepted without a gas limit")
	}

	tests := []struct {
		tx   Tx
		fee  Fees
		want uint8
	}{
		{
			tx,
			Fees{
				GasPrice: big.NewInt(1),
			},
			types.LegacyTxType,
		},
		{
			Tx{
				To: address,
				AccessList: types.AccessList{
					{
						Address: address,
					},
				},
			},
			Fees{
				GasPrice: big.NewInt(1),
			},
			types.AccessListTxType,
		},
		{
			tx,
			Fees{
				MaxFee:         big.NewInt(2),
				MaxPriorityFee: big.NewInt(1),
			},
			types.DynamicFeeTxType,
		},
	}
	for _, tc := range tests {
		built := w.transaction(tc.tx, &address, limit, tc.fee, 7)
		if built.Type() != tc.want || built.Nonce() != 7 || built.Value().Sign() != 0 || built.Gas() != limit {
			t.Errorf("built = %v", built)
		}
	}
}

func TestWalletSimulationMissingTargetAndRevert(t *testing.T) {
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		if r.Method == "eth_call" {
			return &wireError{
				Code:    3,
				Message: "execution reverted",
			}, nil
		}

		return nil, errors.New("unexpected RPC")
	})

	w := c.WithSigner(nil)
	if _, err := w.Simulate(t.Context(), Tx{}); !errors.Is(err, ErrMissingRecipient) {
		t.Fatalf("missing recipient = %v", err)
	}

	var revert *RevertError
	if _, err := w.Simulate(t.Context(), Tx{
		To: common.HexToAddress("0x123"),
	}); !errors.As(err, &revert) || !revert.Simulated {
		t.Fatalf("simulation error = %v", err)
	}
}
