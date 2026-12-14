package evmtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestGasSnapshotRoundTrip(t *testing.T) {
	dir := t.TempDir()
	snapshot := GasSnapshot(t, dir)
	receipt := &evmkit.Receipt{
		Receipt: &types.Receipt{
			GasUsed: 21_000,
		},
	}

	t.Setenv("EVMKIT_UPDATE_GAS", "1")
	snapshot.Check("transfer", receipt)

	data, err := os.ReadFile(filepath.Join(dir, "transfer.json"))
	if err != nil || string(data) != "21000\n" {
		t.Fatalf("snapshot = %q, %v", data, err)
	}

	t.Setenv("EVMKIT_UPDATE_GAS", "")
	snapshot.Check("transfer", receipt)
	receipt.GasUsed--
	snapshot.Check("transfer", receipt)
}
