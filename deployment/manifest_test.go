package deployment_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bpradana/evmkit/deployment"
	"github.com/ethereum/go-ethereum/common"
)

func TestManifestUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deployments", "local.json")
	initial := deployment.Manifest{
		Version:   1,
		Network:   "local",
		ChainID:   1337,
		Contracts: map[string]deployment.Record{},
	}
	a := deployment.Record{
		Address:  common.Address{1},
		Contract: "erc20",
	}
	b := deployment.Record{
		Address:  common.Address{2},
		Contract: "erc20",
	}

	update := func(record deployment.Record, replace bool) error {
		return deployment.Update(path, initial, func(m *deployment.Manifest) error {
			return m.Put("token", record, replace)
		})
	}
	if err := update(a, false); err != nil {
		t.Fatal(err)
	}

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := update(b, false); !errors.Is(err, deployment.ErrConflict) {
		t.Fatalf("unauthorized update: %v", err)
	}

	if err := os.WriteFile(path+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := update(b, true); !errors.Is(err, deployment.ErrConflict) {
		t.Fatalf("concurrent update: %v", err)
	}

	if err := os.Remove(path + ".lock"); err != nil {
		t.Fatal(err)
	}

	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("conflict changed file: %v", err)
	}

	if err := update(b, true); err != nil {
		t.Fatal(err)
	}

	if err := update(b, true); err != nil {
		t.Fatal(err)
	}

	m, err := deployment.Load(path)
	if err != nil {
		t.Fatal(err)
	}

	r, err := m.Resolve("token")
	if err != nil || r.Address != b.Address || len(r.History) != 1 || r.History[0].Address != a.Address {
		t.Fatalf("unexpected history %+v, %v", r, err)
	}

	if _, err := r.StartBlock(nil); !errors.Is(err, deployment.ErrUnknownStart) {
		t.Fatalf("unknown start: %v", err)
	}
}

func TestRejectInvalidManifests(t *testing.T) {
	for _, raw := range []string{
		`{"version":1,"network":"local","chainId":1,"contracts":{"token":{},"token":{}}}`,
		`{"version":2,"network":"local","chainId":1,"contracts":{}}`,
		`{"version":1,"network":"local","chainId":1,"contracts":{"token":{"contract":"erc20","address":"0x123"}}}`,
	} {
		path := filepath.Join(t.TempDir(), "local.json")
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, err := deployment.Load(path); err == nil {
			t.Fatalf("accepted invalid manifest %s", raw)
		}
	}
}
