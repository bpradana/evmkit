package contract_test

import (
	"testing"

	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestDeployEncodesConstructorAndReturnsAddress(t *testing.T) {
	c := evmtest.New(t)
	w := c.Client().WithSigner(c.Account("alice"))

	const abi = `[{"type":"constructor","inputs":[{"name":"flag","type":"bool"}]}]`
	for _, input := range []struct {
		abi      string
		bytecode string
		args     []any
	}{
		{
			"{",
			"60006000f3",
			[]any{true},
		}, {
			abi,
			"bad",
			[]any{true},
		}, {
			abi,
			"",
			[]any{true},
		}, {
			abi,
			"60006000f3",
			[]any{"wrong"},
		},
	} {
		if p, err := contract.Deploy(t.Context(), w, input.abi, input.bytecode, input.args); p != nil || err == nil {
			t.Errorf("invalid deployment = %v, %v", p, err)
		}
	}

	p, err := contract.Deploy(t.Context(), w, abi, "0x60006000f3", []any{true})
	if err != nil {
		t.Fatal(err)
	}

	c.Mine(1)

	receipt, err := p.Wait(t.Context())
	if err != nil || receipt.ContractAddress != crypto.CreateAddress(w.Address(), p.Nonce()) {
		t.Fatalf("deployment = %v, %v", receipt, err)
	}
}
