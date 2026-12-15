// Command evmkit-vet checks transaction handling and address literals.
package main

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"github.com/bpradana/evmkit"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/unitchecker"
)

const evmkitPath = "github.com/bpradana/evmkit"

func main() {
	settlement := &analysis.Analyzer{
		Name: "settlement",
		Doc:  "check explicit confirmation policies and discarded settlement tracking",
		Run:  checkSettlement,
	}
	settlement.Flags.BoolVar(&requireWaitPolicy, "require-wait-policy", false, "Require an explicit policy on calls to Pending.Wait")
	settlement.Flags.BoolVar(&requirePendingTracking, "require-tracking", false, "Report Pending values used only to inspect immediate errors")

	unitchecker.Main(
		settlement,
		&analysis.Analyzer{
			Name: "multiline",
			Doc:  "require multiline struct fields and nonempty blocks",
			Run:  checkMultiline,
		},
		&analysis.Analyzer{
			Name: "badaddress",
			Doc:  "check evmkit.MustAddress literals",
			Run:  checkAddress,
		},
		&analysis.Analyzer{
			Name: "hardcodedkey",
			Doc:  "check private key literals",
			Run:  checkKey,
		},
		&analysis.Analyzer{
			Name: "unusedpending",
			Doc:  "check directly discarded evmkit pending results",
			Run:  checkDiscard,
		},
		&analysis.Analyzer{
			Name: "sendwithoutkey",
			Doc:  "check wallet sends directly inside loops",
			Run:  checkRetry,
		},
		&analysis.Analyzer{
			Name: "nocontext",
			Doc:  "check unbounded waits and unkeyed sends inside HTTP handlers",
			Run:  checkContext,
		},
		&analysis.Analyzer{
			Name: "floatingamount",
			Doc:  "check explicit float-to-integer conversions used to construct big integers",
			Run:  checkFloatAmount,
		},
	)
}

func calls(pass *analysis.Pass, fn func(*ast.CallExpr, *types.Func)) {
	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok {
				if function := target(pass, call); function != nil {
					fn(call, function)
				}
			}

			return true
		})
	}
}

func target(pass *analysis.Pass, call *ast.CallExpr) *types.Func {
	var object types.Object

	switch expr := call.Fun.(type) {
	case *ast.SelectorExpr:
		object = pass.TypesInfo.Uses[expr.Sel]
	case *ast.Ident:
		object = pass.TypesInfo.Uses[expr]
	}

	fn, _ := object.(*types.Func)

	return fn
}

func belongs(fn *types.Func, pkg, name string) bool {
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == pkg && fn.Name() == name
}

func stringValue(pass *analysis.Pass, expr ast.Expr) (string, bool) {
	value := pass.TypesInfo.Types[expr].Value
	if value == nil || value.Kind() != constant.String {
		return "", false
	}

	return constant.StringVal(value), true
}

func checkAddress(pass *analysis.Pass) (any, error) {
	calls(pass, func(call *ast.CallExpr, fn *types.Func) {
		if !belongs(fn, evmkitPath, "MustAddress") || len(call.Args) != 1 {
			return
		}

		if s, ok := stringValue(pass, call.Args[0]); ok {
			if _, err := evmkit.ParseAddress(s); err != nil {
				pass.Reportf(call.Args[0].Pos(), "invalid MustAddress value: %v", err)
			}
		}
	})

	return nil, nil
}

func checkKey(pass *analysis.Pass) (any, error) {
	calls(pass, func(call *ast.CallExpr, fn *types.Func) {
		if !belongs(fn, evmkitPath, "PrivateKey") || len(call.Args) != 1 {
			return
		}

		if s, ok := stringValue(pass, call.Args[0]); ok && len(strings.TrimPrefix(s, "0x")) == 64 {
			pass.Reportf(call.Args[0].Pos(), "private key literal; load it from an environment variable or a signer")
		}
	})

	return nil, nil
}

func pendingResult(pass *analysis.Pass, expr ast.Expr) bool {
	t := pass.TypesInfo.TypeOf(expr)
	if results, ok := t.(*types.Tuple); ok && results.Len() > 0 {
		t = results.At(0).Type()
	}

	return t != nil && t.String() == "*"+evmkitPath+".Pending"
}

