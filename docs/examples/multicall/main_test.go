package main

import (
	"bytes"
	"math/big"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

func TestRunDecodesBatchInOwnerOrder(t *testing.T) {
	t.Setenv("EVM_RPC", "https://rpc.example")

	const spec = `[{"type":"function","name":"aggregate3","inputs":[],"outputs":[{"type":"tuple[]","components":[{"name":"success","type":"bool"},{"name":"returnData","type":"bytes"}]}]}]`

	parsed, err := abi.JSON(strings.NewReader(spec))
	if err != nil {
		t.Fatal(err)
	}

	type result struct {
		Success    bool
		ReturnData []byte
	}

	output, err := parsed.Methods["aggregate3"].Outputs.Pack([]result{
		{
			Success:    true,
			ReturnData: big.NewInt(12).FillBytes(make([]byte, 32)),
		},
		{
			Success:    true,
			ReturnData: big.NewInt(99).FillBytes(make([]byte, 32)),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_call").Return(hexutil.Encode(output))

	const (
		token = "0x0000000000000000000000000000000000000003"
		alice = "0x0000000000000000000000000000000000000001"
		bob   = "0x0000000000000000000000000000000000000002"
	)

	var out bytes.Buffer
	if err := run(t.Context(), &out, []string{token, alice, bob}, evmkit.WithTransport(fake)); err != nil {
		t.Fatal(err)
	}

	if got, want := out.String(), alice+" raw=12\n"+bob+" raw=99\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
