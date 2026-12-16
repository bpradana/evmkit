package indexer

import (
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestOrderLogsDeduplicatesAndRejectsConflicts(t *testing.T) {
	a := types.Log{
		Index:   3,
		TxIndex: 1,
	}
	b := types.Log{
		Index: 1,
	}

	logs, err := orderLogs([]types.Log{a, b, a})
	if err != nil || len(logs) != 2 || logs[0].Index != 1 || logs[1].Index != 3 {
		t.Fatalf("order = %v, %v", logs, err)
	}

	a.Data = []byte{1}
	other := a

	other.TxHash = common.HexToHash("0x01")
	if _, err := orderLogs([]types.Log{a, other}); !errors.Is(err, ErrCanonical) {
		t.Fatalf("conflict = %v", err)
	}
}

func FuzzDuplicateLogOrder(f *testing.F) {
	f.Add(uint8(3), uint8(4), []byte{1, 2})
	f.Fuzz(func(t *testing.T, index, transaction uint8, value []byte) {
		log := types.Log{
			Index:   uint(index),
			TxIndex: uint(transaction),
			Data:    value,
		}

		deduped, err := orderLogs([]types.Log{log, log})
		if err != nil || len(deduped) != 1 {
			t.Fatalf("duplicate result: %v, %v", deduped, err)
		}
	})
}
