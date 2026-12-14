package evmkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

type testTransportFunc func(context.Context, string, []byte) ([]byte, error)

func (f testTransportFunc) RoundTrip(ctx context.Context, url string, body []byte) ([]byte, error) {
	return f(ctx, url, body)
}
func (testTransportFunc) Close() error {
	return nil
}

type rpcScript func(context.Context, string, wireRequest) (any, error)

func usingScript(script rpcScript) Option {
	return WithTransport(testTransportFunc(func(ctx context.Context, url string, body []byte) ([]byte, error) {
		single := !bytes.HasPrefix(body, []byte("["))

		var requests []wireRequest
		if single {
			requests = make([]wireRequest, 1)
			if err := json.Unmarshal(body, &requests[0]); err != nil {
				return nil, err
			}
		} else if err := json.Unmarshal(body, &requests); err != nil {
			return nil, err
		}

		replies := make([]wireResponse, len(requests))
		for i, req := range requests {
			value, err := script(ctx, url, req)
			if err != nil {
				return nil, err
			}

			reply := wireResponse{
				Version: "2.0",
				ID:      req.ID,
			}
			if failure, ok := value.(*wireError); ok {
				reply.Error = failure
			} else {
				encoded, err := json.Marshal(value)
				if err != nil {
					return nil, err
				}

				reply.Result = encoded
			}

			replies[i] = reply
		}

		if single {
			return json.Marshal(replies[0])
		}

		return json.Marshal(replies)
	}))
}

func clientFor(t *testing.T, script rpcScript, opts ...Option) *Client {
	t.Helper()

	defaults := []Option{WithRPC("http://mock.invalid"), WithRetry(0, nil), usingScript(func(ctx context.Context, url string, req wireRequest) (any, error) {
		if req.Method == "eth_chainId" {
			return "0x539", nil
		}

		return script(ctx, url, req)
	})}

	client, err := New(t.Context(), append(defaults, opts...)...)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	return client
}

func TestRPCFailoverPreservesIdenticalBroadcasts(t *testing.T) {
	var (
		mu          sync.Mutex
		submissions []string
	)

	c := clientFor(t, func(_ context.Context, url string, req wireRequest) (any, error) {
		if req.Method != "eth_sendRawTransaction" {
			t.Errorf("unexpected RPC method %s", req.Method)
		}

		mu.Lock()

		submissions = append(submissions, req.Params[0].(string))
		mu.Unlock()

		if url == "http://first.invalid" {
			return nil, errors.New("connection lost")
		}

		return &wireError{
			Code:    -32000,
			Message: "replacement transaction underpriced",
		}, nil
	}, WithRPC("http://first.invalid", "http://second.invalid"))

	var hash common.Hash

	err := c.RPC().CallContext(t.Context(), &hash, "eth_sendRawTransaction", "0xf00d")
	if !errors.Is(err, ErrBroadcastUnknown) || !errors.Is(err, ErrUnderpriced) {
		t.Fatalf("broadcast error = %v", err)
	}

	if len(submissions) != 2 || submissions[0] != submissions[1] {
		t.Fatalf("submissions = %v", submissions)
	}
}

func TestRPCQuorumRequiresAgreement(t *testing.T) {
	const (
		a    = "http://a.invalid"
		b    = "http://b.invalid"
		cURL = "http://c.invalid"
	)

	for _, agrees := range []bool{true, false} {
		t.Run(map[bool]string{true: "agreement", false: "disagreement"}[agrees], func(t *testing.T) {
			c := clientFor(t, func(_ context.Context, url string, _ wireRequest) (any, error) {
				switch url {
				case a:
					return "0x1", nil
				case b:
					if agrees {
						return "0x1", nil
					}

					return "0x2", nil
				default:
					return "0x3", nil
				}
			}, WithRPC(a, b, cURL), Quorum(2))

			var result string

			err := c.RPC().CallContext(t.Context(), &result, "eth_getBalance", "0x1", "0x2")
			if agrees && (err != nil || result != "0x1") {
				t.Fatalf("balance = %s, %v", result, err)
			}

			if !agrees && !errors.Is(err, ErrUnavailable) {
				t.Fatalf("disagree error = %v", err)
			}
		})
	}
}

func TestRPCClassificationAndRedaction(t *testing.T) {
	for _, tc := range []struct {
		code    int
		message string
		want    error
	}{
		{
			-32000,
			"already known",
			errAlreadyKnown,
		}, {
			-32000,
			"old nonce",
			ErrNonceTooLow,
		}, {
			-32000,
			"fee too low",
			ErrUnderpriced,
		},
		{
			-32000,
			"insufficient funds",
			ErrInsufficientFunds,
		}, {
			3,
			"execution reverted",
			ErrReverted,
		}, {
			429,
			"slow down",
			ErrRateLimited,
		},
		{
			-32603,
			"internal failure",
			ErrUnavailable,
		}, {
			-32000,
			"unknown block",
			ErrNotFound,
		}, {
			-32602,
			"invalid arg",
			nil,
		},
	} {
		if got := classify(&wireError{
			Code:    tc.code,
			Message: tc.message,
		}); got != tc.want {
			t.Errorf("classify(%q) = %v, want %v", tc.message, got, tc.want)
		}
	}

	c := clientFor(t, func(context.Context, string, wireRequest) (any, error) {
		return &wireError{
			Code:    -32602,
			Message: "internal token s3cr3t",
		}, nil
	}, WithRPC("https://name:pass@example.test/path?key=s3cr3t"))
	_, err := c.BlockNumber(t.Context())

	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Endpoint != "https://example.test/***" || rpcErr.Message != "internal token s3cr3t" {
		t.Fatalf("RPC error = %#v", rpcErr)
	}

	if bytes.Contains([]byte(err.Error()), []byte("s3cr3t")) {
		t.Fatalf("error contains credentials: %s", err)
	}
}

