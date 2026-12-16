package indexregistry

import "testing"

func TestExampleRequiresDatabase(t *testing.T) {
	if _, err := RegistryIndexer(nil, nil, "registry", [20]byte{}, 0); err == nil {
		t.Fatal("expected a database requirement")
	}
}
