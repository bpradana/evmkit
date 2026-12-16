package main

import (
	"strings"
	"testing"
)

func TestRunRequiresAddress(t *testing.T) {
	if err := run(t.Context(), config{}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "address") {
		t.Fatalf("input error = %v", err)
	}
}
