package main

import (
	"go/parser"
	"go/token"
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
