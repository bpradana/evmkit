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
	if r, err := p.externalReplacement(t.Context(), waitOptions{
		confirmations: 1,
	}, nil); r != nil || err != nil {
		t.Fatalf("unused nonce returned %+v, %v", r, err)
	}
}

func TestWaitReturnsReplacementWithoutWinner(t *testing.T) {
	for _, tc := range []struct {
		tag string
		opt WaitOption
	}{
		{
			tag: "finalized",
			opt: UntilFinalized(),
		},
		{
			tag: "0x3e6",
			opt: Confirmations(3),
		},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			var nonceChecks, blockLookups int

			c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
				switch r.Method {
				case "eth_getTransactionReceipt":
					return nil, nil
				case "eth_getTransactionCount":
					nonceChecks++

					if r.Params[1] != tc.tag {
						t.Errorf("nonce queried at %v, want %s", r.Params[1], tc.tag)
					}

					return "0x3", nil
				case "eth_blockNumber":
					return "0x3e8", nil
				case "eth_getBlockByNumber":
					blockLookups++

					return nil, nil
				default:
					t.Errorf("unexpected RPC %s", r.Method)
					return nil, errors.New("unexpected RPC")
				}
			})
			tx := types.NewTx(&types.LegacyTx{
				Nonce: 2,
			})
			p := &Pending{
				w:  c.WithSigner(nil),
				tx: tx,
				entry: Entry{
					ChainID: c.ChainID(),
					Nonce:   tx.Nonce(),
					Hash:    tx.Hash(),
				},
			}

			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()

			if err := c.journal.Put(ctx, p.entry); err != nil {
				t.Fatal(err)
			}

			if receipt, err := p.Wait(ctx, tc.opt); receipt != nil || !errors.Is(err, ErrReplaced) {
				t.Fatalf("wait = %v, %v", receipt, err)
			}

			if nonceChecks < 1 || nonceChecks > 2 || blockLookups != 1 {
				t.Fatalf("nonce checks = %d, block lookups = %d", nonceChecks, blockLookups)
			}

			wantState := p.entry.State
			if tc.tag == "finalized" {
				wantState = EntrySuperseded
			}

			entries, err := c.journal.(*MemoryJournal).ByNonce(ctx, p.entry.From, p.entry.Nonce)
			if err != nil || len(entries) != 1 || entries[0].State != wantState {
				t.Fatalf("journal entries = %+v, %v; want state %q", entries, err, wantState)
			}
		})
	}
}
