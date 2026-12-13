package evmtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/bpradana/evmkit"
)

func exchange(body []byte, handle func(request) (response, bool)) ([]byte, error) {
	batch := bytes.HasPrefix(bytes.TrimSpace(body), []byte("["))

	var (
		calls []request
		err   error
	)
	if batch {
		err = json.Unmarshal(body, &calls)
	} else {
		calls = make([]request, 1)
		err = json.Unmarshal(body, &calls[0])
	}

	if err != nil {
		return nil, err
	}

	results := make([]response, len(calls))
	for i, call := range calls {
		result, ok := handle(call)
		if !ok {
			return nil, errors.New("evmtest: RPC unavailable")
		}

		results[i] = result
	}

	if batch {
		return json.Marshal(results)
	}

	return json.Marshal(results[0])
}

// Request records a fake RPC call for inspection.
type Request struct {
	Method string
	Params []json.RawMessage
}

// FakeRPC implements evmkit.Transport with scripted responses.
type FakeRPC struct {
	mu       sync.Mutex
	handlers map[string][]response
	requests []Request
}

var _ evmkit.Transport = (*FakeRPC)(nil)

// Expectation configures a response for one RPC method.
type Expectation struct {
	fake   *FakeRPC
	method string
}

// On starts a scripted response. A single remaining response repeats.
func (f *FakeRPC) On(method string) *Expectation {
	return &Expectation{
		f,
		method,
	}
}

// Return scripts a JSON-encodable result.
func (e *Expectation) Return(value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}

	e.add(response{
		Result: raw,
	})
}

// Fail scripts a provider error.
func (e *Expectation) Fail(failure RPCFailure) {
	e.add(response{
		Error: &failure,
	})
}

func (e *Expectation) add(r response) {
	e.fake.mu.Lock()
	defer e.fake.mu.Unlock()

	if e.fake.handlers == nil {
		e.fake.handlers = make(map[string][]response)
	}

	e.fake.handlers[e.method] = append(e.fake.handlers[e.method], r)
}

// Requests returns the recorded sequence of requests.
func (f *FakeRPC) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]Request(nil), f.requests...)
}

// RoundTrip decodes a request or batch and replays the configured responses.
func (f *FakeRPC) RoundTrip(ctx context.Context, _ string, body []byte) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return exchange(body, func(call request) (response, bool) {
		f.requests = append(f.requests, Request{
			call.Method,
			call.Params,
		})
		items := f.handlers[call.Method]

		reply := response{
			Error: &RPCFailure{
				Code:    -32601,
				Message: "unscripted method",
			},
		}
		if len(items) > 0 {
			reply = items[0]
			if len(items) > 1 {
				f.handlers[call.Method] = items[1:]
			}
		}

		reply.Version, reply.ID = "2.0", call.ID

		return reply, true
	})
}

// Close releases no resources. FakeRPC is in-memory.
func (f *FakeRPC) Close() error {
	return nil
}
