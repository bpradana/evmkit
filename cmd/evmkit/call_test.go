package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestSelectorAndABICommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token.json")

	const source = `[{"type":"function","name":"transfer","inputs":[{"type":"address"},{"type":"uint256"}],"outputs":[{"type":"bool"}]},{"type":"error","name":"Denied","inputs":[{"type":"address"}]}]`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	errorSelector := hexutil.Encode(crypto.Keccak256([]byte("Denied(address)"))[:4])
	for _, tc := range []struct {
		args []string
		want string
	}{
		{
			args: []string{"selector", "transfer(address,uint256)"},
			want: "0xa9059cbb",
		},
		{
			args: []string{"abi", "encode", "--abi", path, "transfer", "0x0000000000000000000000000000000000000001", "0x2a"},
			want: "0xa9059cbb" + strings.Repeat("0", 63) + "1" + strings.Repeat("0", 62) + "2a",
		},
		{
			args: []string{"abi", "decode", "--abi", path, "transfer", "0x" + strings.Repeat("0", 63) + "1"},
			want: "[true]",
		},
		{
			args: []string{"abi", "revert", "--abi", path, errorSelector + strings.Repeat("0", 63) + "1"},
			want: "Denied(address)",
		},
	} {
		cmd := newRootCommand()

		var output bytes.Buffer

		cmd.SetOut(&output)
		cmd.SetArgs(tc.args)

		if err := cmd.ExecuteContext(t.Context()); err != nil || !strings.Contains(output.String(), tc.want) {
			t.Fatalf("%v => %q, %v; want %q", tc.args, output.String(), err, tc.want)
		}
	}
}

func TestRPCReadCommands(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback unavailable: %v", err)
	}

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var payload struct {
			ID     json.RawMessage
			Method string
			Params []json.RawMessage
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}

		var result string

		switch payload.Method {
		case "eth_chainId":
			result = "0x1"
		case "eth_getBalance":
			result = "0x2a"
		case "eth_call":
			result = "0x" + strings.Repeat("0", 63) + "1"
		default:
			t.Errorf("unexpected method %s", payload.Method)
		}

		if len(payload.Params) > 0 && string(payload.Params[1]) != `"0xc"` {
			t.Errorf("expected block 12, got %s", payload.Params[1])
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      payload.ID,
			"result":  result,
		})
	}))
	srv.Listener = listener

	srv.Start()
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "abi.json")
	if err := os.WriteFile(path, []byte(`["function ready() view returns (bool)"]`), 0o600); err != nil {
		t.Fatal(err)
	}

	const address = "0x0000000000000000000000000000000000000001"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{
			args: []string{"balance", address},
			want: "42",
		},
		{
			args: []string{"call", address, "ready", "--abi", path},
			want: "[true]",
		},
	} {
		cmd := newRootCommand()

		var out bytes.Buffer

		cmd.SetOut(&out)
		cmd.SetArgs(append(tc.args, "--rpc", srv.URL, "--block", "12"))

		if err := cmd.ExecuteContext(t.Context()); err != nil || strings.TrimSpace(out.String()) != tc.want {
			t.Fatalf("%v => %q, %v; want %q", tc.args, out.String(), err, tc.want)
		}
	}
}
