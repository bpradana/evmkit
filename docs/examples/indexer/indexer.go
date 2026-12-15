// Package indexer demonstrates checkpointed ERC-20 transfer indexing.
package indexer

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/tokens"
	"github.com/ethereum/go-ethereum/common"
)

// Transfer is one provisional transfer and the checkpoint that identifies it.
type Transfer struct {
	Cursor evmkit.Cursor
	From   common.Address
	To     common.Address
	Value  *big.Int
}

// Store atomically loads and replaces the example projection. A production
// implementation can keep transfers in rows and write the cursor in the same
// database transaction.
type Store interface {
	Load(context.Context) ([]Transfer, error)
	Save(context.Context, []Transfer) error
}

// Run repairs checkpoints, backfills through a fixed head, and follows live
// transfers. Treat this projection as provisional until your finality policy
// allows downstream effects. Use one worker per store.
func Run(ctx context.Context, c *evmkit.Client, token common.Address, start uint64, store Store) error {
	saved, err := store.Load(ctx)
	if err != nil {
		return err
	}

	saved, err = rewind(ctx, c, saved, store)
	if err != nil {
		return err
	}

	head, err := c.BlockNumber(ctx)
	if err != nil {
		return err
	}

	stream := tokens.NewERC20(c, token).Transfers(ctx, tokens.TransferFilter{})

	from := start
	if len(saved) > 0 {
		from = saved[len(saved)-1].Cursor.Block
	}

	save := func(event tokens.TransferEvent) error {
		updated, changed := applyTransfer(saved, event)
		if !changed {
			return nil
		}

		if err := store.Save(ctx, updated); err != nil {
			return err
		}

		saved = updated

		return nil
	}
	if from <= head {
		for event, err := range stream.Between(from, evmkit.AtBlock(head)) {
			if err != nil {
				return err
			}

			if err := save(event); err != nil {
				return err
			}
		}
	}

	// The stream may observe a reorg after a backfill queries its last page.
	saved, err = rewind(ctx, c, saved, store)
	if err != nil {
		return err
	}

	live := stream.Unconfirmed().From(start)
	if len(saved) > 0 {
		live = stream.Unconfirmed().Resume(saved[len(saved)-1].Cursor)
	}

	for event, err := range live.Watch() {
		if err != nil {
			return err
		}

		if err := save(event); err != nil {
			return err
		}
	}

	return ctx.Err()
}

func rewind(ctx context.Context, c *evmkit.Client, records []Transfer, store Store) ([]Transfer, error) {
	var previous evmkit.Cursor

	for i, record := range records {
		cursor := record.Cursor
		if i > 0 && cursor.Block == previous.Block && cursor.Hash == previous.Hash {
			continue
		}

		header, err := c.HeaderByNumber(ctx, new(big.Int).SetUint64(cursor.Block))
		if err != nil && !errors.Is(err, evmkit.ErrNotFound) {
			return nil, fmt.Errorf("verify saved block %d: %w", cursor.Block, err)
		}

		if header == nil || header.Hash() != cursor.Hash {
			rewound := slices.Clone(records[:i])
			if err := store.Save(ctx, rewound); err != nil {
				return nil, err
			}

			return rewound, nil
		}

		previous = cursor
	}

	return records, nil
}

func applyTransfer(records []Transfer, event tokens.TransferEvent) ([]Transfer, bool) {
	cursor := event.Cursor()

	index := slices.IndexFunc(records, func(record Transfer) bool {
		return record.Cursor == cursor
	})
	switch {
	case event.Removed() && index >= 0:
		return slices.Delete(slices.Clone(records), index, index+1), true
	case index >= 0 || event.Removed():
		return records, false
	}

	updated := append(slices.Clone(records), Transfer{
		Cursor: cursor,
		From:   event.From,
		To:     event.To,
		Value:  new(big.Int).Set(event.Value),
	})
	slices.SortFunc(updated, func(a, b Transfer) int {
		switch {
		case a.Cursor.Block < b.Cursor.Block:
			return -1
		case a.Cursor.Block > b.Cursor.Block:
			return 1
		case a.Cursor.Index < b.Cursor.Index:
			return -1
		case a.Cursor.Index > b.Cursor.Index:
			return 1
		default:
			return 0
		}
	})

	return updated, true
}
