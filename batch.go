package evmkit

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type batchResult struct {
	response *Response
	err      error
}
type batchCall struct {
	ctx  context.Context
	req  *Request
	done chan batchResult
}
type autoBatcher struct {
	c     *Client
	mu    sync.Mutex
	queue []batchCall
}

func (b *autoBatcher) call(ctx context.Context, req *Request) (*Response, error) {
	item := batchCall{
		ctx,
		req,
		make(chan batchResult, 1),
	}

	b.mu.Lock()
	if len(b.queue) == 0 {
		worker, done, err := b.c.activity(b.c.life)
		if err != nil {
			b.mu.Unlock()
			return nil, err
		}

		go b.run(worker, done)
	}

	b.queue = append(b.queue, item)
	b.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case reply := <-item.done:
		return reply.response, reply.err
	}
}

func (b *autoBatcher) run(ctx context.Context, done func()) {
	defer done()

	_ = pause(ctx, 2*time.Millisecond)

	b.mu.Lock()
	queue := b.queue
	b.queue = nil
	b.mu.Unlock()

	for len(queue) > 0 {
		n := min(100, len(queue))
		b.flush(ctx, queue[:n])
		queue = queue[n:]
	}
}

func (b *autoBatcher) flush(ctx context.Context, queue []batchCall) {
	request := &Request{
		Header: make(http.Header),
	}

	items := make([]batchCall, 0, len(queue))
	for _, item := range queue {
		if item.ctx.Err() == nil {
			request.Batch = append(request.Batch, item.req)
			items = append(items, item)
		}
	}

	if len(items) == 0 {
		return
	}

	response, err := b.c.handler(ctx, request)
	if err != nil || response == nil || len(response.Batch) != len(items) {
		for _, item := range items {
			resp, callErr := b.c.handler(item.ctx, item.req)
			item.done <- batchResult{
				resp,
				callErr,
			}
		}

		return
	}

	for i, item := range items {
		result := response.Batch[i]
		if IsRetryable(result.Err) {
			result, err = b.c.handler(item.ctx, item.req)
			item.done <- batchResult{
				result,
				err,
			}

			continue
		}

		item.done <- batchResult{
			response: result,
		}
	}
}

func checkResponse(response *Response, err error) (*Response, error) {
	if err == nil && response == nil {
		return nil, fmt.Errorf("%w: middleware returned a nil response", ErrInvalidRPCResponse)
	}

	return response, err
}
