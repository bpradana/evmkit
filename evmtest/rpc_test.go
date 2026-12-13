package evmtest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestFakeRPCRecordsScriptedBatch(t *testing.T) {
	f := new(FakeRPC)
	f.On("eth_chainId").Return("0x1")
	f.On("eth_chainId").Fail(RPCFailure{
		Code:    99,
		Message: "changed",
		Data:    "0x01",
	})

	body := []byte(`[{"id":1,"method":"eth_chainId","params":[]},{"id":2,"method":"eth_chainId","params":[]},{"id":3,"method":"unscripted","params":[true]}]`)
	raw, err := f.RoundTrip(t.Context(), "http://mock.invalid", body)

	var replies []response

	if err != nil {
		t.Fatal(err)
	}

	if err = json.Unmarshal(raw, &replies); err != nil {
		t.Fatal(err)
	}

	if string(replies[0].Result) != `"0x1"` || replies[1].Error.Code != 99 || replies[2].Error.Code != -32601 {
		t.Fatalf("replies = %s", raw)
	}

	requests := f.Requests()
	if len(requests) != 3 || requests[2].Method != "unscripted" || string(requests[2].Params[0]) != "true" {
		t.Fatalf("requests = %+v", requests)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err = f.RoundTrip(ctx, "", body); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request = %v", err)
	}

	if _, err = f.RoundTrip(t.Context(), "", []byte("invalid json")); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}
