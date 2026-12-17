package explain

import (
	"testing"

	"github.com/bpradana/evmkit/evmtest"
)

func TestERC20MetadataUnavailableForEOA(t *testing.T) {
	chain := evmtest.New(t)
	address := chain.Account("alice").Address()

	if got := tokenMetadata(t.Context(), chain.Client(), address); got != nil {
		t.Fatalf("unexpected metadata: %+v", got)
	}
}
