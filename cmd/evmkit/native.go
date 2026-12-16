package main

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"go/token"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode"

	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

//go:embed templates/*.go.tmpl
var bindingTemplates embed.FS

type bindingData struct {
	Package     string
	ABI         string
	Methods     []bindingMethod
	Events      []bindingDeclaration
	Errors      []bindingDeclaration
	Deployment  *bindingDeployment
	UsesContext bool
	Indexer     bool
	UsesBigInt  bool
}

type bindingMethod struct {
	Name         string
	ABIName      string
	Signature    string
	Comment      string
	Params       []bindingField
	ReadOnly     bool
	Payable      bool
	ReturnType   string
	ResultFields []bindingField
}

type bindingDeclaration struct {
	Name         string
	ABIName      string
	Signature    string
	Fields       []bindingField
	Indexed      []bindingField
	FilterFields []bindingField
	Events       string
	Filtered     string
	Watch        string
}

type bindingDeployment struct {
	Bytecode string
	Params   []bindingField
}

type bindingField struct {
	Name string
	Type string
}

type bindingTypes struct {
	usesBigInt bool
}

func nativeBinding(pkg, source, bytecode string) (string, error) {
	return nativeBindingWithDocs(pkg, source, bytecode, nil)
}

func nativeBindingWithDocs(pkg, source, bytecode string, docs map[string]string) (string, error) {
	return nativeBindingWithIndexer(pkg, source, bytecode, docs, false)
}

func nativeBindingWithIndexer(pkg, source, bytecode string, docs map[string]string, indexEvents bool) (string, error) {
	spec, err := contract.ParseABI(strings.NewReader(source))
	if err != nil {
		return "", err
	}

	data := describeBinding(pkg, source, bytecode, spec)

	data.Indexer = indexEvents && len(data.Events) > 0
	for i := range data.Methods {
		data.Methods[i].Comment = docs[data.Methods[i].Signature]
	}

	tmpl, err := template.ParseFS(bindingTemplates, "templates/bindings.go.tmpl", "templates/members.go.tmpl")
	if err != nil {
		return "", fmt.Errorf("parse binding templates: %w", err)
	}

	var output bytes.Buffer

	if err := tmpl.ExecuteTemplate(&output, "bindings.go.tmpl", data); err != nil {
		return "", fmt.Errorf("render bindings: %w", err)
	}

	formatted, err := format.Source(output.Bytes())
	if err != nil {
		return "", fmt.Errorf("format generated bindings: %w", err)
	}

	return string(formatted), nil
}

func describeBinding(pkg, source, bytecode string, spec abi.ABI) bindingData {
	var types bindingTypes

	data := bindingData{
		Package: pkg,
		ABI:     source,
		Methods: types.methods(spec),
	}

	usedEvents := make(map[string]bool)

	usedMembers := map[string]bool{"Address": true, "WithWallet": true}
	for _, method := range data.Methods {
		usedMembers[method.Name] = true
	}

	for _, name := range slices.Sorted(maps.Keys(spec.Events)) {
		event := spec.Events[name]
		fields := types.fields(event.Inputs)

		var (
			indexed []bindingField
			filters []bindingField
		)

		for i, arg := range event.Inputs {
			if arg.Indexed {
				indexed = append(indexed, bindingField{
					Name: "topic" + fields[i].Name,
					Type: fields[i].Type,
				})
				filters = append(filters, bindingField{
					Name: fields[i].Name,
					Type: "[]" + fields[i].Type,
				})
			}
		}

		eventName := unique(exported(name, "Event"), usedEvents)

		declaration := bindingDeclaration{
			Name:         eventName,
			ABIName:      event.Name,
			Signature:    event.Sig,
			Fields:       fields,
			Indexed:      indexed,
			FilterFields: filters,
			Events:       unique(eventName+"Events", usedMembers),
			Watch:        unique("Watch"+eventName, usedMembers),
		}
		if len(indexed) > 0 {
			declaration.Filtered = unique(eventName+"FilteredEvents", usedMembers)
		}

		data.Events = append(data.Events, declaration)
	}

	usedErrors := make(map[string]bool)

	for _, name := range slices.Sorted(maps.Keys(spec.Errors)) {
		abiError := spec.Errors[name]
		data.Errors = append(data.Errors, bindingDeclaration{
			Name:      unique("Err"+exported(name, "Custom"), usedErrors),
			ABIName:   name,
			Signature: abiError.Sig,
			Fields:    types.fields(abiError.Inputs),
		})
	}

	if bytecode != "" {
		data.Deployment = &bindingDeployment{
			Bytecode: bytecode,
			Params: types.params(spec.Constructor.Inputs,
				"ctx", "wallet", "opts", "pending", "err",
				"abiJSON", "contract", "evmkit", "crypto", "New", "nil", "any",
			),
		}
	}

	data.UsesContext = len(data.Methods) > 0 || len(data.Events) > 0 || data.Deployment != nil
	data.UsesBigInt = types.usesBigInt

	return data
}

