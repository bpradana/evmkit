package evmkit

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/bpradana/evmkit/chains"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

func TestMulticallPreservesIndividualFailures(t *testing.T) {
	spec, err := abi.JSON(strings.NewReader(aggregateABI))
	if err != nil {
		t.Fatal(err)
	}

	reply, err := spec.Methods["aggregate3"].Outputs.Pack([]struct {
		Success    bool
		ReturnData []byte
	}{{
		true,
		[]byte{1, 2},
	}, {
		false,
		[]byte{9},
	}})
	if err != nil {
		t.Fatal(err)
	}

	chain := chains.Custom(1337, "Test", "ETH", "http://mock.invalid")
	chain.Multicall3 = "0x000000000000000000000000000000000000abcd"
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		args := r.Params[0].(map[string]any)
		if !strings.HasPrefix(args["input"].(string), "0x"+hex.EncodeToString(spec.Methods["aggregate3"].ID)) {
			t.Errorf("wrong selector: %v", args)
		}

		return "0x" + hex.EncodeToString(reply), nil
	}, WithChain(chain))
	addr := common.HexToAddress("0x1")

	got, err := c.Multi(t.Context()).Add(addr, []byte{1}).Add(addr, []byte{2}).Do()
	if err != nil || len(got) != 2 || got[0].Err != nil || !errors.Is(got[1].Err, ErrReverted) {
		t.Fatalf("multicall = %+v, %v", got, err)
	}
}

func TestMulticallFallbackKeepsInputOrder(t *testing.T) {
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		return r.Params[0].(map[string]any)["input"], nil
	})

	m := c.Multi(t.Context())
	if empty, err := m.Do(); err != nil || len(empty) != 0 {
		t.Fatalf("empty = %v, %v", empty, err)
	}

	m.Add(common.Address{}, []byte{1}).Add(common.Address{}, []byte{2})

	got, err := m.Do()
	if err != nil || len(got) != 2 || got[0].Data[0] != 1 || got[1].Data[0] != 2 {
		t.Fatalf("fallback = %+v, %v", got, err)
	}
}

func TestMultiValueRejectsOtherBatchAndKeepsEncodingFailure(t *testing.T) {
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		return r.Params[0].(map[string]any)["input"], nil
	})

	address := common.HexToAddress("0x1")
	first := c.Multi(t.Context())
	second := c.Multi(t.Context())
	decode := func(data []byte) (byte, error) {
		return data[0], nil
	}

	value := AddMulti(first, address, []byte{3}, decode)
	AddMulti(second, address, []byte{4}, decode)

	other, err := second.Do()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := value.Get(other); !errors.Is(err, ErrMissingBatchResult) {
		t.Fatalf("Get from a different batch = %v", err)
	}

	results, err := first.Do()
	if err != nil {
		t.Fatal(err)
	}

	if got, err := value.Get(results); err != nil || got != 3 {
		t.Fatalf("Get = %v, %v", got, err)
	}

	want := errors.New("could not encode argument")
	if _, err := RejectedMultiValue[byte](want).Get(nil); !errors.Is(err, want) {
		t.Fatalf("encoding failure = %v", err)
	}
}
