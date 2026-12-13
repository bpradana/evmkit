package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
)

func TestRun(t *testing.T) {
	t.Setenv("EVM_RPC", "https://rpc.example")

	const address = "0x000000000000000000000000000000000000dEaD"

	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_blockNumber").Return("0x10")
	fake.On("eth_getBalance").Return("0xde0b6b3a7640000")

	var out bytes.Buffer
	if err := run(t.Context(), &out, []string{address}, evmkit.WithTransport(fake)); err != nil {
		t.Fatal(err)
	}

	if got := out.String(); !strings.Contains(got, "Chain 1, block 16") || !strings.Contains(got, "has 1 ETH") {
		t.Fatalf("unexpected output: %q", got)
	}

	for _, req := range fake.Requests() {
		if req.Method == "eth_getBalance" && string(req.Params[1]) != `"0x10"` {
			t.Fatalf("balance block selector = %s", req.Params[1])
		}
	}

	if err := run(t.Context(), &out, []string{"bad-address"}, evmkit.WithTransport(fake)); err == nil {
		t.Fatal("expected invalid-address error")
	}
}
