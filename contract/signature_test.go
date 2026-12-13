package contract

import (
	"encoding/json"
	"testing"
)

func TestHumanReadableSignatures(t *testing.T) {
	raw, err := parseSignatures([]string{
		"function quote(uint amount, address payable) external view returns (int result, bytes32 data)",
		"function set(bytes memory payload) payable",
	})
	if err != nil {
		t.Fatal(err)
	}

	var methods []function
	if err = json.Unmarshal(raw, &methods); err != nil {
		t.Fatal(err)
	}

	q, s := methods[0], methods[1]
	if q.Name != "quote" || q.StateMutability != "view" || q.Inputs[0].Type != "uint256" || q.Inputs[1].Name != "" || q.Outputs[0].Type != "int256" || q.Outputs[1].Name != "data" {
		t.Fatalf("parsed quote = %+v", q)
	}

	if s.Name != "set" || s.StateMutability != "payable" || s.Inputs[0].Name != "payload" {
		t.Fatalf("parsed set = %+v", s)
	}

	for _, invalid := range []string{"quote()", "function ()", "function f(", "function f(,)", "function f() returns uint"} {
		if _, err := parseSignatures([]string{invalid}); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}