func checkDiscard(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			switch stmt := node.(type) {
			case *ast.ExprStmt:
				if pendingResult(pass, stmt.X) {
					pass.Reportf(stmt.Pos(), "discarded Pending; check Err, Hash, or Wait")
				}
			case *ast.AssignStmt:
				if len(stmt.Lhs) != len(stmt.Rhs) {
					if len(stmt.Rhs) == 1 && pendingResult(pass, stmt.Rhs[0]) {
						if id, ok := stmt.Lhs[0].(*ast.Ident); ok && id.Name == "_" {
							pass.Reportf(id.Pos(), "discarded Pending; check Err, Hash, or Wait")
						}
					}

					break
				}

				for i, expr := range stmt.Lhs {
					if id, ok := expr.(*ast.Ident); ok && id.Name == "_" && pendingResult(pass, stmt.Rhs[i]) {
						pass.Reportf(id.Pos(), "discarded Pending; check Err, Hash, or Wait")
					}
				}
			}

			return true
		})
	}

	return nil, nil
}

func checkRetry(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			var body *ast.BlockStmt

			switch n := node.(type) {
			case *ast.ForStmt:
				body = n.Body
			case *ast.RangeStmt:
				body = n.Body
			default:
				return true
			}

			if body == nil {
				return true
			}

			ast.Inspect(body, func(n ast.Node) bool {
				switch n.(type) {
				case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit:
					return false
				}

				call, ok := n.(*ast.CallExpr)
				if ok && sendNeedsKey(pass, call) {
					pass.Reportf(call.Pos(), "Send in a loop has no explicit idempotency key")
				}

				return true
			})

			return true
		})
	}

	return nil, nil
}

func sendNeedsKey(pass *analysis.Pass, call *ast.CallExpr) bool {
	fn := target(pass, call)
	if (!belongs(fn, evmkitPath, "Send") && !belongs(fn, evmkitPath, "SendAndWait")) || call.Ellipsis.IsValid() {
		return false
	}

	for _, arg := range call.Args {
		option, ok := arg.(*ast.CallExpr)
		if ok && belongs(target(pass, option), evmkitPath, "Key") {
			return false
		}

		// An option forwarded via a variable can contain a key.
		if typ := pass.TypesInfo.TypeOf(arg); typ != nil && typ.String() == evmkitPath+".TxOption" && !ok {
			return false
		}
	}

	return true
}

func checkFloatAmount(pass *analysis.Pass) (any, error) {
	calls(pass, func(call *ast.CallExpr, function *types.Func) {
		if !belongs(function, "math/big", "NewInt") && !belongs(function, "math/big", "SetInt64") && !belongs(function, "math/big", "SetUint64") {
			return
		}

		if len(call.Args) != 1 {
			return
		}

		conversion, ok := ast.Unparen(call.Args[0]).(*ast.CallExpr)
		if !ok || len(conversion.Args) != 1 || !pass.TypesInfo.Types[conversion.Fun].IsType() {
			return
		}

		arg := pass.TypesInfo.TypeOf(conversion.Args[0])
		if arg == nil {
			return
		}

		basic, ok := arg.Underlying().(*types.Basic)
		if ok && basic.Info()&types.IsFloat != 0 {
			pass.Reportf(conversion.Pos(), "converting a float to a big integer amount loses precision; parse decimal text with units.Parse")
		}
	})

	return nil, nil
}

func checkContext(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			var (
				body   *ast.BlockStmt
				params *ast.FieldList
			)

			switch f := node.(type) {
			case *ast.FuncDecl:
				body, params = f.Body, f.Type.Params
			case *ast.FuncLit:
				body, params = f.Body, f.Type.Params
			default:
				return true
			}

			handler := false

			for _, param := range params.List {
				if t := pass.TypesInfo.TypeOf(param.Type); t != nil && t.String() == "*net/http.Request" {
					handler = true
				}
			}

			if !handler || body == nil {
				return true
			}

			ast.Inspect(body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}

				if sendNeedsKey(pass, call) {
					pass.Reportf(call.Pos(), "Send in an HTTP handler has no explicit idempotency key")
				}

				if !belongs(target(pass, call), evmkitPath, "Wait") || len(call.Args) == 0 {
					return true
				}

				if argument, ok := call.Args[0].(*ast.CallExpr); ok && belongs(target(pass, argument), "context", "Background") {
					pass.Reportf(argument.Pos(), "pass the HTTP request context or a bounded child context to Wait")
				}

				return true
			})

			return true
		})
	}

	return nil, nil
}

