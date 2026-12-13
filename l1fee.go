package evmkit

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

func (w *Wallet) l1Fee(ctx context.Context, tx *types.Transaction) (*big.Int, error) {
	model := w.c.chain.L1FeeModel
	if model == "" {
		return new(big.Int), nil
	}

	var (
		oracle common.Address
		data   []byte
	)

	switch model {
	case "op", "scroll":
		oracle = common.HexToAddress("0x420000000000000000000000000000000000000F")
		if model == "scroll" {
			oracle = common.HexToAddress("0x5300000000000000000000000000000000000002")
		}

		raw, err := tx.MarshalBinary()
		if err != nil {
			return nil, err
		}

		data = encodeOracleCall("getL1Fee(bytes)", [][]byte{uintWord(32)}, raw)
	case "arbitrum":
		oracle = common.HexToAddress("0x00000000000000000000000000000000000000C8")

		var (
			target   common.Address
			creation uint64
		)
		if tx.To() == nil {
			creation = 1
		} else {
			target = *tx.To()
		}

		data = encodeOracleCall("gasEstimateL1Component(address,bool,bytes)", [][]byte{common.LeftPadBytes(target[:], 32), uintWord(creation), uintWord(96)}, tx.Data())
	default:
		return nil, fmt.Errorf("evmkit: unknown L1 fee model %q", model)
	}

	result, err := w.c.Call(ctx, Call{
		From: w.Address(),
		To:   &oracle,
		Data: data,
	})
	if err != nil {
		return nil, fmt.Errorf("evmkit: estimate %s L1 fee: %w", model, err)
	}

	if model == "arbitrum" && len(result) == 96 {
		return new(big.Int).Mul(new(big.Int).SetBytes(result[:32]), new(big.Int).SetBytes(result[32:64])), nil
	}

	if len(result) == 32 {
		return new(big.Int).SetBytes(result), nil
	}

	return nil, fmt.Errorf("evmkit: invalid %s L1 fee oracle response", model)
}

func uintWord(n uint64) []byte {
	return new(big.Int).SetUint64(n).FillBytes(make([]byte, 32))
}
func encodeOracleCall(signature string, head [][]byte, tail []byte) []byte {
	data := append([]byte(nil), crypto.Keccak256([]byte(signature))[:4]...)
	for _, field := range head {
		data = append(data, field...)
	}

	data = append(data, uintWord(uint64(len(tail)))...)
	data = append(data, tail...)

	return append(data, make([]byte, (32-len(tail)%32)%32)...)
}
