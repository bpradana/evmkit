package indexer

import "testing"

func TestAdaptiveRangeBounds(t *testing.T) {
	if nextRange(32, 48, 3) != 48 || nextRange(32, 48, 30000) != 16 || nextRange(1, 48, 30000) != 1 {
		t.Fatal("range growth or shrink exceeded its bounds")
	}
}
