package main

import (
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestNativeGeneratorOverloadsEventsAndTypedErrors(t *testing.T) {
	const source = `[
	{"type":"function","name":"transfer","inputs":[{"name":"to","type":"address"}],"outputs":[]},
	{"type":"function","name":"transfer","inputs":[{"name":"to","type":"address"},{"name":"memo","type":"bytes"}],"outputs":[]},
	{"type":"function","name":"balances","inputs":[],"outputs":[{"name":"balance","type":"uint256"},{"name":"count","type":"uint64"}],"stateMutability":"view"},
	{"type":"event","name":"Moved","inputs":[{"type":"address","name":"from","indexed":true},{"type":"uint256","name":"amount","indexed":false}]},
	{"type":"error","name":"Denied","inputs":[{"type":"address","name":"owner"}]}
	]`

	got, err := nativeBinding("fixtures", source, "60006000f3")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = parser.ParseFile(token.NewFileSet(), "bindings.go", got, parser.AllErrors); err != nil {
		t.Fatal(err)
	}

	for _, fragment := range []string{"type Binding struct", "WatchMoved", "TransferWithAddressAndBytes", "BalancesResult", "MovedEvents", "RegisterError[ErrDenied]", "func Deploy("} {
		if !strings.Contains(got, fragment) {
			t.Errorf("missing generated fragment %q", fragment)
		}
	}

	again, err := nativeBinding("fixtures", source, "60006000f3")
	if err != nil || again != got {
		t.Fatalf("generation is unstable: %v", err)
	}
}

func TestNativeGeneratorSelectsImportsForRenderedTypes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		abi      string
		bytecode string
		imports  []string
		want     string
	}{
		{
			name: "empty",
			abi:  `[]`,
			want: "type Binding struct",
		},
		{
			name:    "payable",
			abi:     `["function deposit() payable"]`,
			imports: []string{"context", "math/big"},
			want:    "value *big.Int",
		},
		{
			name:    "static event with dynamic indexed field",
			abi:     `[{"type":"event","name":"Tagged","inputs":[{"name":"label","type":"string","indexed":true}]}]`,
			imports: []string{"context"},
			want:    "Label common.Hash",
		},
		{
			name:    "error",
			abi:     `[{"type":"error","name":"TooLarge","inputs":[{"name":"value","type":"uint256"}]}]`,
			imports: []string{"math/big"},
			want:    "Value *big.Int",
		},
		{
			name:     "constructor with tuple array",
			abi:      `[{"type":"constructor","inputs":[{"name":"items","type":"tuple[]","components":[{"name":"amount","type":"uint256"}]}]}]`,
			bytecode: "60006000f3",
			imports:  []string{"context", "math/big", "github.com/ethereum/go-ethereum/crypto"},
			want:     "items []struct",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			generated, err := nativeBinding("testbinding", tc.abi, tc.bytecode)
			if err != nil {
				t.Fatal(err)
			}

			file, err := parser.ParseFile(token.NewFileSet(), "bindings.go", generated, parser.AllErrors)
			if err != nil {
				t.Fatal(err)
			}

			var actual []string

			for _, imp := range file.Imports {
				name, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatal(err)
				}

				switch name {
				case "context", "math/big", "github.com/ethereum/go-ethereum/crypto":
					actual = append(actual, name)
				}
			}

			slices.Sort(actual)
			slices.Sort(tc.imports)

			if !slices.Equal(actual, tc.imports) {
				t.Errorf("conditional imports = %v, want %v", actual, tc.imports)
			}

			if !strings.Contains(generated, tc.want) {
				t.Errorf("missing generated code %q", tc.want)
			}
		})
	}
}

func TestNativeGeneratorPreservesABIInputNames(t *testing.T) {
	const source = `[
		{
			"type": "function",
			"name": "recordNotificationFailure",
			"stateMutability": "nonpayable",
			"inputs": [
				{"name":"deliveryId","type":"bytes32"},
				{"name":"evidenceHash","type":"bytes32"},
				{"name":"occurredAt","type":"uint64"},
				{"name":"terminal","type":"bool"}
			],
			"outputs": []
		}
	]`

	got, err := nativeBinding("erds", source, "")
	if err != nil {
		t.Fatal(err)
	}

	signature := "RecordNotificationFailure(ctx context.Context, wallet *evmkit.Wallet, deliveryId [32]uint8, evidenceHash [32]uint8, occurredAt uint64, terminal bool, opts ...evmkit.TxOption)"
	if strings.Count(got, signature) != 1 {
		t.Fatalf("expected ABI names in the generated binding:\n%s", got)
	}

	if !strings.Contains(got, `"recordNotificationFailure", []any{deliveryId, evidenceHash, occurredAt, terminal}, opts...`) {
		t.Fatal("generated write must keep argument names in ABI order")
	}
}

func TestNativeGeneratorResolvesInputNameConflicts(t *testing.T) {
	const source = `[
		{"type":"constructor","inputs":[{"name":"wallet","type":"address"},{"name":"pending","type":"bool"}]},
		{
			"type":"function",
			"name":"read",
			"stateMutability":"view",
			"inputs":[
				{"name":"context","type":"bool"},
				{"name":"at","type":"uint64"},
				{"name":"block","type":"uint64"},
				{"name":"uint8","type":"uint64"}
			],
			"outputs":[{"name":"","type":"uint8"}]
		},
		{
			"type":"function",
			"name":"pay",
			"stateMutability":"payable",
			"inputs":[
				{"name":"","type":"uint64"},
				{"name":"arg0","type":"uint64"},
				{"name":"value","type":"uint64"},
				{"name":"opts","type":"uint64"},
				{"name":"type","type":"uint64"},
				{"name":"same","type":"uint64"},
				{"name":"same","type":"uint64"},
				{"name":"same2","type":"uint64"},
				{"name":"_","type":"uint64"},
				{"name":"bad-name","type":"uint64"}
			],
			"outputs":[]
		}
	]`

	got, err := nativeBinding("fixtures", source, "60006000f3")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"Deploy(ctx context.Context, wallet *evmkit.Wallet, wallet2 common.Address, pending2 bool, opts ...evmkit.TxOption)",
		"Read(ctx context.Context, context bool, at2 uint64, block2 uint64, uint82 uint64, at ...evmkit.BlockRef)",
		"Pay(ctx context.Context, wallet *evmkit.Wallet, arg02 uint64, arg0 uint64, value2 uint64, opts2 uint64, arg4 uint64, same uint64, same3 uint64, same2 uint64, arg8 uint64, arg9 uint64, value *big.Int, opts ...evmkit.TxOption)",
		"[]any{arg02, arg0, value2, opts2, arg4, same, same3, same2, arg8, arg9}",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing generated fragment %q", want)
		}
	}
}
