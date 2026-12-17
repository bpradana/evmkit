package deployment_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/deployment"
	"github.com/bpradana/evmkit/evmtest"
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

func TestVerifyRealDirectCreation(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()
	w := client.WithSigner(chain.Account("alice"))
	ctx := t.Context()

	p, err := contract.Deploy(ctx, w, "[]", "6001600c60003960016000f300", nil)
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := p.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}

	r := deployment.Record{
		Contract:         "fixture",
		Address:          receipt.ContractAddress,
		DeploymentTxHash: &receipt.TxHash,
	}

	o, err := deployment.Verify(ctx, client, r, nil, deployment.VerifyOptions{})
	if err != nil || o.Receipt != "verified" || o.Code != "present" || o.RuntimeCodeHash == nil {
		t.Fatalf("verification = %+v, %v", o, err)
	}

	r.DeploymentBlock, r.DeploymentBlockHash, r.RuntimeCodeHash = o.DeploymentBlock, o.DeploymentBlockHash, o.RuntimeCodeHash

	genesis, err := deployment.Genesis(ctx, client)
	if err != nil {
		t.Fatal(err)
	}

	m := deployment.Manifest{
		Version:     1,
		Network:     "local",
		ChainID:     client.ChainID(),
		GenesisHash: &genesis,
		Contracts:   map[string]deployment.Record{"fixture": r},
	}

	_, start, err := m.IndexerSource(ctx, client, "fixture", nil, deployment.VerifyOptions{})
	if err != nil || start != receipt.BlockNumber.Uint64() {
		t.Fatalf("start = %d, %v", start, err)
	}

	wrong := common.Hash{1}
	r.RuntimeCodeHash = &wrong

	o, err = deployment.Verify(ctx, client, r, nil, deployment.VerifyOptions{})
	if err != nil || !o.Mismatch() || o.Code != "mismatch" {
		t.Fatalf("drift = %+v, %v", o, err)
	}

	m.GenesisHash = &wrong
	if err := m.VerifyNetwork(ctx, client); !errors.Is(err, evmkit.ErrWrongChain) {
		t.Fatalf("wrong genesis: %v", err)
	}
}

func TestReadFoundryCreation(t *testing.T) {
	a := common.Address{1}.Hex()
	h := common.Hash{2}.Hex()
	raw := `{"transactions":[{"transactionType":"CREATE2","contractName":"Test","contractAddress":"` + a + `","hash":"` + h + `"},{"transactionType":"CALL"}]}`

	got, err := deployment.ReadFoundry(strings.NewReader(raw))
	if err != nil || len(got) != 1 || got[0].Kind != "CREATE2" {
		t.Fatalf("foundry claims = %v, %v", got, err)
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
