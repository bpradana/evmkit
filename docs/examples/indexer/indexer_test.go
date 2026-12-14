package indexer

import (
	"context"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/tokens"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type memoryStore struct {
	records []Transfer
}

func (s *memoryStore) Load(context.Context) ([]Transfer, error) {
	return s.records, nil
}

func (s *memoryStore) Save(_ context.Context, records []Transfer) error {
	s.records = records

	return nil
}

func TestIndexerDropsReorganizedTransfers(t *testing.T) {
	chain := evmtest.New(t)
	chain.Mine(1)

	base, err := chain.Client().HeaderByNumber(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	live := tokens.TransferEvent{
		Value: big.NewInt(5),
		Raw: evmkit.Log{
			Log: types.Log{
				BlockNumber: 1,
				BlockHash:   base.Hash(),
				Index:       0,
			},
		},
	}

	records, changed := applyTransfer(nil, live)
	if !changed || len(records) != 1 {
		t.Fatalf("apply = %+v, %v", records, changed)
	}

	if _, changed := applyTransfer(records, live); changed {
		t.Fatal("duplicate transfer changed the projection")
	}

	removed := live
	removed.Raw.Removed = true

	if result, changed := applyTransfer(records, removed); !changed || len(result) != 0 {
		t.Fatalf("remove = %+v, %v", result, changed)
	}

	stale := live
	stale.Raw.BlockHash = common.HexToHash("0x123")

	staleRecords, _ := applyTransfer(nil, stale)
	store := &memoryStore{
		records: staleRecords,
	}

	rewound, err := rewind(t.Context(), chain.Client(), staleRecords, store)
	if err != nil || len(rewound) != 0 || len(store.records) != 0 {
		t.Fatalf("rewind = %+v, %v", rewound, err)
	}
}
