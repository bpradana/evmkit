package evmkit_test

import (
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
)

func TestOverridesAndSimulateV1InReadOnlyMode(t *testing.T) {
	addr := common.HexToAddress("0x1234")
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x539")
	rpc.On("eth_call").Return("0xab")
	rpc.On("eth_simulateV1").Return([]any{map[string]any{
		"number": "0xd",
		"calls": []any{map[string]any{
			"returnData": "0xcafe",
			"gasUsed":    "0x5208",
			"status":     "0x1",
		}},
	}})
	rpc.On("eth_simulateV1").Return([]any{map[string]any{
		"number": "0xd",
		"calls": []any{map[string]any{
			"returnData": "0x12345678",
			"gasUsed":    "0x5208",
			"status":     "0x0",
			"error":      map[string]any{"code": 3, "message": "execution reverted"},
		}},
	}})

	c, err := evmkit.Dial(t.Context(), "https://rpc.example", evmkit.WithTransport(rpc), evmkit.WithReadOnly())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	overrides := evmkit.CallOverrides{
		State: evmkit.StateOverrides{
			addr: {
				Balance: big.NewInt(42),
			},
		},
		Block: &ethereum.BlockOverrides{
			Time: 10,
		},
	}
	msg := evmkit.Call{
		To: &addr,
	}

	data, err := c.CallWithOverrides(t.Context(), msg, overrides, evmkit.AtBlock(12))
	if err != nil || string(data) != "\xab" {
		t.Fatalf("overridden call = %x, %v", data, err)
	}

	w := c.WithSigner(nil)
	tx := evmkit.Tx{
		To: addr,
	}

	got, err := w.SimulateWithOverrides(t.Context(), tx, overrides, evmkit.AtBlock(12))
	if err != nil || got.GasUsed != 21000 || string(got.Data) != "\xca\xfe" {
		t.Fatalf("simulation = %+v, %v", got, err)
	}

	_, err = w.SimulateWithOverrides(t.Context(), tx, overrides)

	var revert *evmkit.RevertError
	if !errors.As(err, &revert) || !revert.Simulated || revert.Selector != [4]byte{0x12, 0x34, 0x56, 0x78} {
		t.Fatalf("simulation revert = %v", err)
	}

	for _, req := range rpc.Requests() {
		switch req.Method {
		case "eth_call":
			if len(req.Params) != 4 || string(req.Params[1]) != `"0xc"` || !strings.Contains(string(req.Params[2]), `"balance":"0x2a"`) || !strings.Contains(string(req.Params[3]), `"time":"0xa"`) {
				t.Errorf("call override params = %s", req.Params)
			}
		case "eth_simulateV1":
			if len(req.Params) != 2 || !strings.Contains(string(req.Params[0]), `"blockStateCalls"`) || !strings.Contains(string(req.Params[0]), `"stateOverrides"`) {
				t.Errorf("simulation params = %s", req.Params)
			}
		}
	}
}
