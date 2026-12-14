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

	for _, fragment := range []string{"type ReaderAPI interface", "type WriterAPI interface", "TransferWithAddressAndBytes", "BalancesResult", "MovedEvents", "RegisterError[ErrDenied]", "func Deploy("} {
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
			want: "type ReaderAPI interface",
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
			want:     "arg0 []struct",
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
