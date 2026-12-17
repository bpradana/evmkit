package contract

import (
	"encoding/hex"
	"iter"
	"math/big"
	"strings"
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

func TestTypedTopicsAndUnnamedEventInputs(t *testing.T) {
	address := common.HexToAddress("0x0102")

	topics, err := IndexedTopics([]common.Address{address})
	if err != nil || len(topics) != 1 || topics[0] != common.BytesToHash(address[:]) {
		t.Fatalf("address topics = %v, %v", topics, err)
	}

	if wildcard, err := IndexedTopics([]common.Hash(nil)); err != nil || len(wildcard) != 0 {
		t.Fatalf("wildcard = %v, %v", wildcard, err)
	}

	if _, err := IndexedTopics([]*big.Int{nil}); err == nil {
		t.Fatal("nil integer topic accepted")
	}

	if _, err := IndexedTopics([][33]byte{{}}); err == nil {
		t.Fatal("oversized topic accepted")
	}

	spec, err := ParseABI(strings.NewReader(`[{"type":"event","name":"Anon","anonymous":true,"inputs":[{"name":"","type":"address","indexed":true},{"name":"","type":"uint64","indexed":false}]}]`))
	if err != nil {
		t.Fatal(err)
	}

	event := spec.Events["Anon"]

	data, err := event.Inputs.NonIndexed().Pack(uint64(25))
	if err != nil {
		t.Fatal(err)
	}

	log := evmkit.Log{
		Log: types.Log{
			Topics: topics,
			Data:   data,
		},
	}

	values, err := EventValues(event, log.Log)
	if err != nil || len(values) != 2 || values[0] != address || values[1] != uint64(25) {
		t.Fatalf("event values = %v, %v", values, err)
	}

	log.Topics = nil
	if _, err := EventValues(event, log.Log); err == nil {
		t.Fatal("accepted missing indexed field")
	}

	log.Data = data[:3]
	if _, err := EventValues(event, log.Log); err == nil {
		t.Fatal("accepted incomplete data")
	}
}
