package main

import (
	"bytes"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

func TestRunResolvesName(t *testing.T) {
	t.Setenv("EVM_RPC", "https://rpc.example")

	const address = "0x000000000000000000000000000000000000dEaD"

	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x1")
	rpc.On("eth_call").Return(hexutil.Encode(common.LeftPadBytes(common.HexToAddress("0x1234").Bytes(), 32)))
	rpc.On("eth_call").Return(hexutil.Encode(common.LeftPadBytes(common.HexToAddress(address).Bytes(), 32)))

	var out bytes.Buffer
	if err := run(t.Context(), &out, []string{"example.eth"}, evmkit.WithTransport(rpc)); err != nil {
		t.Fatal(err)
	}

	if got, want := out.String(), "example.eth "+address+"\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
