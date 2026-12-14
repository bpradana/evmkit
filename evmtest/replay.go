package evmtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/bpradana/evmkit"
)

// RPCRecord stores one successful transport exchange, including JSON-RPC
// errors returned by the server. The endpoint URL is excluded.
type RPCRecord struct {
	Request  json.RawMessage `json:"request"`
	Response json.RawMessage `json:"response"`
}

// RPCRecorder collects exchanges that can be replayed without a node.
type RPCRecorder struct {
	mu      sync.Mutex
	next    evmkit.Transport
	records []RPCRecord
}

// RecordRPC wraps a transport. With a nil transport the recorder uses HTTP.
// Make requests serially when capturing an exchange sequence for replay.
func RecordRPC(next evmkit.Transport) *RPCRecorder {
	if next == nil {
		next = captureHTTP{}
	}

	return &RPCRecorder{
		next: next,
	}
}

// RoundTrip sends an exchange and records valid JSON responses.
func (r *RPCRecorder) RoundTrip(ctx context.Context, endpoint string, body []byte) ([]byte, error) {
	raw, err := r.next.RoundTrip(ctx, endpoint, body)
	if err != nil {
		return nil, err
	}

	if json.Valid(body) && json.Valid(raw) {
		r.mu.Lock()
		r.records = append(r.records, RPCRecord{
			Request:  bytes.Clone(body),
			Response: bytes.Clone(raw),
		})
		r.mu.Unlock()
	}

	return raw, nil
}

// Records returns a snapshot of captured request and response bodies.
func (r *RPCRecorder) Records() []RPCRecord {
	r.mu.Lock()
	defer r.mu.Unlock()

	return cloneRecords(r.records)
}

// Close closes the wrapped transport.
func (r *RPCRecorder) Close() error {
	return r.next.Close()
}

// RPCReplay replays recorded exchanges in order with fresh request IDs.
type RPCReplay struct {
	mu      sync.Mutex
	records []RPCRecord
	index   int
}

// ReplayRPC creates a transport that matches requests against the recording.
func ReplayRPC(records []RPCRecord) *RPCReplay {
	return &RPCReplay{
		records: cloneRecords(records),
	}
}

// Remaining returns the number of exchanges left in the recording.
func (r *RPCReplay) Remaining() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.records) - r.index
}

// RoundTrip matches the next exchange by method, parameters, and batch order.
func (r *RPCReplay) RoundTrip(ctx context.Context, _ string, body []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.index == len(r.records) {
		return nil, errors.New("evmtest: RPC recording exhausted")
	}

	output, err := replayExchange(r.records[r.index], body)
	if err != nil {
		return nil, fmt.Errorf("evmtest: RPC exchange %d: %w", r.index+1, err)
	}

	r.index++

	return output, nil
}

// Close releases no resources.
func (r *RPCReplay) Close() error {
	return nil
}

func replayExchange(record RPCRecord, body []byte) ([]byte, error) {
	sent, sentBatch, err := rpcMessages(body)
	if err != nil {
		return nil, err
	}

	expected, expectedBatch, err := rpcMessages(record.Request)
	if err != nil {
		return nil, err
	}

	replies, replyBatch, err := rpcMessages(record.Response)
	if err != nil {
		return nil, err
	}

	if sentBatch != expectedBatch || sentBatch != replyBatch || len(sent) != len(expected) || len(sent) != len(replies) {
		return nil, errors.New("request or response batch shape differs")
	}

	ids := make(map[string]any, len(sent))
	for i, want := range expected {
		actual := sent[i]
		ids[fmt.Sprint(want["id"])] = actual["id"]

		delete(want, "id")
		delete(actual, "id")

		wantJSON, _ := json.Marshal(want)

		gotJSON, _ := json.Marshal(actual)
		if !bytes.Equal(wantJSON, gotJSON) {
			return nil, fmt.Errorf("request %d differs (expected method %v)", i+1, want["method"])
		}
	}

	for _, reply := range replies {
		id, ok := ids[fmt.Sprint(reply["id"])]
		if !ok {
			return nil, errors.New("response contains an unknown request ID")
		}

		reply["id"] = id
	}

	if sentBatch {
		return json.Marshal(replies)
	}

	return json.Marshal(replies[0])
}

func rpcMessages(raw []byte) ([]map[string]any, bool, error) {
	batch := bytes.HasPrefix(bytes.TrimSpace(raw), []byte("["))
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	if batch {
		var messages []map[string]any

		err := decoder.Decode(&messages)

		return messages, true, err
	}

	var message map[string]any

	err := decoder.Decode(&message)

	return []map[string]any{message}, false, err
}

func cloneRecords(records []RPCRecord) []RPCRecord {
	result := make([]RPCRecord, len(records))
	for i, record := range records {
		result[i] = RPCRecord{
			Request:  bytes.Clone(record.Request),
			Response: bytes.Clone(record.Response),
		}
	}

	return result
}

type captureHTTP struct{}

func (captureHTTP) RoundTrip(ctx context.Context, endpoint string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	request.Header.Set("Content-Type", "application/json")

	result, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = result.Body.Close()
	}()

	if result.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("evmtest: RPC returned HTTP %d", result.StatusCode)
	}

	const limit = 32 << 20

	raw, err := io.ReadAll(io.LimitReader(result.Body, limit+1))
	if err != nil {
		return nil, err
	}

	if len(raw) > limit {
		return nil, errors.New("evmtest: RPC recording response exceeds 32 MiB")
	}

	return raw, nil
}

func (captureHTTP) Close() error {
	return nil
}
