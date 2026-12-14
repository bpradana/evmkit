package evmtest

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRecordAndReplayRPCBatchUpdatesIDs(t *testing.T) {
	fake := new(FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_blockNumber").Return("0xa")

	recorder := RecordRPC(fake)

	original := []byte(`[{"jsonrpc":"2.0","id":1,"method":"eth_chainId"},{"jsonrpc":"2.0","id":2,"method":"eth_blockNumber"}]`)
	if _, err := recorder.RoundTrip(t.Context(), "http://mock.invalid", original); err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(recorder.Records())
	if err != nil {
		t.Fatal(err)
	}

	var records []RPCRecord
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}

	replayer := ReplayRPC(records)
	if _, err := replayer.RoundTrip(t.Context(), "", []byte(`{"id":3,"method":"eth_chainId"}`)); err == nil || replayer.Remaining() != 1 {
		t.Fatalf("mismatch = %v, remaining %d", err, replayer.Remaining())
	}

	incoming := []byte(`[{"method":"eth_chainId","id":10,"jsonrpc":"2.0"},{"jsonrpc":"2.0","id":20,"method":"eth_blockNumber"}]`)

	raw, err := replayer.RoundTrip(t.Context(), "", incoming)
	if err != nil || !bytes.Contains(raw, []byte(`"id":20`)) || replayer.Remaining() != 0 {
		t.Fatalf("replay = %s, %v, remaining %d", raw, err, replayer.Remaining())
	}
}
