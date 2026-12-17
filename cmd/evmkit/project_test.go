package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectGenOfflineAndCheck(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "evmkit.yaml")

	const spec = `version: 1
project:
  name: bindings
default_network: production
networks:
  production:
    chain_id: 1
    rpc: ["${PRIVATE_RPC}"]
storage:
  driver: postgres
  dsn: ${PRIVATE_DSN}
contracts:
  registry:
    abi: Registry.json
    package: registry
    output: bindings/registry
`

	writeFixture := func(path, data string) {
		t.Helper()

		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture(configPath, spec)
	writeFixture(filepath.Join(dir, "Registry.json"), `[{"type":"function","name":"owner","stateMutability":"view","inputs":[],"outputs":[{"name":"","type":"address"}]}]`)
	t.Setenv("PRIVATE_RPC", "")
	t.Setenv("PRIVATE_DSN", "")
	t.Setenv("EVMKIT_CONFIG", configPath)

	if err := run(t.Context(), []string{"gen", "registry"}); err != nil {
		t.Fatal(err)
	}

	if err := run(t.Context(), []string{"gen", "--check"}); err != nil {
		t.Fatal(err)
	}

	generated := filepath.Join(dir, "bindings", "registry", "bindings.go")
	writeFixture(generated, "// stale\n")

	if err := run(t.Context(), []string{"gen", "--check"}); err == nil {
		t.Fatal("expected stale binding")
	}

	after, err := os.ReadFile(generated)
	if err != nil || string(after) != "// stale\n" {
		t.Fatalf("check wrote to the output: %v", err)
	}

	var b bytes.Buffer

	cmd := newRootCommand()
	cmd.SetOut(&b)
	cmd.SetArgs([]string{"config", "show", "--network", "production"})

	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !json.Valid(b.Bytes()) || strings.Contains(b.String(), "PRIVATE_") {
		t.Fatalf("unsafe or invalid output %s", b.String())
	}
}

func TestCacheABINeverOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "abi.json")
	if err := cacheABI(path, []byte("[]")); err != nil {
		t.Fatal(err)
	}

	if err := cacheABI(path, []byte("[{}]")); !os.IsExist(err) {
		t.Fatalf("repeated cache write: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil || string(data) != "[]" {
		t.Fatalf("cache overwritten: %v", err)
	}
}
