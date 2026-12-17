package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/bpradana/evmkit/deployment"
)

func TestDeploymentsShowWithoutRPC(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "evmkit.yaml")

	config := `version: 1
project:
  name: fixture
default_network: local
networks:
  local:
    chain_id: 1337
    rpc: ["${UNSET_RPC}"]
contracts:
  token:
    abi: Token.json
    package: token
    output: bindings/token
`
	if err := os.WriteFile(project, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	manifest := filepath.Join(dir, "deployments", "local.json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0o700); err != nil {
		t.Fatal(err)
	}

	raw := `{"version":1,"network":"local","chainId":1337,"contracts":{"usdc":{"contract":"token","address":"0x0000000000000000000000000000000000000001"}}}`
	if err := os.WriteFile(manifest, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, expected bytes.Buffer

	cmd := newRootCommand()
	cmd.SetArgs([]string{"--config", project, "deployments", "show", "usdc"})
	cmd.SetOut(&out)

	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	m, err := deployment.Load(manifest)
	if err != nil {
		t.Fatal(err)
	}

	if err := printJSON(&expected, m.Contracts["usdc"]); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(out.Bytes(), expected.Bytes()) {
		t.Fatalf("show = %s, want %s", &out, &expected)
	}
}
