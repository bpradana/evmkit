package indexer_test

import (
	"database/sql"
	"testing"

	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/indexer"
)

func TestInvalidFinalityConfiguration(t *testing.T) {
	chain := evmtest.New(t)

	_, err := indexer.NewWithAdapter(chain.Client(), indexer.SQL((*sql.DB)(nil)), indexer.Config{
		Name:     "invalid",
		Finality: indexer.Confirmations(0),
	})
	if err == nil {
		t.Fatal("accepted zero confirmations")
	}
}
