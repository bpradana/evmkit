package contract

import (
	"encoding/json"
	"fmt"
	"strings"
)

type argument struct {
	Name string `json:"name"`
	Type string `json:"type"`
}
type function struct {
	Type            string     `json:"type"`
	Name            string     `json:"name"`
	StateMutability string     `json:"stateMutability"`
	Inputs          []argument `json:"inputs"`
	Outputs         []argument `json:"outputs"`
}

func parseSignatures(declarations []string) ([]byte, error) {
	list := make([]function, 0, len(declarations))
	for _, decl := range declarations {
		raw, ok := strings.CutPrefix(strings.TrimSpace(decl), "function ")
		name, params, opening := strings.Cut(raw, "(")

		in, rest, closing := strings.Cut(params, ")")
		if !ok || !opening || !closing || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("contract: invalid function declaration %q", decl)
		}

		modifiers, out, hasOutput := strings.Cut(rest, "returns")
		f := function{
			Type:            "function",
			Name:            strings.TrimSpace(name),
			StateMutability: "nonpayable",
		}

		for _, part := range strings.Fields(modifiers) {
			switch part {
			case "view", "pure", "payable", "nonpayable":
				f.StateMutability = part
			}
		}

		var err error
		if f.Inputs, err = parseArguments(in); err != nil {
			return nil, err
		}

		if hasOutput {
			out = strings.TrimSpace(out)
			if !strings.HasPrefix(out, "(") || !strings.HasSuffix(out, ")") {
				return nil, fmt.Errorf("contract: invalid return declaration %q", out)
			}

			if f.Outputs, err = parseArguments(out[1 : len(out)-1]); err != nil {
				return nil, err
			}
		}

		list = append(list, f)
	}

	return json.Marshal(list)
}

func parseArguments(raw string) ([]argument, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	var fields []argument

	for _, s := range strings.Split(raw, ",") {
		words := strings.Fields(s)
		if len(words) == 0 || len(words) > 3 || strings.ContainsAny(words[0], "()") {
			return nil, fmt.Errorf("contract: invalid argument %q; use JSON ABI for tuples", s)
		}

		arg := argument{
			Type: words[0],
		}
		switch arg.Type {
		case "uint":
			arg.Type = "uint256"
		case "int":
			arg.Type = "int256"
		}

		if len(words) > 1 {
			switch words[len(words)-1] {
			case "memory", "calldata", "storage", "payable":
			default:
				arg.Name = words[len(words)-1]
			}
		}

		fields = append(fields, arg)
	}

	return fields, nil
}
