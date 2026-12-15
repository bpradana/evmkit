package evmkit

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ethereum/go-ethereum/common/hexutil"
)

// RPC runs a JSON-RPC method through the client pipeline.
type RPC interface {
	CallContext(ctx context.Context, result any, method string, args ...any) error
}

// Transport exchanges JSON-RPC messages. Endpoint contains the configured URL.
type Transport interface {
	RoundTrip(ctx context.Context, endpoint string, body []byte) ([]byte, error)
	Close() error
}

// Cache stores immutable encoded RPC results.
type Cache interface {
	Get(string) ([]byte, bool)
	Set(string, []byte)
}

// Request represents a logical RPC call or a JSON-RPC batch.
type Request struct {
	Method   string
	Params   []any
	Header   http.Header
	Endpoint string
	Batch    []*Request
}

// IsBatch reports whether the request contains a batch.
func (r *Request) IsBatch() bool {
	return len(r.Batch) > 0
}

// Response contains an encoded result and optional provider failure.
type Response struct {
	Result   json.RawMessage
	Err      error
	Endpoint string
	Batch    []*Response
}

// Handler processes one RPC request.
type Handler func(context.Context, *Request) (*Response, error)

// Middleware wraps a request handler.
type Middleware func(Handler) Handler

// Hooks receives synchronous callbacks. Callbacks must return promptly and
// must not call Client.Close while a client operation is active.
type Hooks struct {
	OnSend     func(TxInfo)
	OnConfirm  func(TxInfo)
	OnReplace  func(TxInfo)
	OnReorg    func(TxInfo)
	OnFailover func(endpoint string)
	OnRetry    func(context.Context, string)
}

// Telemetry configures instrumentation for each RPC attempt and client event.
type Telemetry struct {
	RPC   Middleware
	Hooks Hooks
}

// ComposeHooks calls each configured callback in the order supplied.
func ComposeHooks(hooks ...Hooks) Hooks {
	var combined Hooks
	for _, h := range hooks {
		combined.OnSend = chainCallback(combined.OnSend, h.OnSend)
		combined.OnConfirm = chainCallback(combined.OnConfirm, h.OnConfirm)
		combined.OnReplace = chainCallback(combined.OnReplace, h.OnReplace)
		combined.OnReorg = chainCallback(combined.OnReorg, h.OnReorg)
		combined.OnFailover = chainCallback(combined.OnFailover, h.OnFailover)

		switch {
		case combined.OnRetry == nil:
			combined.OnRetry = h.OnRetry
		case h.OnRetry != nil:
			previous := combined.OnRetry
			combined.OnRetry = func(ctx context.Context, method string) {
				previous(ctx, method)
				h.OnRetry(ctx, method)
			}
		}
	}

	return combined
}

func chainCallback[T any](first, second func(T)) func(T) {
	switch {
	case first == nil:
		return second
	case second == nil:
		return first
	default:
		return func(value T) {
			first(value)
			second(value)
		}
	}
}

