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
			"mysql://",
		},
		{
			[]string{"ls", "--store", "mysql://test@localhost/test", "--chain-id", "1", "--from", "0x1"},
			"invalid address",
		},
		{
			[]string{"repair", "--store", "mysql://test@localhost/test", "--chain-id", "1", "--rpc", ""},
			"--rpc is required",
		},
	} {
		err := run(t.Context(), append([]string{"journal"}, tc.args...))
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("manageJournal(%v) = %v", tc.args, err)
		}
	}
}

func TestMySQLJournalConfig(t *testing.T) {
	config, err := mysqlJournalConfig("mysql://writer:pass%40word@[::1]/payments")
	if err != nil || config.User != "writer" || config.Passwd != "pass@word" ||
		config.Addr != "[::1]:3306" || config.DBName != "payments" || config.TLSConfig != "true" {
		t.Fatal("failed to preserve connection options with verified TLS")
	}

	for _, raw := range []string{
		"mysql://writer:secret@localhost",
		"mysql://writer:secret@localhost/payments?tls=skip-verify",
		"mysql://writer:secret@localhost/payments?tls=true&tls=false",
		"mysql://writer:secret@localhost/payments?allowCleartextPasswords=true",
	} {
		if _, err := mysqlJournalConfig(raw); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid MySQL store URL error = %v", err)
		}
	}
}

func TestJournalListsMySQLAttempts(t *testing.T) {
	raw := os.Getenv("EVM_TEST_MYSQL_URL")
	if raw == "" {
		t.Skip("set EVM_TEST_MYSQL_URL to a MySQL URL for the CLI integration test")
	}

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal("invalid MySQL test URL")
	}

	admin, _, err := openJournalDatabase(raw)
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
	if _, err := admin.ExecContext(t.Context(), "CREATE DATABASE "+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if _, err := admin.ExecContext(ctx, "DROP DATABASE "+schema); err != nil {
			t.Error(err)
		}
	})

	u.Path = "/" + schema
	assertJournalListsAttempts(t, u.String())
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

	assertJournalListsAttempts(t, u.String())
}

func assertJournalListsAttempts(t *testing.T, storeURL string) {
	t.Helper()

	ctx := t.Context()

	db, dialect, err := openJournalDatabase(storeURL)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = db.Close()
	})

	store := sqljournal.New(db, dialect, 1)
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
	cmd.SetArgs([]string{"ls", "--store", storeURL, "--chain-id", "1", "--from", sender.Hex()})

	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), hash.Hex()) {
		t.Fatalf("CLI output = %s", out.String())
	}
}
