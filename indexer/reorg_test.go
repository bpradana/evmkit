package indexer_test

import (
	"testing"

	"github.com/bpradana/evmkit/indexer"
)

func TestOptimisticPolicyRequiresRetention(t *testing.T) {
	if indexer.Optimistic(1) == indexer.Optimistic(2) {
		t.Fatal("rollback retention lost from finality policy")
	}
}
