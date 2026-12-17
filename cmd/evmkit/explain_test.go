package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bpradana/evmkit/explain"
	"github.com/ethereum/go-ethereum/common"
)

func TestExplainRejectsMalformedHash(t *testing.T) {
	err := run(t.Context(), []string{"explain", "0x1"})
	if err == nil || !strings.Contains(err.Error(), "32-byte transaction hash") {
		t.Fatalf("malformed hash error = %v", err)
	}
}

func TestHumanExplanationReportsMissingEvidence(t *testing.T) {
	var out bytes.Buffer

	hash := common.Hash{1}
	result := explain.Result{
		Hash:          &hash,
		ChainID:       1,
		Status:        "not_observed",
		RetryGuidance: "reconcile_existing_transaction",
		Limitations:   []string{"No provider observation."},
	}

	if err := printExplanation(&out, result); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{hash.Hex(), "not_observed", "No provider observation."} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q: %s", want, &out)
		}
	}
}
