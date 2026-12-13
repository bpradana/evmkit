package contract

import (
	"encoding/hex"
	"iter"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestEventDecodeIndexedAndDataFields(t *testing.T) {
	const source = `[{"type":"event","name":"Moved","inputs":[{"type":"address","name":"from","indexed":true},{"type":"uint256","name":"amount","indexed":false}]}]`

	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")

	client, err := evmkit.Dial(t.Context(), "http://mock.invalid", evmkit.WithTransport(fake))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	c := MustFromABI(client, common.Address{}, source)

	type moved struct {
		From   common.Address
		Amount *big.Int
	}

	stream, err := Events[moved](t.Context(), c, "Moved")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Events[uint64](t.Context(), c, "Moved"); err == nil {
		t.Fatal("accepted a scalar as event target")
	}

	if _, err := Events[moved](t.Context(), c, "Missing"); err == nil {
		t.Fatal("missing ABI event accepted")
	}

	address := common.HexToAddress("0x22")
	data, _ := hex.DecodeString("0000000000000000000000000000000000000000000000000000000000000007")
	log := evmkit.Log{
		Log: types.Log{
			BlockNumber: 9,
			Index:       1,
			Removed:     true,
			Topics:      []common.Hash{stream.event.ID, common.BytesToHash(address[:])},
			Data:        data,
		},
	}

	input := iter.Seq2[evmkit.Log, error](func(yield func(evmkit.Log, error) bool) {
		yield(log, nil)
	})
	for got, err := range stream.decode(input) {
		if err != nil || got.Value.From != address || got.Value.Amount.Int64() != 7 || !got.Removed() || got.Cursor().Block != 9 {
			t.Fatalf("decoded = %+v, %v", got, err)
		}
	}

	log.Topics[0] = common.Hash{}

	for _, err := range stream.decode(input) {
		if err == nil {
			t.Fatal("wrong selector accepted")
		}
	}
}
