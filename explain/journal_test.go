package explain

import (
	"errors"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
)

func TestExplainJournalMissingKey(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()
	account := chain.Account("alice").Address()

	_, err := ByKey(t.Context(), client, evmkit.NewMemoryStore(client.ChainID()), account, "missing", Options{})
	if !errors.Is(err, evmkit.ErrNotFound) {
		t.Fatalf("missing journal operation = %v", err)
	}

	_, err = ByKey(t.Context(), client, evmkit.NewMemoryStore(client.ChainID()+1), account, "missing", Options{})
	if !errors.Is(err, evmkit.ErrWrongChain) {
		t.Fatalf("wrong journal chain = %v", err)
	}
}
