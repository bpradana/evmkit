package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = `version: 1
project:
  name: registry
default_network: production
networks:
  production:
    chain_id: 1
    rpc: ["${MISSING_RPC}", "${FALLBACK_RPC:-http://localhost:8545}"]
contracts:
  registry:
    abi: abi/Registry.json
    package: registry
    output: bindings/registry
storage:
  driver: postgres
  dsn: ${MISSING_DSN}
`

func TestLoadAndResolveOnlySelectedSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evmkit.yaml")
	writeConfig(t, path, fixture)
	t.Setenv("MISSING_RPC", "")
	t.Setenv("MISSING_DSN", "")
	t.Setenv("FALLBACK_RPC", "")
	t.Setenv("EVMKIT_CONFIG", path)

	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}

	if got := c.Path(c.Contracts["registry"].Input()); got != filepath.Join(filepath.Dir(path), "abi", "Registry.json") {
		t.Fatal(got)
	}

	_, network, err := c.Network("")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := network.Endpoints(); err == nil || !strings.Contains(err.Error(), "MISSING_RPC") {
		t.Fatalf("expected missing variable, got %v", err)
	}

	t.Setenv("MISSING_RPC", "https://secret:password@rpc.example/provider-token?auth=another")

	endpoints, err := network.Endpoints()
	if err != nil || len(endpoints) != 2 || endpoints[1] != "http://localhost:8545" {
		t.Fatalf("endpoint expansion: %d, %v", len(endpoints), err)
	}

	override, err := network.Endpoints("wss://rpc.example")
	if err != nil || len(override) != 1 {
		t.Fatalf("override: %v", err)
	}

	out, err := json.Marshal(c)
	if err != nil || strings.Contains(string(out), "RPC") || strings.Contains(string(out), "DSN") {
		t.Fatalf("config leaked secrets: %s, %v", out, err)
	}
}

func TestRejectConfigurationErrors(t *testing.T) {
	t.Setenv("EVMKIT_CONFIG", "")

	for _, data := range []string{
		strings.Replace(fixture, "version: 1", "version: 9", 1),
		fixture + "version: 1\n",
		fixture + "extra: true\n",
		fixture + "---\nversion: 1\n",
		strings.Replace(fixture, "chain_id: 1", "chain_id: private-token", 1),
		strings.Replace(fixture, "abi/Registry.json", "../Registry.json", 1),
	} {
		path := filepath.Join(t.TempDir(), "evmkit.yaml")
		writeConfig(t, path, data)

		_, err := Load(path)
		if err == nil || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "private-token") {
			t.Fatalf("unexpected validation result: %v", err)
		}
	}
}

func TestDiscoverStopsAtRepository(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, filepath.Join(dir, "evmkit.yaml"), fixture)
	repo := filepath.Join(dir, "app")

	child := filepath.Join(repo, "cmd", "api")
	if err := os.MkdirAll(child, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EVMKIT_CONFIG", "")
	t.Chdir(child)

	if _, err := Discover(""); !os.IsNotExist(err) {
		t.Fatalf("discovery crossed repository root: %v", err)
	}

	path := filepath.Join(repo, "evmkit.yaml")
	writeConfig(t, path, fixture)

	if got, err := Discover(""); got != path || err != nil {
		t.Fatalf("discover = %s, %v", got, err)
	}
}

func writeConfig(t testing.TB, path, data string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkLoad(b *testing.B) {
	path := filepath.Join(b.TempDir(), "evmkit.yaml")
	writeConfig(b, path, fixture)
	b.ReportAllocs()

	for b.Loop() {
		if _, err := Load(path); err != nil {
			b.Fatal(err)
		}
	}
}
