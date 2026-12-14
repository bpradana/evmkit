package main

import (
	"bytes"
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
			"a subcommand is required",
		}, {
			[]string{"unrecognized"},
			"unknown command",
		}, {
			[]string{"gen"},
			"requires --abi",
		},
		{
			[]string{"doctor"},
			"accepts 1 arg(s)",
		}, {
			[]string{"tx"},
			"accepts 1 arg(s)",
		}, {
			[]string{"journal", "missing"},
			"unknown command",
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

func TestCobraHelp(t *testing.T) {
	root := newRootCommand()

	var output bytes.Buffer

	root.SetOut(&output)
	root.SetArgs([]string{"journal", "repair", "-h"})

	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "--key-env") || !strings.Contains(output.String(), "--chain-id") {
		t.Fatalf("missing local or inherited flags: %s", output.String())
	}
}

func TestCobraRejectsSingleDashLongFlags(t *testing.T) {
	err := run(t.Context(), []string{"gen", "-abi", "contract.json", "--pkg", "bindings"})
	if err == nil || !strings.Contains(err.Error(), "unknown shorthand flag") {
		t.Fatalf("expected a Cobra shorthand flag error for -abi, got %v", err)
	}
}
