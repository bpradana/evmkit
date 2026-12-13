package evmkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	gethrpc "github.com/ethereum/go-ethereum/rpc"
)

type headerKey struct{}
type httpFailure struct {
	status     int
	retryAfter time.Duration
}

func (e *httpFailure) Error() string {
	return fmt.Sprintf("RPC HTTP status %d", e.status)
}

type defaultTransport struct {
	http *http.Client
	mu   sync.Mutex
	ws   map[string]*gethrpc.Client
}

func (t *defaultTransport) RoundTrip(ctx context.Context, endpoint string, body []byte) ([]byte, error) {
	header, _ := ctx.Value(headerKey{}).(http.Header)
	if header == nil {
		header = make(http.Header)
	}

	if strings.HasPrefix(endpoint, "ws") {
		return t.websocket(ctx, endpoint, header, body)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header = header.Clone()
	req.Header.Set("Content-Type", "application/json")

	resp, err := t.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		d := time.Duration(0)

		retry := resp.Header.Get("Retry-After")
		if seconds, err := strconv.ParseUint(retry, 10, 32); err == nil {
			d = time.Duration(seconds) * time.Second
		} else if at, err := http.ParseTime(retry); err == nil {
			d = max(0, time.Until(at))
		}

		return nil, &httpFailure{
			resp.StatusCode,
			d,
		}
	}

	const limit = 64 << 20

	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if len(raw) > limit {
		return nil, errors.New("RPC response exceeds 64 MiB")
	}

	return raw, err
}

func (t *defaultTransport) socket(ctx context.Context, endpoint string, header http.Header) (*gethrpc.Client, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	c := t.ws[endpoint]
	if c != nil {
		return c, nil
	}

	c, err := gethrpc.DialOptions(ctx, endpoint, gethrpc.WithHeaders(header))
	if err == nil {
		t.ws[endpoint] = c
	}

	return c, err
}

func (t *defaultTransport) websocket(ctx context.Context, endpoint string, header http.Header, body []byte) ([]byte, error) {
	c, err := t.socket(ctx, endpoint, header)
	if err != nil {
		return nil, err
	}

	batch := len(body) > 0 && body[0] == '['

	var calls []wireRequest
	if batch {
		err = json.Unmarshal(body, &calls)
	} else {
		calls = make([]wireRequest, 1)
		err = json.Unmarshal(body, &calls[0])
	}

	if err != nil {
		return nil, err
	}

	results := make([]wireResponse, len(calls))

	elements := make([]gethrpc.BatchElem, len(calls))
	for i, r := range calls {
		results[i] = wireResponse{
			Version: "2.0",
			ID:      r.ID,
		}
		elements[i] = gethrpc.BatchElem{
			Method: r.Method,
			Args:   r.Params,
			Result: &results[i].Result,
		}
	}

	if batch {
		if err = c.BatchCallContext(ctx, elements); err != nil {
			return nil, err
		}
	} else {
		r := elements[0]
		elements[0].Error = c.CallContext(ctx, r.Result, r.Method, r.Args...)
	}

	for i, elem := range elements {
		if elem.Error == nil {
			continue
		}

		var rpcErr gethrpc.Error
		if !errors.As(elem.Error, &rpcErr) {
			return nil, elem.Error
		}

		e := &wireError{
			Code:    rpcErr.ErrorCode(),
			Message: rpcErr.Error(),
		}

		var data gethrpc.DataError
		if errors.As(elem.Error, &data) {
			e.Data, _ = json.Marshal(data.ErrorData())
		}

		results[i].Error = e
	}

	if batch {
		return json.Marshal(results)
	}

	return json.Marshal(results[0])
}

func (t *defaultTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	for _, c := range t.ws {
		c.Close()
	}

	t.http.CloseIdleConnections()

	return nil
}
