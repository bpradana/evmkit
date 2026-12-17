package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCacheABINeverOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "abi.json")
	if err := cacheABI(path, []byte("[]")); err != nil {
		t.Fatal(err)
	}

	if err := cacheABI(path, []byte("[{}]")); !os.IsExist(err) {
		t.Fatalf("repeated cache write: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil || string(data) != "[]" {
		t.Fatalf("cache overwritten: %v", err)
	}
}
