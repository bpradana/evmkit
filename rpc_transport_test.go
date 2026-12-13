package evmkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gethrpc "github.com/ethereum/go-ethereum/rpc"
)

type httpRoundTripFunc func(*http.Request) (*http.Response, error)

func (f httpRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestHTTPTransportHeadersAndRetryAfter(t *testing.T) {
	transport := &defaultTransport{
		http: &http.Client{
			Transport: httpRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-Provider") != "evmkit" {
					t.Errorf("request = %+v", r)
				}

				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != "request" {
					t.Errorf("body = %q, %v", body, err)
				}

				_ = r.Body.Close()

				return &http.Response{
					StatusCode: 429,
					Header: http.Header{
						"Retry-After": {
							"2",
						},
					},
					Body: io.NopCloser(strings.NewReader("")),
				}, nil
			}),
		},
	}
	ctx := context.WithValue(t.Context(), headerKey{}, http.Header{
		"X-Provider": {
			"evmkit",
		},
	})
	_, err := transport.RoundTrip(ctx, "http://mock.invalid", []byte("request"))

	var status *httpFailure
	if !errors.As(err, &status) || status.status != 429 || status.retryAfter != 2*time.Second {
		t.Fatalf("transport error = %+v", err)
	}

	if err := transport.Close(); err != nil {
		t.Fatal(err)
	}
}

type TestSocketService struct{}

func (*TestSocketService) Echo(value string) (string, error) {
	if value == "fail" {
		return "", fmt.Errorf("simulated failure")
	}

	return value, nil
}

func TestWebSocketTransportTranslatesSingleAndBatchResponses(t *testing.T) {
	server := gethrpc.NewServer()
	t.Cleanup(server.Stop)

	if err := server.RegisterName("test", new(TestSocketService)); err != nil {
		t.Fatal(err)
	}

	const url = "ws://mock.invalid"

	client := gethrpc.DialInProc(server)
	tr := &defaultTransport{
		http: &http.Client{},
		ws:   map[string]*gethrpc.Client{url: client},
	}

	t.Cleanup(func() {
		_ = tr.Close()
	})

	body := []byte(`[{"jsonrpc":"2.0","id":10,"method":"test_echo","params":["good"]},{"jsonrpc":"2.0","id":11,"method":"test_echo","params":["fail"]}]`)

	raw, err := tr.websocket(t.Context(), url, http.Header{}, body)
	if err != nil {
		t.Fatal(err)
	}

	var replies []wireResponse
	if err = json.Unmarshal(raw, &replies); err != nil {
		t.Fatal(err)
	}

	if len(replies) != 2 || replies[0].ID != 10 || string(replies[0].Result) != `"good"` || replies[1].ID != 11 || replies[1].Error == nil {
		t.Fatalf("responses = %s", raw)
	}

	raw, err = tr.websocket(t.Context(), url, http.Header{}, []byte(`{"jsonrpc":"2.0","id":12,"method":"test_echo","params":["second"]}`))
	if err != nil || !strings.Contains(string(raw), `"id":12`) {
		t.Fatalf("single = %s, %v", raw, err)
	}
}
