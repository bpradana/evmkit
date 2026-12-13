package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/bpradana/evmkit"
)

type testCache map[string][]byte

func (c testCache) Get(key string) ([]byte, bool) {
	v, ok := c[key]
	return v, ok
}
func (c testCache) Set(key string, value []byte) {
	c[key] = value
}

func TestHeaderAndImmutableCaching(t *testing.T) {
	cache := make(testCache)
	calls := 0
	next := func(_ context.Context, r *evmkit.Request) (*evmkit.Response, error) {
		calls++

		if r.Header.Get("X-Test") != "value" {
			t.Errorf("header = %v", r.Header)
		}

		return &evmkit.Response{
			Result: json.RawMessage(`{"hash":"0x1"}`),
		}, nil
	}
	h := CacheImmutable(cache)(Header("X-Test", "value")(next))

	input := &evmkit.Request{
		Method: "eth_getBlockByHash",
		Params: []any{"0x1", true},
		Header: make(http.Header),
	}
	for range 2 {
		if _, err := h(t.Context(), input); err != nil {
			t.Fatal(err)
		}
	}

	if calls != 1 || input.Header.Get("X-Test") != "" {
		t.Fatalf("calls = %d, original headers = %v", calls, input.Header)
	}

	input.Method = "eth_blockNumber"
	if _, err := h(t.Context(), input); err != nil || calls != 2 {
		t.Fatalf("mutable method calls = %d, %v", calls, err)
	}
}

func TestRateLimitRespectsContextAndInvalidLimits(t *testing.T) {
	ok := func(context.Context, *evmkit.Request) (*evmkit.Response, error) {
		return &evmkit.Response{}, nil
	}
	if _, err := RateLimit(0)(ok)(t.Context(), &evmkit.Request{}); err == nil {
		t.Fatal("invalid rate accepted")
	}

	h := RateLimit(0.1)(ok)
	if _, err := h(t.Context(), &evmkit.Request{}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := h(ctx, &evmkit.Request{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request = %v", err)
	}
}
