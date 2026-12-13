package evmkit

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestMonitorReceiptReportsRemovedCanonicalBlock(t *testing.T) {
	notifications := make(chan TxInfo, 1)
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		if r.Method != "eth_getBlockByNumber" {
			return nil, errors.New("unexpected RPC")
		}

		return &types.Header{
			Number:     big.NewInt(2),
			Difficulty: big.NewInt(1),
			Extra:      []byte{},
		}, nil
	}, WithHooks(Hooks{
		OnReorg: func(info TxInfo) {
			notifications <- info
		},
	}))
	tx := types.NewTx(&types.LegacyTx{})
	p := &Pending{
		w:  c.WithSigner(nil),
		tx: tx,
		entry: Entry{
			Hash: tx.Hash(),
		},
	}
	p.monitorReceipt(&types.Receipt{
		BlockNumber: big.NewInt(2),
		BlockHash:   common.HexToHash("0x99"),
		TxHash:      tx.Hash(),
	}, tx)

	select {
	case note := <-notifications:
		if note.Hash != tx.Hash() || !note.Pending {
			t.Fatalf("reorg hook = %+v", note)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("reorg hook not called")
	}
}

func TestExternalReplacementSkipsUnusedNonce(t *testing.T) {
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		if r.Method == "eth_getTransactionCount" {
			return "0x2", nil
		}

		t.Errorf("unexpected RPC method %q", r.Method)

		return nil, errors.New("unexpected RPC")
	})

	p := &Pending{
		w: c.WithSigner(nil),
		entry: Entry{
			Nonce: 2,
		},
	}
	if r, _, err := p.externalReplacement(t.Context(), waitOptions{
		confirmations: 1,
	}); r != nil || err != nil {
		t.Fatalf("unused nonce returned %+v, %v", r, err)
	}
}
