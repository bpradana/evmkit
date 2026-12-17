package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/cmd/evmkit/testdata/registry"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestGeneratorWritesStableBindingsAndDetectsStaleOutput(t *testing.T) {
	tmp := t.TempDir()
	source := filepath.Join(tmp, "Counter.json")

	const artifactJSON = `{"abi":[{"type":"function","name":"get","inputs":[],"outputs":[{"type":"uint256"}],"stateMutability":"view"}],"bytecode":{"object":"0x60006000f3"}}`
	if err := os.WriteFile(source, []byte(artifactJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(tmp, "out")

	args := []string{"gen", "--abi", source, "--pkg", "counter", "--out", dest}
	if err := run(t.Context(), args); err != nil {
		t.Fatal(err)
	}

	if err := run(t.Context(), append(args, "--check")); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(dest, "bindings.go")

	data, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(data), "func (r *Binding) Get(") {
		t.Fatalf("generated = %q, %v", data, err)
	}

	if err = os.WriteFile(file, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err = run(t.Context(), append(args, "--check")); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("check error = %v", err)
	}

	data, err = os.ReadFile(file)
	if err != nil || string(data) != "stale" {
		t.Fatalf("check rewrote existing data: %q, %v", data, err)
	}
}

func TestGeneratorWritesAndChecksCompanionTests(t *testing.T) {
	for _, geth := range []bool{false, true} {
		name := "native"
		if geth {
			name = "geth"
		}

		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "Counter.json")
			dest := filepath.Join(dir, "out")

			const abi = `[{"type":"function","name":"increment","inputs":[],"outputs":[],"stateMutability":"nonpayable"}]`
			if err := os.WriteFile(source, []byte(abi), 0o600); err != nil {
				t.Fatal(err)
			}

			args := []string{"gen", "--abi", source, "--pkg", "counter", "--out", dest}
			if geth {
				args = append(args, "--geth")
			}

			if err := run(t.Context(), args); err != nil {
				t.Fatal(err)
			}

			file := filepath.Join(dest, "bindings_test.go")

			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}

			for _, want := range []string{bindingTestHeader, "TestGeneratedBindingABI", `"increment"`, `"d09de08a"`} {
				if !strings.Contains(string(data), want) {
					t.Errorf("generated test is missing %q", want)
				}
			}

			if geth && !strings.Contains(string(data), "CounterMetaData.GetAbi()") {
				t.Fatal("missing check of the geth binding's ABI")
			}

			if err := run(t.Context(), append(args, "--check")); err != nil {
				t.Fatal(err)
			}

			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}

			if err := run(t.Context(), append(args, "--check")); err == nil || !strings.Contains(err.Error(), "bindings_test.go is stale") {
				t.Fatalf("check error for missing generated test = %v", err)
			}

			if err := run(t.Context(), args); err != nil {
				t.Fatal(err)
			}

			regenerated, err := os.ReadFile(file)
			if err != nil || string(regenerated) != string(data) {
				t.Fatalf("regenerated test differs: %v", err)
			}

			const custom = "package counter\n\n// handwritten test\n"
			if err := os.WriteFile(file, []byte(custom), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := run(t.Context(), args); err != nil {
				t.Fatal(err)
			}

			actual, err := os.ReadFile(file)
			if err != nil || string(actual) != custom {
				t.Fatalf("handwritten test changed: %q, %v", actual, err)
			}
		})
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

