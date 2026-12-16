package main

import (
	"strings"
	"testing"
)

func TestIndexerRejectsInvalidInspectionInputs(t *testing.T) {
	cmd := newIndexerCommand()
	cmd.SetArgs([]string{"verify", "--rpc", "http://unused.invalid", "--store", "redis://unused.invalid", "--name", "registry"})

	if err := cmd.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), "PostgreSQL") {
		t.Fatalf("invalid store = %v", err)
	}

	if _, err := indexerFinality("confirmations", 0); err == nil {
		t.Fatal("accepted a zero-depth confirmation policy")
	}
}