type wireRequest struct {
	Version string `json:"jsonrpc"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type wireError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type wireResponse struct {
	Version string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *wireError      `json:"error,omitempty"`
}

func wrap(next Handler, middleware []Middleware) Handler {
	for i := len(middleware) - 1; i >= 0; i-- {
		next = middleware[i](next)
	}

	return next
}

type endpoint struct {
	url      string
	verified atomic.Bool
	latency  atomic.Int64
	gate     chan struct{}
	next     time.Time
	handler  Handler
}

// ProviderStatus describes one configured RPC endpoint. LastLatency is the
// duration of its most recent successful attempt.
type ProviderStatus struct {
	Endpoint    string
	Verified    bool
	LastLatency time.Duration
}

// Providers returns a snapshot of endpoint verification and successful RPC
// latency. Credentials and URL paths are redacted.
func (c *Client) Providers() []ProviderStatus {
	providers := make([]ProviderStatus, 0, len(c.endpoints))
	for _, endpoint := range c.endpoints {
		providers = append(providers, ProviderStatus{
			Endpoint:    redactURL(endpoint.url),
			Verified:    endpoint.verified.Load(),
			LastLatency: time.Duration(endpoint.latency.Load()),
		})
	}

	return providers
}

type rpcClient struct {
	c *Client
}

// CallContext invokes an RPC method and unmarshals its result.
func (r rpcClient) CallContext(ctx context.Context, result any, method string, args ...any) error {
	if err := r.c.writeGuard(method); err != nil {
		return err
	}

	req := &Request{
		Method: method,
		Params: args,
		Header: make(http.Header),
	}

	var (
		resp *Response
		err  error
	)
	if r.c.batcher != nil && readMethod(method) && !strings.HasPrefix(r.c.cfg.Routing, "quorum:") {
		resp, err = r.c.batcher.call(ctx, req)
	} else {
		resp, err = r.c.request(ctx, req)
	}

	resp, err = checkResponse(resp, err)
	if err != nil {
		return err
	}

	if resp.Err != nil {
		return resp.Err
	}

	if result == nil {
		return nil
	}

	if bytes.Equal(resp.Result, []byte("null")) {
		return ErrNotFound
	}

	if err = json.Unmarshal(resp.Result, result); err != nil {
		return fmt.Errorf("evmkit: decode %s result: %w", method, err)
	}

	return nil
}

func (c *Client) request(ctx context.Context, req *Request) (*Response, error) {
	ctx, done, err := c.activity(ctx)
	if err != nil {
		return nil, err
	}
	defer done()

	return c.handler(ctx, req)
}

func (c *Client) writeGuard(method string) error {
	if readMethod(method) {
		return nil
	}

	switch c.cfg.Mode {
	case "read_only":
		return ErrReadOnly
	case "dry_run":
		return fmt.Errorf("evmkit: raw RPC %s is disabled in dry-run mode: %w", method, ErrReadOnly)
	}

	return nil
}

func readMethod(method string) bool {
	switch method {
	case "eth_chainId", "eth_blockNumber", "eth_call", "eth_simulateV1", "eth_estimateGas", "eth_feeHistory", "eth_blobBaseFee", "eth_gasPrice", "eth_maxPriorityFeePerGas", "eth_createAccessList", "net_version", "net_listening", "net_peerCount", "web3_clientVersion", "debug_traceCall", "debug_traceTransaction":
		return true
	}

	return strings.HasPrefix(method, "eth_get")
}

func retryMethod(method string) bool {
	return readMethod(method) || method == "eth_sendRawTransaction"
}

func (c *Client) route(ctx context.Context, req *Request) (*Response, error) {
	if strings.HasPrefix(c.cfg.Routing, "quorum:") && readMethod(req.Method) {
		return c.quorum(ctx, req)
	}

	ordered := c.ordered()

	var last error

	uncertain := false

	for round := 0; round <= c.cfg.MaxRetries; round++ {
		for i, ep := range ordered {
			if !ep.verified.Load() {
				if err := c.verifyEndpoint(ctx, ep, c.chain.ID); err != nil {
					last = err
					continue
				}
			}

			resp, err := c.attempt(ctx, ep, req)
			if err == nil {
				if i > 0 && c.hooks.OnFailover != nil {
					c.hooks.OnFailover(redactURL(ep.url))
				}

				return resp, nil
			}

			last = err
			if req.Method == "eth_sendRawTransaction" {
				if IsRetryable(err) {
					uncertain = true
				}

				if uncertain && !IsRetryable(err) && !errors.Is(err, errAlreadyKnown) {
					return nil, errors.Join(ErrBroadcastUnknown, err)
				}
			}

			if (!req.IsBatch() && !retryMethod(req.Method)) || !IsRetryable(err) || ctx.Err() != nil {
				return nil, err
			}
		}

		if round < c.cfg.MaxRetries {
			delay := c.backoff(round)

			var status *httpFailure
			if errors.As(last, &status) {
				delay = max(delay, status.retryAfter)
			}

			if err := pause(ctx, delay); err != nil {
				return nil, errors.Join(last, err)
			}

			if c.hooks.OnRetry != nil {
				c.hooks.OnRetry(ctx, req.Method)
			}
		}
	}

	return nil, last
}

func (c *Client) ordered() []*endpoint {
	ordered := slices.Clone(c.endpoints)
	switch c.cfg.Routing {
	case "round_robin":
		start := int((c.rotation.Add(1) - 1) % uint64(len(ordered)))
		return append(slices.Clone(ordered[start:]), ordered[:start]...)
	case "fastest":
		slices.SortStableFunc(ordered, func(a, b *endpoint) int {
			x, y := a.latency.Load(), b.latency.Load()
			if x < y {
				return -1
			}

			if x > y {
				return 1
			}

			return 0
		})
	}

	return ordered
}

func (c *Client) quorum(ctx context.Context, req *Request) (*Response, error) {
	n, _ := strconv.Atoi(strings.TrimPrefix(c.cfg.Routing, "quorum:"))

	type result struct {
		resp *Response
		err  error
	}

	results := make(chan result, len(c.endpoints))

	var workers sync.WaitGroup

	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		workers.Wait()
	}()

	for _, ep := range c.endpoints {
		workers.Go(func() {
			if !ep.verified.Load() {
				if err := c.verifyEndpoint(ctx, ep, c.chain.ID); err != nil {
					results <- result{
						err: err,
					}

					return
				}
			}

			resp, err := c.attempt(ctx, ep, req)
			results <- result{
				resp,
				err,
			}
		})
	}

	count := make(map[string]int)

	type headResult struct {
		height hexutil.Uint64
		resp   *Response
	}

	var (
		failures []error
		heads    []headResult
	)

	for range c.endpoints {
		r := <-results
		if r.err != nil {
			failures = append(failures, r.err)
			continue
		}

		if req.Method == "eth_blockNumber" {
			var height *hexutil.Uint64
			if err := json.Unmarshal(r.resp.Result, &height); err != nil || height == nil {
				failures = append(failures, fmt.Errorf("%w: invalid block height", ErrInvalidRPCResponse))
				continue
			}

			heads = append(heads, headResult{
				height: *height,
				resp:   r.resp,
			})

			continue
		}

		var decoded any

		decoder := json.NewDecoder(bytes.NewReader(r.resp.Result))
		decoder.UseNumber()

		if err := decoder.Decode(&decoded); err != nil {
			failures = append(failures, err)
			continue
		}

		canonical, _ := json.Marshal(decoded)
		key := string(canonical)

		count[key]++
		if count[key] >= n {
			return r.resp, nil
		}
	}

	if len(heads) >= n {
		// Return the highest block reached by at least n providers.
		slices.SortFunc(heads, func(a, b headResult) int {
			return cmp.Compare(b.height, a.height)
		})

		return heads[n-1].resp, nil
	}

	return nil, fmt.Errorf("evmkit: %s: quorum of %d did not agree: %w", req.Method, n, errors.Join(append([]error{ErrUnavailable}, failures...)...))
}

func (c *Client) attempt(ctx context.Context, ep *endpoint, req *Request) (*Response, error) {
	call := *req

	call.Header = req.Header.Clone()
	if call.Header == nil {
		call.Header = make(http.Header)
	}

	call.Endpoint = ep.url

	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	start := time.Now()

	if c.cfg.RateLimit > 0 {
		if err := ep.limit(ctx, c.cfg.RateLimit); err != nil {
			return nil, errors.Join(ErrUnavailable, err)
		}
	}

	select {
	case c.rpcSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, errors.Join(ErrUnavailable, ctx.Err())
	}

	defer func() {
		<-c.rpcSlots
	}()

	if err := ctx.Err(); err != nil {
		return nil, errors.Join(ErrUnavailable, err)
	}

	resp, err := ep.handler(ctx, &call)
	if err == nil && resp != nil {
		err = resp.Err
	}

	if err == nil && resp == nil {
		err = fmt.Errorf("%w: middleware returned a nil response", ErrInvalidRPCResponse)
	}

	if err == nil {
		ep.latency.Store(int64(time.Since(start)))
	}

	if c.logger != nil {
		c.logger.Debug("evmkit RPC", "method", req.Method, "endpoint", redactURL(ep.url), "duration", time.Since(start))
	}

	return resp, err
}

func (ep *endpoint) limit(ctx context.Context, rate float64) error {
	select {
	case ep.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}

	defer func() {
		<-ep.gate
	}()

	if err := ctx.Err(); err != nil {
		return err
	}

	if d := time.Until(ep.next); d > 0 {
		if err := pause(ctx, d); err != nil {
			return err
		}
	}

	ep.next = time.Now().Add(time.Duration(min(float64(time.Second)/rate, float64(24*time.Hour))))

	return nil
}

func (c *Client) verifyEndpoint(ctx context.Context, ep *endpoint, expected uint64) error {
	_, err := c.endpointChainID(ctx, ep, expected)
	return err
}

func (c *Client) endpointChainID(ctx context.Context, ep *endpoint, expected uint64) (uint64, error) {
	resp, err := c.attempt(ctx, ep, &Request{
		Method: "eth_chainId",
		Header: make(http.Header),
	})
	if err != nil {
		return 0, err
	}

	var id hexutil.Uint64
	if err = json.Unmarshal(resp.Result, &id); err != nil || id == 0 {
		return 0, fmt.Errorf("evmkit: invalid chain ID from %s", redactURL(ep.url))
	}

	if expected != 0 && uint64(id) != expected {
		return 0, fmt.Errorf("evmkit: %s: %w: endpoint is %d, expected %d", redactURL(ep.url), ErrWrongChain, id, expected)
	}

	ep.verified.Store(true)

	return uint64(id), nil
}

func (c *Client) exchange(ctx context.Context, req *Request) (*Response, error) {
	requests := req.Batch
	if !req.IsBatch() {
		requests = []*Request{req}
	}

	wires := make([]wireRequest, len(requests))
	for i, r := range requests {
		params := r.Params
		if params == nil {
			params = []any{}
		}

		wires[i] = wireRequest{
			"2.0",
			c.requestID.Add(1),
			r.Method,
			params,
		}
	}

	var (
		body []byte
		err  error
	)
	if req.IsBatch() {
		body, err = json.Marshal(wires)
	} else {
		body, err = json.Marshal(wires[0])
	}

	if err != nil {
		return nil, fmt.Errorf("evmkit: encode RPC request: %w", err)
	}

	raw, err := c.transport.RoundTrip(context.WithValue(ctx, headerKey{}, req.Header), req.Endpoint, body)
	if err != nil {
		var httpErr *httpFailure
		switch {
		case errors.As(err, &httpErr) && httpErr.status == 429:
			return nil, errors.Join(ErrRateLimited, httpErr)
		case errors.As(err, &httpErr) && httpErr.status < 500:
			return nil, &RPCError{
				Code:     httpErr.status,
				Method:   req.Method,
				Endpoint: redactURL(req.Endpoint),
			}
		case ctx.Err() != nil:
			return nil, errors.Join(ErrUnavailable, ctx.Err())
		default:
			return nil, fmt.Errorf("evmkit: %s at %s: %w", req.Method, redactURL(req.Endpoint), ErrUnavailable)
		}
	}

	var replies []wireResponse
	if req.IsBatch() {
		err = json.Unmarshal(raw, &replies)
	} else {
		replies = make([]wireResponse, 1)
		err = json.Unmarshal(raw, &replies[0])
	}

	if err != nil {
		return nil, fmt.Errorf("evmkit: malformed RPC reply from %s: %w", redactURL(req.Endpoint), ErrUnavailable)
	}

	byID := make(map[uint64]wireResponse, len(replies))
	for _, reply := range replies {
		if _, ok := byID[reply.ID]; ok {
			return nil, fmt.Errorf("evmkit: duplicate RPC response ID: %w", ErrUnavailable)
		}

		byID[reply.ID] = reply
	}

	resp := &Response{
		Endpoint: redactURL(req.Endpoint),
	}

	for _, wire := range wires {
		reply, ok := byID[wire.ID]
		if !ok || reply.Version != "2.0" || reply.Result == nil && reply.Error == nil {
			return nil, fmt.Errorf("evmkit: invalid RPC response: %w", ErrUnavailable)
		}

		item := &Response{
			Endpoint: resp.Endpoint,
			Result:   reply.Result,
		}
		if reply.Error != nil {
			e := reply.Error
			item.Err = &RPCError{
				Code:     e.Code,
				Message:  e.Message,
				Data:     e.Data,
				Method:   wire.Method,
				Endpoint: resp.Endpoint,
				cause:    classify(e),
			}
		}

		if !req.IsBatch() {
			return item, nil
		}

		resp.Batch = append(resp.Batch, item)
	}

	return resp, nil
}

func classify(e *wireError) error {
	msg := strings.ToLower(e.Message)
	switch {
	case strings.Contains(msg, "already known"), strings.Contains(msg, "already imported"):
		return errAlreadyKnown
	case strings.Contains(msg, "nonce too low"), strings.Contains(msg, "nonce is too low"), strings.Contains(msg, "old nonce"):
		return ErrNonceTooLow
	case strings.Contains(msg, "underpriced"), strings.Contains(msg, "fee too low"), strings.Contains(msg, "fee less than block base fee"), strings.Contains(msg, "max fee per gas less"):
		return ErrUnderpriced
	case strings.Contains(msg, "insufficient funds"):
		return ErrInsufficientFunds
	case strings.Contains(msg, "revert"), e.Code == 3:
		return ErrReverted
	case e.Code == 429, e.Code == -32005 && strings.Contains(msg, "rate"), strings.Contains(msg, "rate limit"), strings.Contains(msg, "too many requests"):
		return ErrRateLimited
	case e.Code == -32603, strings.Contains(msg, "timeout"), strings.Contains(msg, "temporarily unavailable"), strings.Contains(msg, "indexing is in progress"):
		return ErrUnavailable
	case strings.Contains(msg, "not found"), strings.Contains(msg, "unknown block"):
		return ErrNotFound
	default:
		return nil
	}
}

const errAlreadyKnown = ErrorCode("transaction already known")

func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(max(d, 0))
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
