package main

import "testing"

func TestRequiresEndpointAndDatabase(t *testing.T) {
	if err := run(t.Context(), "", ""); err == nil {
		t.Fatal("benchmark accepted an unset endpoint and database")
	}
}
