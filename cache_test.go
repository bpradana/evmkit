package evmkit

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
)

func TestCacheAccessOrderAndCopies(t *testing.T) {
	cache := newCache()
	original := []byte("immutable")
	cache.Set("old", original)
	original[0] = 'I'

	for i := range 31 {
		cache.Set(strconv.Itoa(i), []byte("value"))
	}

	first, ok := cache.Get("old")
	if !ok || string(first) != "immutable" {
		t.Fatalf("cached = %q, %t", first, ok)
	}

	first[0] = 'X'

	cache.Set("new", []byte("value"))

	if _, ok := cache.Get("0"); ok {
		t.Fatal("least recently used item survived")
	}

	if data, _ := cache.Get("old"); string(data) != "immutable" {
		t.Fatalf("cached bytes were mutated: %q", data)
	}

	cache.Set("huge", make([]byte, (1<<20)+1))

	if _, ok := cache.Get("huge"); ok {
		t.Fatal("oversized value was cached")
	}
}

func TestCacheKeyScopesSuccessesToChain(t *testing.T) {
	cache := newCache()
	calls := 0
	handler := func(context.Context, *Request) (*Response, error) {
		calls++
		if calls <= 1 {
			return &Response{
				Result: json.RawMessage("null"),
			}, nil
		}

		return &Response{
			Result: json.RawMessage(`{"hash":"0x1"}`),
		}, nil
	}

	req := &Request{
		Method: "eth_getBlockByHash",
		Params: []any{"0x1", true},
	}
	for _, chain := range []uint64{1, 1, 1, 2} {
		if _, err := cachedReads(handler, cache, chain)(t.Context(), req); err != nil {
			t.Fatal(err)
		}
	}

	if calls != 3 {
		t.Fatalf("underlying calls = %d, want 3", calls)
	}
}
