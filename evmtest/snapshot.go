package evmtest

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
)

// GasSnapshots compares transaction gas usage with checked-in baselines.
type GasSnapshots struct {
	t         testing.TB
	directory string
}

// GasSnapshot uses testdata/gas by default. Set EVMKIT_UPDATE_GAS=1 to
// regenerate baselines intentionally.
func GasSnapshot(t testing.TB, directory ...string) *GasSnapshots {
	t.Helper()

	path := filepath.Join("testdata", "gas")
	if len(directory) > 0 {
		path = directory[0]
	}

	return &GasSnapshots{
		t:         t,
		directory: path,
	}
}

// Check fails if gas usage exceeds its baseline. Keep the case name unique
// within its package and use the same chain rules for baseline and comparison.
func (s *GasSnapshots) Check(name string, receipt *evmkit.Receipt) {
	s.t.Helper()

	if name == "" || filepath.Base(name) != name || name == "." || name == ".." || strings.ContainsAny(name, "\\/") {
		s.t.Fatalf("invalid gas snapshot name %q", name)
	}

	if receipt == nil || receipt.Receipt == nil || receipt.DryRun || receipt.NoOp {
		s.t.Fatal("gas snapshot requires a mined transaction receipt")
	}

	path := filepath.Join(s.directory, name+".json")
	used := receipt.GasUsed

	if os.Getenv("EVMKIT_UPDATE_GAS") == "1" {
		if err := writeGasSnapshot(path, used); err != nil {
			s.t.Fatal(err)
		}

		return
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s.t.Fatalf("missing gas snapshot %s; set EVMKIT_UPDATE_GAS=1 to create it", path)
	}

	if err != nil {
		s.t.Fatal(err)
	}

	var baseline uint64
	if err := json.Unmarshal(data, &baseline); err != nil || baseline == 0 {
		s.t.Fatalf("invalid gas snapshot %s: %s", path, data)
	}

	if used > baseline {
		s.t.Fatalf("gas snapshot %s: used %d, baseline %d (+%d)", name, used, baseline, used-baseline)
	}
}

func writeGasSnapshot(path string, gas uint64) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	file, err := os.CreateTemp(dir, ".gas-*.json")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.Remove(file.Name())
	}()

	if err := errors.Join(json.NewEncoder(file).Encode(gas), file.Close()); err != nil {
		return err
	}

	return os.Rename(file.Name(), path)
}
