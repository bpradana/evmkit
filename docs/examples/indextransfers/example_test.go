package indextransfers

import "testing"

func TestExampleRequiresDatabase(t *testing.T) {
	if _, err := TransfersIndexer(nil, nil, "transfers", nil, [20]byte{}); err == nil {
		t.Fatal("expected a database requirement")
	}
}