func (types *bindingTypes) methods(spec abi.ABI) []bindingMethod {
	methods := make([]abi.Method, 0, len(spec.Methods))
	for _, method := range spec.Methods {
		methods = append(methods, method)
	}

	slices.SortFunc(methods, func(a, b abi.Method) int {
		if a.RawName != b.RawName {
			return strings.Compare(a.RawName, b.RawName)
		}

		if len(a.Inputs) != len(b.Inputs) {
			return len(a.Inputs) - len(b.Inputs)
		}

		return strings.Compare(a.Sig, b.Sig)
	})

	used := map[string]bool{"Address": true, "WithWallet": true}

	result := make([]bindingMethod, 0, len(methods))
	for _, m := range methods {
		name := exported(m.RawName, "Method")
		if used[name] {
			parts := make([]string, len(m.Inputs))
			for i, arg := range m.Inputs {
				parts[i] = typeSuffix(arg.Type)
			}

			name += "With" + strings.Join(parts, "And")
		}

		method := bindingMethod{
			Name:      unique(name, used),
			ABIName:   m.Name,
			Signature: m.Sig,
			ReadOnly:  m.IsConstant(),
			Payable:   m.IsPayable(),
		}

		reserved := []string{"ctx", "contract", "evmkit", "any"}

		switch {
		case method.ReadOnly:
			reserved = append(reserved, "r", "at", "block", "len")

			switch len(m.Outputs) {
			case 0:
				method.ReturnType = "struct{}"
			case 1:
				method.ReturnType = types.valueType(m.Outputs[0].Type, false)
			default:
				method.ReturnType = method.Name + "Result"
				method.ResultFields = types.fields(m.Outputs)
			}

			// The method body refers to the return type as a type argument.
			reserved = append(reserved, strings.FieldsFunc(method.ReturnType, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
			})...)
		case method.Payable:
			types.usesBigInt = true

			reserved = append(reserved, "r", "wallet", "value", "opts")
		default:
			reserved = append(reserved, "r", "wallet", "opts")
		}

		method.Params = types.params(m.Inputs, reserved...)
		result = append(result, method)
	}

	return result
}

func typeSuffix(t abi.Type) string {
	s := strings.NewReplacer("[]", "Array", "[", "Array", "]", "", "(", "Tuple", ")", "", ",", "And").Replace(t.String())
	return exported(s, "Args")
}

func unique(name string, used map[string]bool) string {
	base := name
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s%d", base, i)
	}

	used[name] = true

	return name
}

func exported(name, fallback string) string {
	s := abi.ToCamelCase(strings.ReplaceAll(name, "$", "_"))
	if !token.IsIdentifier(s) || !token.IsExported(s) {
		return fallback
	}

	return s
}

func (types *bindingTypes) valueType(t abi.Type, indexed bool) string {
	if indexed {
		switch t.T {
		case abi.StringTy, abi.BytesTy, abi.ArrayTy, abi.SliceTy, abi.TupleTy:
			return "common.Hash"
		}
	}

	return types.goType(t.GetType())
}

func (types *bindingTypes) goType(t reflect.Type) string {
	if t == reflect.TypeFor[common.Address]() {
		return "common.Address"
	}

	if t == reflect.TypeFor[big.Int]() {
		types.usesBigInt = true

		return "big.Int"
	}

	switch t.Kind() {
	case reflect.Pointer:
		return "*" + types.goType(t.Elem())
	case reflect.Array:
		return fmt.Sprintf("[%d]%s", t.Len(), types.goType(t.Elem()))
	case reflect.Slice:
		return "[]" + types.goType(t.Elem())
	case reflect.Struct:
		if t.Name() != "" {
			return t.String()
		}

		var out strings.Builder
		out.WriteString("struct{\n")

		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			fmt.Fprintf(&out, "%s %s", f.Name, types.goType(f.Type))

			if f.Tag != "" {
				fmt.Fprintf(&out, " %s", strconv.Quote(string(f.Tag)))
			}

			out.WriteByte('\n')
		}

		out.WriteByte('}')

		return out.String()
	default:
		return t.String()
	}
}

func (types *bindingTypes) params(args abi.Arguments, reserved ...string) []bindingField {
	used := make(map[string]bool, len(args)+len(reserved))
	for _, name := range reserved {
		used[name] = true
	}

	fields := make([]bindingField, len(args))
	for i, arg := range args {
		fields[i].Type = types.valueType(arg.Type, false)

		if token.IsIdentifier(arg.Name) && arg.Name != "_" && !used[arg.Name] {
			fields[i].Name = arg.Name
			used[arg.Name] = true
		}
	}

	// Claim usable ABI names before allocating fallback names and suffixes.
	for i, arg := range args {
		if fields[i].Name != "" {
			continue
		}

		name := arg.Name
		if !token.IsIdentifier(name) || name == "_" {
			name = fmt.Sprintf("arg%d", i)
		}

		fields[i].Name = unique(name, used)
	}

	return fields
}

func (types *bindingTypes) fields(args abi.Arguments) []bindingField {
	used := make(map[string]bool)
	fields := make([]bindingField, len(args))

	for i, arg := range args {
		fields[i] = bindingField{
			Name: unique(exported(arg.Name, fmt.Sprintf("Field%d", i)), used),
			Type: types.valueType(arg.Type, arg.Indexed),
		}
	}

	return fields
}
