package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratorWritesStableBindingsAndDetectsStaleOutput(t *testing.T) {
	tmp := t.TempDir()
	source := filepath.Join(tmp, "Counter.json")

	const artifactJSON = `{"abi":[{"type":"function","name":"get","inputs":[],"outputs":[{"type":"uint256"}],"stateMutability":"view"}],"bytecode":{"object":"0x60006000f3"}}`
	if err := os.WriteFile(source, []byte(artifactJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(tmp, "out")

	args := []string{"-abi", source, "-pkg", "counter", "-out", dest}
	if err := generate(t.Context(), args); err != nil {
		t.Fatal(err)
	}

	if err := generate(t.Context(), append(args, "-check")); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(dest, "bindings.go")

	data, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(data), "func (r *Reader) Get(") {
		t.Fatalf("generated = %q, %v", data, err)
	}

	if err = os.WriteFile(file, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err = generate(t.Context(), append(args, "-check")); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("check error = %v", err)
	}

	data, err = os.ReadFile(file)
	if err != nil || string(data) != "stale" {
		t.Fatalf("check rewrote existing data: %q, %v", data, err)
	}
}

func TestArtifactRecognizesABIAndBytecodeEncodings(t *testing.T) {
	for _, tc := range []struct {
		source string
		bin    string
	}{
		{
			`[]`,
			"",
		}, {
			`{"abi":[],"bytecode":"0x1234"}`,
			"1234",
		}, {
			`{"abi":[],"bytecode":{"object":"0xabcd"}}`,
			"abcd",
		},
	} {
		abi, bytecode, err := artifact(t.Context(), "X.json", []byte(tc.source))
		if err != nil || abi != "[]" || bytecode != tc.bin {
			t.Fatalf("artifact(%s) = %s, %s, %v", tc.source, abi, bytecode, err)
		}
	}

	if _, _, err := artifact(t.Context(), "X.json", []byte(`{"bytecode":"0x1234"}`)); err == nil {
		t.Fatal("accepted an artifact without an ABI")
	}
}
