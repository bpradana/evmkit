package evmtest

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/chains"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

// Arbitrum runs a simulated chain with synthetic L1 posting gas included in
// estimates and enforced as a broadcast minimum.
func Arbitrum(t testing.TB, postingGas uint64, opts ...evmkit.Option) *Chain {
	t.Helper()

	if postingGas > math.MaxUint64-21_000 {
		t.Fatal("evmtest: posting gas exceeds the transaction gas range")
	}

	fee := new(big.Int).Mul(new(big.Int).SetUint64(postingGas), big.NewInt(1_000_000_000))

	return l2Chain(t, "arbitrum", common.HexToAddress("0x00000000000000000000000000000000000000C8"), fee, postingGas, opts)
}

// Optimism runs a simulated chain with a separate synthetic L1 fee quoted by
// the gas price oracle. The underlying EVM does not debit that fee.
func Optimism(t testing.TB, l1FeeWei *big.Int, opts ...evmkit.Option) *Chain {
	t.Helper()

	if l1FeeWei == nil || l1FeeWei.Sign() < 0 || l1FeeWei.BitLen() > 256 {
		t.Fatal("evmtest: L1 fee must fit uint256")
	}

	return l2Chain(t, "op", common.HexToAddress("0x420000000000000000000000000000000000000F"), l1FeeWei, 0, opts)
}

func l2Chain(t testing.TB, model string, oracle common.Address, l1Fee *big.Int, postingGas uint64, opts []evmkit.Option) *Chain {
	t.Helper()

	preset := chains.Custom(1337, "Simulated "+model, "ETH", "")
	preset.L1FeeModel = model

	result, err := json.Marshal(hexutil.Bytes(l1Fee.FillBytes(make([]byte, 32))))
	if err != nil {
		t.Fatal(err)
	}

	overlay := func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			switch req.Method {
			case "eth_call":
				var call struct {
					To common.Address
				}
				if len(req.Params) > 0 && decodeParam(req.Params[0], &call) == nil && call.To == oracle {
					return &evmkit.Response{
						Result: result,
					}, nil
				}
			case "eth_estimateGas":
				if postingGas > 0 {
					return addPostingGas(ctx, next, req, postingGas)
				}
			case "eth_sendRawTransaction":
				if postingGas > 0 && len(req.Params) > 0 {
					var (
						raw hexutil.Bytes
						tx  types.Transaction
					)
					if decodeParam(req.Params[0], &raw) == nil && tx.UnmarshalBinary(raw) == nil && tx.Gas() < 21_000+postingGas {
						return nil, fmt.Errorf("evmtest: intrinsic gas too low with posting gas %d", postingGas)
					}
				}
			}

			return next(ctx, req)
		}
	}

	// The in-process transport ignores the endpoint path.
	network := []evmkit.Option{evmkit.WithChain(preset), evmkit.WithRPC("http://evmtest.invalid"), evmkit.WithMiddleware(overlay)}

	return New(t, append(network, opts...)...)
}

func decodeParam(input, target any) error {
	data, err := json.Marshal(input)
	if err != nil {
		return err
	}

	return json.Unmarshal(data, target)
}

func addPostingGas(ctx context.Context, next evmkit.Handler, req *evmkit.Request, postingGas uint64) (*evmkit.Response, error) {
	response, err := next(ctx, req)
	if err != nil || response == nil || response.Err != nil {
		return response, err
	}

	var estimate hexutil.Uint64
	if err := json.Unmarshal(response.Result, &estimate); err != nil {
		return nil, err
	}

	if uint64(estimate) > math.MaxUint64-postingGas {
		return nil, evmkit.ErrGasOverflow
	}

	response.Result, err = json.Marshal(estimate + hexutil.Uint64(postingGas))

	return response, err
}
