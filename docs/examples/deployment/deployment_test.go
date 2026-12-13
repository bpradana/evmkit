package deployment

import (
	"math/big"
	"testing"

	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
)

func TestDeployThenReadAnswer(t *testing.T) {
	chain := evmtest.New(t)
	wallet := chain.Client().WithSigner(chain.Account("alice"))

	pending, err := DeployAnswer(t.Context(), wallet)
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if receipt.ContractAddress == (common.Address{}) {
		t.Fatal("deployment receipt has no contract address")
	}

	deployed := contract.MustFromABI(chain.Client(), receipt.ContractAddress, ABI)

	answer, err := contract.Call[*big.Int](t.Context(), deployed, "answer")
	if err != nil {
		t.Fatal(err)
	}

	if answer.Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("contract answer = %s, want 42", answer)
	}
}
