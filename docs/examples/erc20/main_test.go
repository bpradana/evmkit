package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

func TestRunFormatsTokenDecimals(t *testing.T) {
	t.Setenv("EVM_RPC", "https://rpc.example")

	stringType, err := abi.NewType("string", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	symbol, err := (abi.Arguments{
		{
			Type: stringType,
		},
	}).Pack("TEST")
	if err != nil {
		t.Fatal(err)
	}

	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_call").Return("0x" + strings.Repeat("0", 58) + "17d784")
	fake.On("eth_call").Return("0x" + strings.Repeat("0", 63) + "6")
	fake.On("eth_call").Return(hexutil.Encode(symbol))

	const (
		token = "0x0000000000000000000000000000000000000001"
		owner = "0x000000000000000000000000000000000000dEaD"
	)

	var out bytes.Buffer
	if err := run(t.Context(), &out, []string{token, owner}, evmkit.WithTransport(fake)); err != nil {
		t.Fatal(err)
	}

	if got := out.String(); !strings.Contains(got, "has 1.5625 TEST") {
		t.Fatalf("unexpected output: %q", got)
	}
}
