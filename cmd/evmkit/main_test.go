package main

import (
	"strings"
	"testing"
)

func TestCommandRouting(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{
			nil,
			"usage",
		}, {
			[]string{"unrecognized"},
			"unknown command",
		}, {
			[]string{"gen"},
			"requires -abi",
		},
		{
			[]string{"doctor"},
			"doctor RPC_URL",
		}, {
			[]string{"tx"},
			"usage",
		}, {
			[]string{"journal", "missing"},
			"expected ls or repair",
		},
	} {
		if err := run(t.Context(), tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("run(%v) = %v, want %q", tc.args, err, tc.want)
		}
	}

	if err := run(t.Context(), []string{"help"}); err != nil {
		t.Fatal(err)
	}
}
