package main

import (
	"strings"
	"testing"
)

func TestJournalValidatesAndRedactsStoreURL(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{
			[]string{"ls"},
			"required",
		},
		{
			[]string{"ls", "--store", "http://user:secret@invalid", "--chain-id", "1"},
			"redis://",
		},
		{
			[]string{"ls", "--store", "redis://localhost", "--chain-id", "1", "--from", "0x1"},
			"invalid address",
		},
		{
			[]string{"repair", "--store", "redis://localhost", "--chain-id", "1", "--rpc", ""},
			"--rpc is required",
		},
	} {
		err := run(t.Context(), append([]string{"journal"}, tc.args...))
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("manageJournal(%v) = %v", tc.args, err)
		}
	}
}
