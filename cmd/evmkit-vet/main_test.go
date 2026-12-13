package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
)

func TestAnalyzersFlagOnlyProblematicUses(t *testing.T) {
	const source = `package evmkit
type Pending struct{}
type Wallet struct{}
type Tx struct{}
type TxOption func()
func (*Wallet) Send(any, Tx, ...TxOption) *Pending { return nil }
func Key(string) TxOption { return nil }
func PrivateKey(string) {}
func MustAddress(string) {}
func run(w *Wallet) {
	MustAddress("0xfail")
	MustAddress("0x0000000000000000000000000000000000000001")
	PrivateKey("1111111111111111111111111111111111111111111111111111111111111111")
	w.Send(nil, Tx{})
	for range 3 {
		_ = w.Send(nil, Tx{})
		_ = w.Send(nil, Tx{}, Key("payment"))
	}
}
`

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "fixture.go", source, parser.AllErrors)
	if err != nil {
		t.Fatal(err)
	}

	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
		Uses:  make(map[*ast.Ident]types.Object),
	}
	config := types.Config{}

	pkg, err := config.Check(evmkitPath, fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		run   func(*analysis.Pass) (any, error)
		count int
		want  string
	}{
		{
			"address",
			checkAddress,
			1,
			"invalid MustAddress",
		}, {
			"key",
			checkKey,
			1,
			"private key literal",
		},
		{
			"discard",
			checkDiscard,
			3,
			"discarded Pending",
		}, {
			"loop",
			checkRetry,
			1,
			"no explicit idempotency key",
		},
		{
			"context",
			checkContext,
			0,
			"",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diagnostics []string

			pass := &analysis.Pass{
				Fset:      fset,
				Files:     []*ast.File{file},
				Pkg:       pkg,
				TypesInfo: info,
				Report: func(d analysis.Diagnostic) {
					diagnostics = append(diagnostics, d.Message)
				},
			}
			if _, err := tc.run(pass); err != nil {
				t.Fatal(err)
			}

			if len(diagnostics) != tc.count {
				t.Fatalf("diagnostics = %v, want %d", diagnostics, tc.count)
			}

			for _, message := range diagnostics {
				if !strings.Contains(message, tc.want) {
					t.Errorf("diagnostic = %q, want %q", message, tc.want)
				}
			}
		})
	}
}

func TestMultilineAnalyzerFlagsStructsAndInlineDeferredBlocks(t *testing.T) {
	const fixture = `package layout
type Pair struct { A, B int }
var pair = Pair{A: 1, B: 2}
var accepted = Pair{
    A: 1,
    B: 2,
}
var values = []int{1, 2}
func cleanup() {
    defer func() { _ = pair }()
    defer func() {
        _ = values
    }()
}
`

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "fixture.go", fixture, parser.AllErrors)
	if err != nil {
		t.Fatal(err)
	}

	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
	}
	config := types.Config{}

	pkg, err := config.Check("layout", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}

	var messages []string

	pass := &analysis.Pass{
		Fset:      fset,
		Files:     []*ast.File{file},
		Pkg:       pkg,
		TypesInfo: info,
		Report: func(d analysis.Diagnostic) {
			messages = append(messages, d.Message)
		},
	}
	if _, err = checkMultiline(pass); err != nil {
		t.Fatal(err)
	}

	if len(messages) != 4 || !strings.Contains(messages[2], "struct literal") || !strings.Contains(messages[3], "block statements") {
		t.Fatalf("layout diagnostics = %v", messages)
	}
}
