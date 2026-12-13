package evmkit

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/bpradana/evmkit/chains"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestENSMainnetResolutionAndCache(t *testing.T) {
	resolver := common.HexToAddress("0x10")
	answer := common.HexToAddress("0x20")
	base := crypto.Keccak256Hash(make([]byte, 32), crypto.Keccak256([]byte("eth")))
	node := crypto.Keccak256Hash(base[:], crypto.Keccak256([]byte("alice")))

	var calls atomic.Int32

	mainnet, err := New(t.Context(), WithChain(chains.Ethereum()), WithRPC("http://mock.invalid"), usingScript(func(_ context.Context, _ string, r wireRequest) (any, error) {
		if r.Method == "eth_chainId" {
			return "0x1", nil
		}

		query := r.Params[0].(map[string]any)

		n := calls.Add(1)
		if n > 2 {
			t.Errorf("unexpected extra ENS RPC %d", n)
		}

		var wantSig string

		response := resolver

		if n == 1 {
			wantSig = "resolver(bytes32)"
		} else {
			wantSig = "addr(bytes32)"
			response = answer
		}

		want := fmt.Sprintf("0x%x%x", crypto.Keccak256([]byte(wantSig))[:4], node[:])
		if query["input"] != want {
			t.Errorf("query = %v, want %s", query, want)
		}

		return "0x" + hex.EncodeToString(common.LeftPadBytes(response[:], 32)), nil
	}))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = mainnet.Close()
	})

	c := clientFor(t, func(context.Context, string, wireRequest) (any, error) {
		return nil, errors.New("bad L2 route")
	}, WithENSResolver(mainnet))
	for _, name := range []string{"Alice.eth.", "alice.eth"} {
		got, err := c.ENS(t.Context(), name)
		if err != nil || got != answer {
			t.Fatalf("ENS(%q) = %s, %v", name, got, err)
		}
	}

	if got := calls.Load(); got != 2 {
		t.Fatalf("ENS calls = %d", got)
	}
}

func TestENSInvalidNameAndMissingResolver(t *testing.T) {
	c := clientFor(t, func(context.Context, string, wireRequest) (any, error) {
		return nil, errors.New("unexpected RPC")
	})
	for _, name := range []string{"", "é.eth", "alice.eth"} {
		if _, err := c.ENS(t.Context(), name); !errors.Is(err, ErrInvalidAddress) {
			t.Errorf("%q = %v", name, err)
		}
	}
}
