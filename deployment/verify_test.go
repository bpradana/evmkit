package deployment_test

import (
	"errors"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/deployment"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
)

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
