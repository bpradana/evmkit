package main

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestRunRejectsBackwardsBlockRange(t *testing.T) {
	t.Setenv("EVM_RPC", "https://rpc.example")

	const token = "0x0000000000000000000000000000000000000001"

	var out bytes.Buffer

	fake := new(evmtest.FakeRPC)

	err := run(t.Context(), &out, []string{token, "20", "19"}, evmkit.WithTransport(fake))
	if err == nil || !strings.Contains(err.Error(), "end block") {
		t.Fatalf("expected end-block error, got %v", err)
	}

	if len(fake.Requests()) != 0 {
		t.Fatal("invalid block range reached the RPC")
	}
}

func TestRunPrintsDecodedTransfer(t *testing.T) {
	t.Setenv("EVM_RPC", "https://rpc.example")

	const (
		token     = "0x0000000000000000000000000000000000000001"
		sender    = "0x0000000000000000000000000000000000000002"
		recipient = "0x0000000000000000000000000000000000000003"
	)

	header := &types.Header{
		Number:     big.NewInt(20),
		Difficulty: new(big.Int),
		UncleHash:  types.EmptyUncleHash,
		TxHash:     types.EmptyTxsHash,
	}

	headerJSON, err := json.Marshal(header)
	if err != nil {
		t.Fatal(err)
	}

	block := make(map[string]json.RawMessage)
	if err := json.Unmarshal(headerJSON, &block); err != nil {
		t.Fatal(err)
	}

	block["transactions"] = json.RawMessage("[]")
	block["uncles"] = json.RawMessage("[]")

	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_getBlockByNumber").Return(block)
	fake.On("eth_getLogs").Return([]types.Log{
		{
			Address: common.HexToAddress(token),
			Topics: []common.Hash{
				crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)")),
				common.BytesToHash(common.HexToAddress(sender).Bytes()),
				common.BytesToHash(common.HexToAddress(recipient).Bytes()),
			},
			Data:        big.NewInt(123).FillBytes(make([]byte, 32)),
			BlockNumber: 20,
			BlockHash:   header.Hash(),
			Index:       7,
		},
	})

	var out bytes.Buffer
	if err := run(t.Context(), &out, []string{token, "19", "20"}, evmkit.WithTransport(fake)); err != nil {
		t.Fatal(err)
	}

	got := out.String()
	if !strings.Contains(got, "block=20 log=7") || !strings.Contains(got, "from="+sender+" to="+recipient+" raw=123") {
		t.Fatalf("unexpected transfer: %q", got)
	}
}
