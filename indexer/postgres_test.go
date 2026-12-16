package indexer

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

func TestScanCheckpointRejectsPartialIdentity(t *testing.T) {
	_, err := scanCheckpoint(sql.NullInt64{}, make([]byte, common.HashLength), time.Now())
	if !errors.Is(err, ErrIncompatible) {
		t.Fatalf("invalid checkpoint = %v", err)
	}
}