func TestGenerateDirectoryCarriesNatSpecAndIndexedFilters(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "out")
	dest := filepath.Join(root, "bindings")

	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}

	const artifactJSON = `{
		"abi":[
			{"type":"function","name":"count","stateMutability":"view","inputs":[],"outputs":[{"type":"uint256"}]},
			{"type":"event","name":"Moved","inputs":[{"name":"from","type":"address","indexed":true}]}
		],
		"metadata":{"output":{"userdoc":{"methods":{"count()":{"notice":"Returns the current count."}}}}}
	}`
	for _, name := range []string{"Counter", "Second"} {
		if err := os.WriteFile(filepath.Join(source, name+".json"), []byte(artifactJSON), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(source, "build-info.json"), []byte(`{"input":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	args := []string{"gen", "--dir", source, "--out", dest}
	if err := run(t.Context(), args); err != nil {
		t.Fatal(err)
	}

	for _, pkg := range []string{"counter", "second"} {
		data, err := os.ReadFile(filepath.Join(dest, pkg, "bindings.go"))
		if err != nil {
			t.Fatal(err)
		}

		for _, fragment := range []string{"// Returns the current count.", "MovedFilteredEvents(ctx context.Context, topicFrom []common.Address)"} {
			if !strings.Contains(string(data), fragment) {
				t.Errorf("%s missing %q", pkg, fragment)
			}
		}
	}

	if err := run(t.Context(), append(args, "--check")); err != nil {
		t.Fatal(err)
	}
}

func TestGeneratorRegistryGolden(t *testing.T) {
	dir := filepath.Join("testdata", "registry")

	args := []string{"gen", "--abi", filepath.Join(dir, "Registry.json"), "--pkg", "registry", "--out", dir, "--check"}
	if err := run(t.Context(), args); err != nil {
		t.Fatal(err)
	}
}

func TestGeneratorRegistryTypedRevert(t *testing.T) {
	hash := crypto.Keccak256Hash([]byte("known document"))
	selector := crypto.Keccak256([]byte("HashAlreadyRegistered(bytes32)"))[:4]
	revertData := append(selector, hash[:]...)

	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x539")
	rpc.On("eth_call").Return(common.BytesToHash([]byte{1}).Hex())
	rpc.On("eth_call").Fail(evmtest.RPCFailure{
		Code:    3,
		Message: "execution reverted",
		Data:    fmt.Sprintf("0x%x", revertData),
	})

	ctx := t.Context()

	client, err := evmkit.Dial(ctx, "http://registry.invalid", evmkit.WithTransport(rpc))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	binding := registry.New(client, common.HexToAddress("0x12"))

	exists, err := binding.Exists(ctx, hash)
	if err != nil || !exists {
		t.Fatalf("exists = %t, %v", exists, err)
	}

	wallet := client.WithSigner(evmtest.New(t).Account("alice"))
	pending, err := binding.Register(ctx, wallet, hash, evmkit.Key("document"))

	var duplicate *registry.ErrHashAlreadyRegistered
	if pending != nil || !errors.As(err, &duplicate) || duplicate.Hash != hash {
		t.Fatalf("duplicate = %v, %v", pending, err)
	}
}

func TestGeneratorWatchesArtifactDirectory(t *testing.T) {
	base := t.TempDir()

	input, output := filepath.Join(base, "artifacts"), filepath.Join(base, "bindings")
	if err := os.Mkdir(input, 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(input, "Counter.json")
	write := func(method string) {
		t.Helper()

		data := fmt.Sprintf(`{"abi":[{"type":"function","name":"%s","inputs":[],"outputs":[{"type":"uint256"}],"stateMutability":"view"}]}`, method)

		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	}
	write("before")

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"gen", "--dir", input, "--out", output, "--watch"})
	}()

	waitForMethod := func(method string) {
		t.Helper()

		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case err := <-done:
				t.Fatalf("watch stopped before writing %s: %v", method, err)
			case <-ctx.Done():
				t.Fatalf("wait for %s: %v", method, ctx.Err())
			case <-ticker.C:
				generated, err := os.ReadFile(filepath.Join(output, "counter", "bindings.go"))
				if err == nil && strings.Contains(string(generated), "func (r *Binding) "+method+"(") {
					return
				}
			}
		}
	}

	waitForMethod("Before")
	write("after")
	waitForMethod("After")
	cancel()

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
