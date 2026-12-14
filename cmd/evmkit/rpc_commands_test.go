package main

import (
	"strings"
	"testing"
)

func TestRPCCommandsValidateBeforeDial(t *testing.T) {
	address := "0x1234567890123456789012345678901234567890"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{
			args: []string{"send", address},
			want: "--chain",
		},
		{
			args: []string{"send", address, "--chain", "base", "--value", "-1"},
			want: "uint256",
		},
		{
			args: []string{"storage", address, "-1", "--"},
			want: "unknown shorthand flag",
		},
		{
			args: []string{"storage", "--", address, "-1"},
			want: "uint256",
		},
		{
			args: []string{"receipt", "bad"},
			want: "hex string",
		},
		{
			args: []string{"selector", "lookup", "0x01"},
			want: "four hex-encoded bytes",
		},
	} {
		if err := run(t.Context(), tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v = %v, want %s", tc.args, err, tc.want)
		}
	}
}
