package evmtest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestSimulatedTransportRoutesCallsAndFaults(t *testing.T) {
	c := New(t)

	alice := c.Account("alice")
	for _, test := range []struct {
		method string
		params []any
		want   string
	}{
		{
			"eth_chainId",
			nil,
			`"0x539"`,
		}, {
			"eth_blockNumber",
			nil,
			`"0x0"`,
		},
		{
			"eth_getTransactionCount",
			[]any{alice.Address(), "pending"},
			`"0x0"`,
		},
		{
			"eth_getCode",
			[]any{alice.Address(), "latest"},
			`"0x"`,
		},
		{
			"eth_getTransactionReceipt",
			[]any{common.Hash{}},
			`null`,
		},
		{
			"eth_getLogs",
			[]any{map[string]string{"fromBlock": "0x0", "toBlock": "0x0"}},
			`[]`,
		},
	} {
		in, err := json.Marshal(map[string]any{"id": 1, "method": test.method, "params": test.params})
		if err != nil {
			t.Fatal(err)
		}

		raw, err := c.Transport().RoundTrip(t.Context(), c.URL(), in)
		if err != nil {
			t.Fatal(err)
		}

		var got response
		if err = json.Unmarshal(raw, &got); err != nil || string(got.Result) != test.want {
			t.Fatalf("%s = %s, %v", test.method, raw, err)
		}
	}

	c.Faults(DropNextBroadcast())

	if _, err := c.Transport().RoundTrip(context.Background(), c.URL(), []byte(`{"id":1,"method":"eth_sendRawTransaction","params":["0x"]}`)); err == nil {
		t.Fatal("scripted transport fault did not fail")
	}
}
