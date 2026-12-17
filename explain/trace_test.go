package explain

import (
	"encoding/json"
	"testing"
)

func TestTraceDiscardsProviderAnnotations(t *testing.T) {
	raw := json.RawMessage(`{"type":"CALL","call":{"signature":"fabricated()"},"revert":{"signature":"fabricated()"},"calls":[{"type":"STATICCALL"}]}`)
	result := Result{}
	budget := 2

	frame, err := result.decodeFrame(t.Context(), raw, Options{}, nil, 0, &budget)
	if err != nil || frame.Call != nil || frame.Revert != nil || len(frame.Calls) != 1 || budget != 0 {
		t.Fatalf("decode = %+v, budget %d, error %v", frame, budget, err)
	}

	budget = 1
	if _, err := result.decodeFrame(t.Context(), raw, Options{}, nil, 0, &budget); err == nil {
		t.Fatal("accepted a trace exceeding the frame budget")
	}
}
