package evmkit

import (
	"bytes"
	"context"
	"encoding/hex"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit/chains"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestL1FeeModelsAndEncoding(t *testing.T) {
	for _, tc := range []struct {
		model     string
		oracle    common.Address
		signature string
		response  []byte
		want      int64
	}{
		{
			"op",
			common.HexToAddress("0x420000000000000000000000000000000000000F"),
			"getL1Fee(bytes)",
			uintWord(19),
			19,
		},
		{
			"scroll",
			common.HexToAddress("0x5300000000000000000000000000000000000002"),
			"getL1Fee(bytes)",
			uintWord(23),
			23,
		},
		{
			"arbitrum",
			common.HexToAddress("0xc8"),
			"gasEstimateL1Component(address,bool,bytes)",
			append(append(uintWord(3), uintWord(7)...), uintWord(1)...),
			21,
		},
	} {
		t.Run(tc.model, func(t *testing.T) {
			chain := chains.Custom(1337, "Test", "ETH", "http://mock.invalid")
			chain.L1FeeModel = tc.model
			c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
				args := r.Params[0].(map[string]any)
				if args["to"] != tc.oracle.Hex() && common.HexToAddress(args["to"].(string)) != tc.oracle {
					t.Errorf("oracle = %v", args["to"])
				}

				input, _ := hex.DecodeString(args["input"].(string)[2:])
				if len(input) < 4 || !bytes.Equal(input[:4], crypto.Keccak256([]byte(tc.signature))[:4]) {
					t.Errorf("calldata = %x", input)
				}

				return "0x" + hex.EncodeToString(tc.response), nil
			}, WithChain(chain))
			tx := types.NewTx(&types.LegacyTx{
				GasPrice: big.NewInt(1),
				Gas:      20000,
				Data:     []byte{1},
			})

			got, err := c.WithSigner(nil).l1Fee(t.Context(), tx)
			if err != nil || got.Int64() != tc.want {
				t.Fatalf("fee = %v, %v", got, err)
			}
		})
	}
}
