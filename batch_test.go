package evmkit

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
)

func TestAutoBatchCorrelatesResponses(t *testing.T) {
	var sawBatch atomic.Bool

	record := func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			if r.IsBatch() && len(r.Batch) > 1 {
				sawBatch.Store(true)
			}

			return next(ctx, r)
		}
	}
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		return r.Params[0], nil
	}, WithAutoBatch(), WithMiddleware(record))
	calls := []batchCall{
		{
			ctx: t.Context(),
			req: &Request{
				Method: "eth_getBalance",
				Params: []any{"0x1"},
				Header: http.Header{},
			},
			done: make(chan batchResult, 1),
		},
		{
			ctx: t.Context(),
			req: &Request{
				Method: "eth_getBalance",
				Params: []any{"0x2"},
				Header: http.Header{},
			},
			done: make(chan batchResult, 1),
		},
	}
	c.batcher.flush(t.Context(), calls)

	for i, call := range calls {
		got := <-call.done
		if got.err != nil || string(got.response.Result) != "\""+calls[i].req.Params[0].(string)+"\"" {
			t.Fatalf("batch %d = %+v", i, got)
		}
	}

	if !sawBatch.Load() {
		t.Fatal("middleware did not receive a batch")
	}
}

func TestAutoBatchCancelAndClose(t *testing.T) {
	c := clientFor(t, func(_ context.Context, _ string, _ wireRequest) (any, error) {
		return "0x9", nil
	}, WithAutoBatch())

	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			got, err := c.BlockNumber(t.Context())
			if err != nil || got != 9 {
				t.Errorf("head = %d, %v", got, err)
			}
		})
	}

	wg.Wait()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := c.BlockNumber(ctx); err == nil {
		t.Fatal("canceled request succeeded")
	}

	if err := c.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := c.BlockNumber(t.Context()); err != ErrClosed {
		t.Fatalf("closed request error = %v", err)
	}
}