func TestRPCTimeoutAndMiddlewareOrder(t *testing.T) {
	var events []string

	log := func(name string) Middleware {
		return func(next Handler) Handler {
			return func(ctx context.Context, r *Request) (*Response, error) {
				if r.Method != "eth_chainId" {
					events = append(events, name)
				}

				return next(ctx, r)
			}
		}
	}
	c := clientFor(t, func(ctx context.Context, _ string, _ wireRequest) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, WithTimeout(40*time.Millisecond), WithMiddleware(log("outer")), WithEndpointMiddleware("http://mock.invalid", log("endpoint")))

	_, err := c.BlockNumber(t.Context())
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}

	if len(events) != 2 || events[0] != "outer" || events[1] != "endpoint" {
		t.Fatalf("middleware = %v", events)
	}
}

func TestRPCQuorumBlockNumberAcceptsLaggingProviders(t *testing.T) {
	const (
		a = "http://a.invalid"
		b = "http://b.invalid"
		d = "http://d.invalid"
	)

	for _, unavailable := range []bool{false, true} {
		c := clientFor(t, func(_ context.Context, url string, _ wireRequest) (any, error) {
			switch url {
			case a:
				return "0xa", nil
			case b:
				if !unavailable {
					return "0xc", nil
				}

				return "invalid height", nil
			default:
				if !unavailable {
					return "0xe", nil
				}

				return nil, ErrUnavailable
			}
		}, WithRPC(a, b, d), Quorum(2))

		head, err := c.BlockNumber(t.Context())
		if !unavailable && (err != nil || head != 12) {
			t.Fatalf("head = %d, %v", head, err)
		}

		if unavailable && !errors.Is(err, ErrUnavailable) {
			t.Fatalf("insufficient valid heads = %d, %v", head, err)
		}
	}
}

func TestEndpointLimitHonorsContextWhileQueued(t *testing.T) {
	ep := &endpoint{
		gate: make(chan struct{}, 1),
	}
	ep.gate <- struct{}{}

	done := make(chan error, 1)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	go func() {
		done <- ep.limit(ctx, 1)
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("queued limit error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("queued limit did not observe cancellation")
	}

	<-ep.gate

	if err := ep.limit(ctx, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled limit error = %v", err)
	}

	if err := ep.limit(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
}

func TestRoutingPoliciesAndRetryHook(t *testing.T) {
	const (
		first  = "http://first.invalid"
		second = "http://second.invalid"
	)

	for _, tc := range []struct {
		name string
		opt  Option
		want []string
	}{
		{
			name: "failover",
			opt:  Failover(),
			want: []string{first, first},
		},
		{
			name: "round robin",
			opt:  RoundRobin(),
			want: []string{first, second},
		},
		{
			name: "fastest",
			opt:  Fastest(),
			want: []string{second, second},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var endpoints []string

			c := clientFor(t, func(_ context.Context, url string, _ wireRequest) (any, error) {
				endpoints = append(endpoints, url)
				return "0x1", nil
			}, WithRPC(first, second), tc.opt)

			c.endpoints[0].latency.Store(int64(time.Hour))
			c.endpoints[1].latency.Store(1)

			for range 2 {
				if _, err := c.BlockNumber(t.Context()); err != nil {
					t.Fatal(err)
				}
			}

			if !slices.Equal(endpoints, tc.want) {
				t.Fatalf("routed to %v, want %v", endpoints, tc.want)
			}
		})
	}

	var (
		calls   int
		retried string
	)

	c := clientFor(t, func(_ context.Context, _ string, _ wireRequest) (any, error) {
		calls++
		if calls == 1 {
			return &wireError{
				Code:    -32603,
				Message: "temporarily unavailable",
			}, nil
		}

		return "0x2", nil
	}, WithRetry(1, func(int) time.Duration {
		return 0
	}), WithHooks(Hooks{
		OnRetry: func(_ context.Context, method string) {
			retried = method
		},
	}))

	head, err := c.BlockNumber(t.Context())
	if err != nil || head != 2 || retried != "eth_blockNumber" || calls != 2 {
		t.Fatalf("head = %d, calls = %d, retry = %q, error = %v", head, calls, retried, err)
	}
}

func TestComposeHooksPreservesCallbackOrder(t *testing.T) {
	var calls []string

	app := Hooks{
		OnSend: func(TxInfo) {
			calls = append(calls, "app")
		},
		OnRetry: func(_ context.Context, method string) {
			calls = append(calls, "app "+method)
		},
	}
	telemetry := Hooks{
		OnSend: func(TxInfo) {
			calls = append(calls, "telemetry")
		},
		OnRetry: func(_ context.Context, method string) {
			calls = append(calls, "telemetry "+method)
		},
	}
	hooks := ComposeHooks(Hooks{}, app, telemetry)
	hooks.OnSend(TxInfo{})
	hooks.OnRetry(t.Context(), "eth_call")

	if got := strings.Join(calls, ","); got != "app,telemetry,app eth_call,telemetry eth_call" {
		t.Fatal(got)
	}
}