var requireWaitPolicy, requirePendingTracking bool

func checkSettlement(pass *analysis.Pass) (any, error) {
	if requireWaitPolicy {
		calls(pass, func(call *ast.CallExpr, fn *types.Func) {
			if belongs(fn, evmkitPath, "Wait") && needsWaitPolicy(pass, call) {
				pass.Reportf(call.Pos(), "Wait uses the chain default; explicitly pass Confirmations or UntilFinalized where settlement policy is required")
			}
		})
	}

	if !requirePendingTracking {
		return nil, nil
	}

	inspected := make(map[types.Object]*ast.CallExpr)
	uses := make(map[types.Object]int)

	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			if ident, ok := node.(*ast.Ident); ok {
				uses[pass.TypesInfo.Uses[ident]]++
			}

			call, ok := node.(*ast.CallExpr)
			if !ok || !belongs(target(pass, call), evmkitPath, "Err") {
				return true
			}

			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}

			switch receiver := ast.Unparen(selector.X).(type) {
			case *ast.CallExpr:
				if belongs(target(pass, receiver), evmkitPath, "Send") {
					pass.Reportf(call.Pos(), "Send result used only for Err; retain the Pending to wait or recover the operation")
				}
			case *ast.Ident:
				inspected[pass.TypesInfo.Uses[receiver]] = call
			}

			return true
		})
	}

	for object, call := range inspected {
		if object != nil && uses[object] == 1 {
			pass.Reportf(call.Pos(), "Pending used only for Err; wait or retain its hash or operation key")
		}
	}

	return nil, nil
}

func needsWaitPolicy(pass *analysis.Pass, call *ast.CallExpr) bool {
	if len(call.Args) == 0 || call.Ellipsis.IsValid() {
		return false
	}

	for _, arg := range call.Args[1:] {
		option, ok := ast.Unparen(arg).(*ast.CallExpr)
		if !ok {
			return false
		}

		fn := target(pass, option)
		if !belongs(fn, evmkitPath, "AutoSpeedUp") {
			return false
		}
	}

	return true
}

func checkMultiline(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BlockStmt:
				positions := make([]lineSpan, len(n.List))
				for i, stmt := range n.List {
					positions[i] = lineSpan{
						stmt.Pos(),
						stmt.End(),
					}
				}

				if sharesLine(pass.Fset, n.Lbrace, n.Rbrace, positions) {
					pass.Reportf(n.Lbrace, "put block statements on their own lines")
				}
			case *ast.StructType:
				positions := make([]lineSpan, len(n.Fields.List))
				for i, field := range n.Fields.List {
					positions[i] = lineSpan{
						field.Pos(),
						field.End(),
					}
					if len(field.Names) > 1 {
						pass.Reportf(field.Pos(), "declare each struct field on its own line")
					}
				}

				if sharesLine(pass.Fset, n.Fields.Opening, n.Fields.Closing, positions) {
					pass.Reportf(n.Fields.Opening, "put struct fields on their own lines")
				}
			case *ast.CompositeLit:
				typ := pass.TypesInfo.TypeOf(n)
				if typ == nil {
					return true
				}

				if _, ok := typ.Underlying().(*types.Struct); !ok {
					return true
				}

				positions := make([]lineSpan, len(n.Elts))
				for i, field := range n.Elts {
					positions[i] = lineSpan{
						field.Pos(),
						field.End(),
					}
				}

				if sharesLine(pass.Fset, n.Lbrace, n.Rbrace, positions) {
					pass.Reportf(n.Lbrace, "put struct literal fields on their own lines")
				}
			}

			return true
		})
	}

	return nil, nil
}

type lineSpan struct {
	start token.Pos
	end   token.Pos
}

func sharesLine(fset *token.FileSet, open, close token.Pos, positions []lineSpan) bool {
	if len(positions) == 0 {
		return false
	}

	previous := open
	for _, position := range positions {
		if fset.Position(previous).Line == fset.Position(position.start).Line {
			return true
		}

		previous = position.end
	}

	return fset.Position(previous).Line == fset.Position(close).Line
}
