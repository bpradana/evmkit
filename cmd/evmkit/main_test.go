package main

import (
	"bytes"
	"slices"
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

func TestCobraHelpAndLegacyFlags(t *testing.T) {
	root := newRootCommand()

	var output bytes.Buffer

	root.SetOut(&output)
	root.SetArgs([]string{"journal", "repair", "--help"})

	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "--key-env") || !strings.Contains(output.String(), "--chain-id") {
		t.Fatalf("missing local or inherited flags: %s", output.String())
	}

	args := []string{"gen", "-abi", "-input.json", "-pkg=vault", "-check", "--", "-watch"}
	want := []string{"gen", "--abi", "-input.json", "--pkg=vault", "--check", "--", "-watch"}

	if got := normalizeLegacyFlags(newRootCommand(), args); !slices.Equal(got, want) {
		t.Fatalf("normalized flags = %v, want %v", got, want)
	}
}
