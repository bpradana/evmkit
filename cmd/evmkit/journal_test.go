package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/journal/sql"
	"github.com/ethereum/go-ethereum/common"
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

func TestJournalListsPostgreSQLAttempts(t *testing.T) {
	dsn := os.Getenv("EVM_TEST_POSTGRES")
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		t.Skip("set EVM_TEST_POSTGRES to a PostgreSQL URL for the CLI integration test")
	}

	ctx := t.Context()

	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = admin.Close()
	})

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}

	schema := fmt.Sprintf("evmkit_cli_%x", suffix)
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if _, err := admin.ExecContext(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}

	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()

	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = db.Close()
	})

	store := sqljournal.NewPostgreSQL(db, 1)
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	sender := common.HexToAddress("0x83")
	hash := common.HexToHash("0x72")
	entry := evmkit.Entry{
		ChainID: 1,
		From:    sender,
		Nonce:   3,
		Hash:    hash,
		State:   evmkit.EntryPrepared,
	}

	if err := store.Put(ctx, entry); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer

	cmd := newJournalCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"ls", "--store", u.String(), "--chain-id", "1", "--from", sender.Hex()})

	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), hash.Hex()) {
		t.Fatalf("CLI output = %s", out.String())
	}
}
